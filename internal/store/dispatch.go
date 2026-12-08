package store

import (
	"context"
	"errors"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
)

var ErrDispatchUncertain = errors.New("native request outcome is uncertain")

// DispatchProgress contains the latest confirmed attempt and native status. An
// eligible candidate remains associated with the observation for staging.
type DispatchProgress struct {
	Lease     Lease
	Status    horde.Status
	candidate *dispatchCandidate
}

type dispatchCandidate struct {
	lease  LeaseIdentity
	ref    horde.RequestRef
	result horde.Candidate
}

// AdvanceDispatch performs one bounded exchange. With no receipt it submits
// or replays the persisted request. With a receipt it only queries that ID.
func (s *Store) AdvanceDispatch(ctx context.Context, identity LeaseIdentity, client *horde.Client, actor string) (DispatchProgress, error) {
	if client == nil || !validLeaseActor(actor) {
		return DispatchProgress{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return DispatchProgress{}, err
	}
	var progress DispatchProgress
	var outcome error
	if err := s.changeState(s.disk.updateConfirmed, func(state *storeState) bool {
		var changed bool
		progress, changed, outcome = s.advanceDispatch(ctx, state, identity, client, actor)
		return changed
	}); err != nil {
		return DispatchProgress{}, err
	}
	return progress, outcome
}

func (s *Store) advanceDispatch(ctx context.Context, state *storeState, identity LeaseIdentity, client *horde.Client, actor string) (DispatchProgress, bool, error) {
	project, task, record, lease, err := state.activeLease(identity)
	if err != nil {
		return DispatchProgress{}, false, err
	}
	if lease.ReplayUntil.IsZero() {
		return DispatchProgress{}, false, ErrLeaseIneligible
	}
	retire := func(cause HistoryCause, now time.Time, outcome error) (DispatchProgress, bool, error) {
		retireLease(project, &record, cause, now, actor)
		task.Revisions[task.Current] = record
		return DispatchProgress{Lease: *record.latestLease()}, true, outcome
	}
	now := s.leaseTime()
	if !now.Before(lease.ExpiresAt) {
		return retire(LeaseExpired, now, ErrLeaseExpired)
	}
	prepared, err := client.RestorePrepared(lease.Body, lease.Request)
	if err != nil {
		return DispatchProgress{}, false, err
	}
	snapshot, err := project.currentSnapshot(identity.Revision, record.Manifest.PlanRevision)
	if err != nil || snapshot.Ref != lease.Snapshot {
		return retire(LeaseCanceled, now, ErrLeaseIneligible)
	}
	until := lease.ExpiresAt
	if lease.Receipt == nil {
		until = lease.ReplayUntil
		if !now.Before(until) {
			return retire(LeaseUncertain, now, ErrDispatchUncertain)
		}
	}
	now = s.leaseTime()
	if !now.Before(until) {
		if now.Before(lease.ExpiresAt) {
			return retire(LeaseUncertain, now, ErrDispatchUncertain)
		}
		return retire(LeaseExpired, now, ErrLeaseExpired)
	}
	if _, err := project.activeProfile(identity.Revision.ProjectID, lease.Profile, now); err != nil {
		return retire(LeaseCanceled, now, err)
	}
	// The exchange shares the mutation lock, so it must have a bounded lifetime.
	ctx, cancel := context.WithTimeout(ctx, min(until.Sub(now), 30*time.Second))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return DispatchProgress{}, false, err
	}
	if lease.Receipt == nil {
		receipt, err := client.Submit(ctx, prepared)
		now = s.leaseTime()
		if !now.Before(lease.ExpiresAt) {
			return retire(LeaseExpired, now, ErrLeaseExpired)
		}
		if err != nil {
			cause, outcome := submitFailure(err)
			if cause != "" {
				return retire(cause, now, outcome)
			}
			return DispatchProgress{Lease: *lease}, false, outcome
		}
		bound, changed, err := state.bindReceipt(project, record, lease, receipt.Ref, now, actor)
		return DispatchProgress{Lease: bound}, changed, err
	}
	status, err := client.Status(ctx, prepared, *lease.Receipt)
	now = s.leaseTime()
	if !now.Before(lease.ExpiresAt) {
		return retire(LeaseExpired, now, ErrLeaseExpired)
	}
	if _, err := project.activeProfile(identity.Revision.ProjectID, lease.Profile, now); err != nil {
		return retire(LeaseCanceled, now, err)
	}
	if err != nil {
		var api *horde.APIError
		if errors.As(err, &api) && api.Kind == horde.RequestNotFound {
			return retire(LeaseUncertain, now, errors.Join(ErrDispatchUncertain, err))
		}
		if status.Ref == *lease.Receipt {
			return retire(LeaseFailed, now, err)
		}
		return DispatchProgress{Lease: *lease}, false, err
	}
	progress := DispatchProgress{Lease: *lease, Status: status}
	if status.Candidate != nil {
		progress.candidate = &dispatchCandidate{lease: identity, ref: status.Ref, result: *status.Candidate}
		progress.Status.Candidate = nil
	}
	return progress, false, nil
}

func submitFailure(err error) (HistoryCause, error) {
	var api *horde.APIError
	if !errors.As(err, &api) || api.Kind == horde.Unavailable {
		return "", errors.Join(ErrDispatchUncertain, err)
	}
	switch api.Kind {
	case horde.RateLimited:
		return "", err
	case horde.OperationConflict:
		return LeaseUncertain, errors.Join(ErrDispatchUncertain, err)
	default:
		return LeaseFailed, err
	}
}

// CancelDispatch retires the lease durably before attempting native cleanup.
// A request without a bound native ID has no safe cancellation target.
func (s *Store) CancelDispatch(ctx context.Context, identity LeaseIdentity, client *horde.Client, actor string) (horde.Status, error) {
	if client == nil || !validLeaseActor(actor) {
		return horde.Status{}, ErrInvalidInput
	}
	lease, err := s.CloseLease(identity, LeaseCanceled, actor)
	if errors.Is(err, ErrLeaseInactive) {
		closed, lookupErr := s.LookupLease(identity.Revision, identity.AttemptID)
		if lookupErr != nil {
			return horde.Status{}, lookupErr
		}
		if closed.Identity == identity && (closed.EndedBy == LeaseExpired || closed.EndedBy == RevisionObsoleted) {
			lease, err = closed, nil
		}
	}
	if err != nil || lease.Receipt == nil || lease.EndedBy == LeaseCompleted {
		return horde.Status{}, err
	}
	return client.Cancel(ctx, *lease.Receipt)
}
