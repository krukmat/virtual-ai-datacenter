package store

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

var (
	ErrLeaseNotFound       = errors.New("lease does not exist")
	ErrLeaseIneligible     = errors.New("revision is not eligible for a lease")
	ErrLeaseInactive       = errors.New("lease is no longer active")
	ErrLeaseExpired        = errors.New("lease has expired")
	ErrLeaseNotExpired     = errors.New("lease has not expired")
	ErrLeaseBudget         = errors.New("insufficient lease budget")
	ErrGenerationExhausted = errors.New("lease generation exhausted")
)

const (
	maxLeaseIDBytes    = 256
	maxLeaseActorBytes = 128
)

type LeaseIdentity = contracts.LeaseIdentity

// Lease preserves one attempt and its exact request after the active lease ends.
type Lease struct {
	Identity    LeaseIdentity          `json:"identity"`
	Snapshot    contracts.ArtifactRef  `json:"snapshot"`
	Profile     profiles.Ref           `json:"profile"`
	ExpiresAt   time.Time              `json:"expires_at"`
	ReplayUntil time.Time              `json:"replay_until,omitzero"`
	Body        string                 `json:"body"`
	Request     horde.PreparedMetadata `json:"request"`
	Receipt     *horde.RequestRef      `json:"receipt,omitempty"`
	EndedBy     HistoryCause           `json:"ended_by,omitempty"`
}

// Only admission may populate this private record and move a revision to LISTA.
type leaseAdmission struct {
	Snapshot    contracts.ArtifactRef
	Profile     profiles.Ref
	Destination horde.Destination
	WorkerIDs   []string
}

func (a *leaseAdmission) matches(m horde.PreparedMetadata) bool {
	return a.Destination == m.Destination && slices.Equal(a.WorkerIDs, m.WorkerIDs)
}

func (a *leaseAdmission) valid() bool {
	return a != nil && validSnapshot(a.Snapshot) && validProfileRef(a.Profile) &&
		boundedLeaseID(a.Destination.Instance) && boundedLeaseID(a.Destination.Account) && len(a.WorkerIDs) != 0
}

func validSnapshot(snapshot contracts.ArtifactRef) bool {
	return validID(snapshot.Location) && snapshot.Digest != (contracts.SHA256{})
}

func validProfileRef(profile profiles.Ref) bool {
	return boundedLeaseID(profile.ID) && profile.Revision != 0
}

func boundedLeaseID(id string) bool     { return len(id) <= maxLeaseIDBytes && validID(id) }
func validLeaseActor(actor string) bool { return len(actor) <= maxLeaseActorBytes && validID(actor) }

func (r RevisionRecord) latestLease() *Lease {
	if len(r.Attempts) == 0 {
		return nil
	}
	return &r.Attempts[len(r.Attempts)-1]
}

func (s *Store) reserveLease(identity contracts.TaskRevision, attemptID string, expiresAt time.Time, prepared horde.PreparedRequest, actor string, evidence *AdmissionEvidence) (Lease, error) {
	request := prepared.Metadata()
	if !boundedLeaseID(attemptID) || !validLeaseActor(actor) || !request.MatchesBody(prepared.Body()) {
		return Lease{}, ErrInvalidInput
	}

	return s.changeLease(func(state *storeState) (Lease, bool, error) {
		project, task := state.findTask(identity)
		if task == nil {
			return Lease{}, false, ErrRevisionNotFound
		}
		record, exists := task.Revisions[identity.Revision]
		if !exists {
			return Lease{}, false, ErrRevisionNotFound
		}
		if task.Current != identity.Revision {
			return Lease{}, false, ErrStaleRevision
		}
		if evidence == nil && (record.State != contracts.Ready || !record.Admission.valid() || !record.Admission.matches(request)) {
			return Lease{}, false, ErrLeaseIneligible
		}
		if evidence != nil && record.State != contracts.Received && record.State != contracts.Blocked {
			return Lease{}, false, ErrLeaseIneligible
		}
		if _, exists := state.leases.attempts[attemptID]; exists {
			return Lease{}, false, ErrIdentityConflict
		}
		if _, exists := state.leases.operations[operationIdentity{request.Destination, request.OperationKey}]; exists {
			return Lease{}, false, ErrIdentityConflict
		}
		generation, err := nextLeaseGeneration(record.latestLease())
		if err != nil {
			return Lease{}, false, err
		}
		now := s.leaseTime()
		var replayUntil time.Time
		if evidence != nil {
			if failure := checkAdmission(project, record, prepared, request, *evidence, now, expiresAt); failure != nil {
				if errors.Is(failure, ErrStaleRevision) || errors.Is(failure, ErrInvalidState) {
					return Lease{}, false, failure
				}
				record.State = failure.Reason.revisionState()
				entry := revisionEntry(record, AdmissionRejected, now, actor)
				entry.AdmissionReason = failure.Reason
				project.History = append(project.History, entry)
				task.Revisions[task.Current] = record
				return Lease{}, true, failure
			}
			record.Admission = &leaseAdmission{
				Snapshot: evidence.Snapshot, Profile: evidence.Profile,
				Destination: request.Destination, WorkerIDs: request.WorkerIDs,
			}
			replayUntil = expiresAt.UTC()
			if safeUntil := now.Add(evidence.ReplayRetention); safeUntil.Before(replayUntil) {
				replayUntil = safeUntil
			}
		}
		deadline := record.Manifest.Budget.Deadline
		if !expiresAt.After(now) || expiresAt.After(deadline) {
			return Lease{}, false, ErrLeaseExpired
		}
		budget := record.Manifest.Budget
		if budget.GenerationWindow <= 0 || expiresAt.Sub(now) > budget.GenerationWindow ||
			!allowsLease(budget, record.Attempts, request) {
			return Lease{}, false, ErrLeaseBudget
		}

		lease := Lease{
			Identity: LeaseIdentity{Revision: identity, AttemptID: attemptID, Generation: generation},
			Snapshot: record.Admission.Snapshot, Profile: record.Admission.Profile,
			ExpiresAt: expiresAt.UTC(), ReplayUntil: replayUntil, Body: prepared.Body(), Request: request,
		}
		record.State = contracts.InProgress
		record.Attempts = append(record.Attempts, lease)
		task.Revisions[task.Current] = record
		project.History = append(project.History, leaseEntry(record, &lease, LeaseReserved, now, actor, ""))
		return lease, true, nil
	})
}

func nextLeaseGeneration(previous *Lease) (uint64, error) {
	if previous == nil {
		return 1, nil
	}
	if previous.Identity.Generation == math.MaxUint64 {
		return 0, ErrGenerationExhausted
	}
	return previous.Identity.Generation + 1, nil
}

func allowsLease(budget contracts.TaskBudget, attempts []Lease, request horde.PreparedMetadata) bool {
	for _, attempt := range attempts {
		if !debitLease(&budget, attempt.Request) {
			return false
		}
	}
	return debitLease(&budget, request)
}

func debitLease(budget *contracts.TaskBudget, request horde.PreparedMetadata) bool {
	tokens, kudos := uint64(request.MaxCompletionTokens), uint64(request.MaxKudos)
	if budget.MaxAttempts == 0 || budget.MaxCredit.Unit != "kudos" ||
		tokens > budget.MaxInferenceTokens || kudos > budget.MaxCredit.Amount {
		return false
	}
	budget.MaxAttempts--
	budget.MaxInferenceTokens -= tokens
	budget.MaxCredit.Amount -= kudos
	return true
}

// LookupLease reconciles a known local attempt under the lock, including closed
// attempts and commits whose durability was previously uncertain.
func (s *Store) LookupLease(revision contracts.TaskRevision, attemptID string) (Lease, error) {
	return s.changeLease(func(state *storeState) (Lease, bool, error) {
		lease := state.leases.attempts[attemptID]
		if lease == nil || lease.Identity.Revision != revision {
			return Lease{}, false, ErrLeaseNotFound
		}
		return *lease, false, nil
	})
}

// CheckLease rechecks the full fence under the lock and confirms durability.
// The returned lease may expire or be invalidated before a remote operation.
func (s *Store) CheckLease(identity LeaseIdentity) (Lease, error) {
	return s.changeLease(func(state *storeState) (Lease, bool, error) {
		_, _, _, lease, err := state.activeLease(identity)
		if err != nil {
			return Lease{}, false, err
		}
		if !s.leaseTime().Before(lease.ExpiresAt) {
			return Lease{}, false, ErrLeaseExpired
		}
		return *lease, false, nil
	})
}

// BindReceipt records native correlation without persisting remote messages.
func (s *Store) BindReceipt(identity LeaseIdentity, ref horde.RequestRef, actor string) (Lease, error) {
	if !validLeaseActor(actor) {
		return Lease{}, ErrInvalidInput
	}
	return s.changeLease(func(state *storeState) (Lease, bool, error) {
		project, _, record, lease, err := state.activeLease(identity)
		if err != nil {
			return Lease{}, false, err
		}
		now := s.leaseTime()
		if !now.Before(lease.ExpiresAt) {
			return Lease{}, false, ErrLeaseExpired
		}
		return state.bindReceipt(project, record, lease, ref, now, actor)
	})
}

func (state *storeState) bindReceipt(project *projectState, record RevisionRecord, lease *Lease, ref horde.RequestRef, now time.Time, actor string) (Lease, bool, error) {
	expected, valid := lease.Request.RequestReference(ref.RequestID)
	if !valid {
		return Lease{}, false, ErrInvalidInput
	}
	ref.RequestID = expected.RequestID
	if lease.Receipt != nil && ref == *lease.Receipt {
		return *lease, false, nil
	}
	_, used := state.leases.receipts[nativeIdentity{expected.Destination.Instance, expected.RequestID}]
	if ref != expected || used || lease.Receipt != nil {
		project.History = append(project.History, leaseEntry(record, lease, LeaseReceiptConflict, now, actor, ref.RequestID))
		return Lease{}, true, ErrIdentityConflict
	}
	lease.Receipt = &ref
	project.History = append(project.History, leaseEntry(record, lease, LeaseReceiptBound, now, actor, ref.RequestID))
	return *lease, true, nil
}

// CloseLease retires a fenced attempt. Receipt and reserved costs remain in
// history. Completion only advances to validation and requires correlation.
func (s *Store) CloseLease(identity LeaseIdentity, cause HistoryCause, actor string) (Lease, error) {
	if !validLeaseActor(actor) || !closeCause(cause) || cause == RevisionObsoleted {
		return Lease{}, ErrInvalidInput
	}
	return s.changeLease(func(state *storeState) (Lease, bool, error) {
		project, task, record, lease, err := state.activeLease(identity)
		if err != nil {
			if cause == LeaseCanceled {
				if staged, changed, ok := s.cancelStagedCandidate(state, identity, actor); ok {
					return staged, changed, nil
				}
			}
			previous := state.leases.attempts[identity.AttemptID]
			if previous != nil && previous.Identity == identity && previous.EndedBy == cause {
				return *previous, false, nil
			}
			return Lease{}, false, err
		}
		now := s.leaseTime()
		due := !now.Before(lease.ExpiresAt)
		switch {
		case cause == LeaseExpired && !due:
			return Lease{}, false, ErrLeaseNotExpired
		case due && (cause == LeaseCompleted || cause == LeaseFailed || cause == LeaseUncertain):
			return Lease{}, false, ErrLeaseExpired
		case cause == LeaseCompleted && lease.Receipt == nil:
			return Lease{}, false, ErrLeaseIneligible
		}
		retireLease(project, &record, cause, now, actor)
		task.Revisions[task.Current] = record
		return *lease, true, nil
	})
}

func closeCause(cause HistoryCause) bool {
	switch cause {
	case LeaseCompleted, LeaseFailed, LeaseCanceled, LeaseExpired, LeaseUncertain, RevisionObsoleted:
		return true
	}
	return false
}

func closedRevisionState(cause HistoryCause, deadline, at time.Time) contracts.RevisionState {
	switch cause {
	case LeaseCompleted:
		return contracts.Validating
	case LeaseCanceled:
		return contracts.Canceled
	case RevisionObsoleted:
		return contracts.Obsolete
	}
	if !at.Before(deadline) {
		return contracts.Exhausted
	}
	return contracts.Replan
}

func retireLease(project *projectState, record *RevisionRecord, cause HistoryCause, now time.Time, actor string) {
	lease := record.latestLease()
	lease.EndedBy = cause
	record.State = closedRevisionState(cause, record.Manifest.Budget.Deadline, now)
	project.History = append(project.History, leaseEntry(*record, lease, cause, now, actor, ""))
}

func leaseEntry(record RevisionRecord, lease *Lease, cause HistoryCause, at time.Time, actor, nativeID string) HistoryEntry {
	entry := revisionEntry(record, cause, at, actor)
	entry.Digest = lease.Request.BodySHA256
	entry.AttemptID = lease.Identity.AttemptID
	entry.Generation = lease.Identity.Generation
	entry.NativeID = nativeID
	return entry
}

func (s *Store) leaseTime() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Store) changeLease(change func(*storeState) (Lease, bool, error)) (Lease, error) {
	var lease Lease
	var outcome error
	err := s.updateState(func(state *storeState) bool {
		var changed bool
		lease, changed, outcome = change(state)
		return changed
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, outcome
}

func (s *storeState) findTask(revision contracts.TaskRevision) (*projectState, *taskState) {
	project := s.Projects[revision.ProjectID]
	if project == nil {
		return nil, nil
	}
	return project, project.Tasks[revision.TaskID]
}

func (s *storeState) activeLease(identity LeaseIdentity) (*projectState, *taskState, RevisionRecord, *Lease, error) {
	project, task := s.findTask(identity.Revision)
	if task == nil || task.Current != identity.Revision.Revision {
		return nil, nil, RevisionRecord{}, nil, ErrLeaseInactive
	}
	record := task.Revisions[task.Current]
	lease := record.latestLease()
	if record.State != contracts.InProgress || lease == nil || lease.Identity != identity {
		return nil, nil, RevisionRecord{}, nil, ErrLeaseInactive
	}
	return project, task, record, lease, nil
}
