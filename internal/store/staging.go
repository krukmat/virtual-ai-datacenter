package store

import (
	"errors"
	"slices"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/artifacts"
	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

var (
	ErrCandidateUnavailable = errors.New("current staged candidate is unavailable")
	ErrCandidateRejected    = errors.New("candidate is outside the authorized proposal contract")
)

// StagedCandidate fixes one native result and the exact patch bytes in the
// private store. The patch can be retrieved for independent validation.
type StagedCandidate struct {
	Identity     LeaseIdentity           `json:"identity"`
	Native       horde.RequestRef        `json:"native"`
	Profile      profiles.Ref            `json:"profile"`
	Snapshot     contracts.ArtifactRef   `json:"snapshot"`
	Base         contracts.GitBase       `json:"base"`
	PatchRef     contracts.ArtifactRef   `json:"patch_ref"`
	WorkerID     string                  `json:"worker_id"`
	Model        string                  `json:"model"`
	NativeState  string                  `json:"native_state"`
	FinishReason string                  `json:"finish_reason"`
	Proposal     contracts.PatchProposal `json:"proposal"`
}

// HasCandidate reports whether dispatch observed an eligible native generation.
// That observation still needs to pass the staging transaction.
func (p DispatchProgress) HasCandidate() bool { return p.candidate != nil }

// StageCandidate retains the exact observed result and completes the active
// lease in one transaction. Repeating an identical observation is idempotent.
func (s *Store) StageCandidate(progress DispatchProgress, actor string) (StagedCandidate, error) {
	observation := progress.candidate
	if observation == nil || !validLeaseActor(actor) {
		return StagedCandidate{}, ErrInvalidInput
	}
	var staged StagedCandidate
	var outcome error
	if err := s.updateState(func(state *storeState) bool {
		var changed bool
		staged, changed, outcome = s.stageCandidate(state, observation, actor)
		return changed
	}); err != nil {
		return StagedCandidate{}, err
	}
	return staged, outcome
}

func (s *Store) stageCandidate(state *storeState, observation *dispatchCandidate, actor string) (StagedCandidate, bool, error) {
	identity := observation.lease
	project, task := state.findTask(identity.Revision)
	if task == nil || task.Current != identity.Revision.Revision {
		return StagedCandidate{}, false, ErrLeaseInactive
	}
	record := task.Revisions[task.Current]
	lease := record.latestLease()
	if lease == nil || lease.Identity != identity || lease.Receipt == nil || *lease.Receipt != observation.ref ||
		lease.ReplayUntil.IsZero() {
		return StagedCandidate{}, false, ErrLeaseInactive
	}
	now := s.leaseTime()
	if record.Staged != nil && record.State == contracts.Validating {
		if _, err := s.currentCandidateContext(project, record, lease); err != nil {
			return StagedCandidate{}, false, err
		}
		if record.Staged.matchesObservation(observation) {
			return *record.Staged, false, nil
		}
		return StagedCandidate{}, false, ErrIdentityConflict
	}
	if record.State != contracts.InProgress || lease.EndedBy != "" {
		return StagedCandidate{}, false, ErrLeaseInactive
	}
	if !now.Before(lease.ExpiresAt) {
		return StagedCandidate{}, false, ErrLeaseExpired
	}
	result := observation.result
	if !eligibleGeneration(lease, result) {
		return StagedCandidate{}, false, ErrCandidateRejected
	}
	patchRef, err := stagedPatchReference(result.Proposal, record.Manifest)
	now, contextErr := s.currentCandidateContext(project, record, lease)
	if contextErr != nil {
		return StagedCandidate{}, false, contextErr
	}
	if !now.Before(lease.ExpiresAt) {
		return StagedCandidate{}, false, ErrLeaseExpired
	}
	if err != nil {
		retireLease(project, &record, LeaseFailed, now, actor)
		task.Revisions[task.Current] = record
		return StagedCandidate{}, true, err
	}
	staged := StagedCandidate{
		Identity: identity, Native: observation.ref, Profile: lease.Profile, Snapshot: lease.Snapshot,
		Base: record.Manifest.Base, PatchRef: patchRef, WorkerID: result.WorkerID, Model: result.Model,
		NativeState: result.NativeState, FinishReason: result.FinishReason,
		Proposal: contracts.PatchProposal{Patch: result.Proposal.Patch, Files: slices.Clone(result.Proposal.Files)},
	}
	record.Staged = &staged
	retireLease(project, &record, LeaseCompleted, now, actor)
	entry := revisionEntry(record, CandidateStaged, now, actor)
	entry.Digest = patchRef.Digest
	project.History = append(project.History, entry)
	task.Revisions[task.Current] = record
	return staged, true, nil
}

// LookupStagedCandidate obtains a candidate still eligible for independent
// validation under the current revision, snapshot, profile and deadline.
func (s *Store) LookupStagedCandidate(identity LeaseIdentity) (StagedCandidate, error) {
	state, err := s.readState()
	if err != nil {
		return StagedCandidate{}, err
	}
	project, task := state.findTask(identity.Revision)
	if task == nil || task.Current != identity.Revision.Revision {
		return StagedCandidate{}, ErrCandidateUnavailable
	}
	record := task.Revisions[task.Current]
	if record.State != contracts.Validating || record.Staged == nil || record.Staged.Identity != identity {
		return StagedCandidate{}, ErrCandidateUnavailable
	}
	if _, err := s.currentCandidateContext(project, record, record.latestLease()); err != nil {
		return StagedCandidate{}, err
	}
	return *record.Staged, nil
}

// cancelStagedCandidate fences publication without changing the historical
// completion of the native generation.
func (s *Store) cancelStagedCandidate(state *storeState, identity LeaseIdentity, actor string) (Lease, bool, bool) {
	project, task := state.findTask(identity.Revision)
	if task == nil || task.Current != identity.Revision.Revision {
		return Lease{}, false, false
	}
	record := task.Revisions[task.Current]
	if record.Staged == nil || record.Staged.Identity != identity {
		return Lease{}, false, false
	}
	lease := *record.latestLease()
	switch record.State {
	case contracts.Canceled:
		return lease, false, true
	case contracts.Validating:
		record.State = contracts.Canceled
		task.Revisions[task.Current] = record
		entry := revisionEntry(record, CandidateCanceled, s.leaseTime(), actor)
		entry.Digest = record.Staged.PatchRef.Digest
		project.History = append(project.History, entry)
		return lease, true, true
	default:
		return Lease{}, false, false
	}
}

func (s *Store) currentCandidateContext(project *projectState, record RevisionRecord, lease *Lease) (time.Time, error) {
	manifest := record.Manifest
	snapshot, err := project.currentSnapshot(manifest.Task, manifest.PlanRevision)
	if err != nil {
		return time.Time{}, err
	}
	if snapshot.Ref != lease.Snapshot {
		return time.Time{}, ErrCandidateUnavailable
	}
	now := s.leaseTime()
	if !now.Before(manifest.Budget.Deadline) {
		return now, ErrLeaseExpired
	}
	if _, err := project.activeProfile(manifest.Task.ProjectID, lease.Profile, now); err != nil {
		return now, err
	}
	return now, nil
}

func (c StagedCandidate) matchesObservation(observation *dispatchCandidate) bool {
	result := observation.result
	return c.Identity == observation.lease && c.Native == observation.ref && c.WorkerID == result.WorkerID &&
		c.Model == result.Model && c.NativeState == result.NativeState && c.FinishReason == result.FinishReason &&
		c.Proposal.Patch == result.Proposal.Patch && slices.Equal(c.Proposal.Files, result.Proposal.Files)
}

func (c StagedCandidate) validFor(record RevisionRecord) bool {
	if record.State != contracts.Validating && record.State != contracts.Accepted &&
		record.State != contracts.Canceled && record.State != contracts.Obsolete {
		return false
	}
	lease := record.latestLease()
	if lease == nil || lease.EndedBy != LeaseCompleted || lease.Receipt == nil || lease.ReplayUntil.IsZero() ||
		c.Identity != lease.Identity || c.Native != *lease.Receipt || c.Profile != lease.Profile ||
		c.Snapshot != lease.Snapshot || c.Base != record.Manifest.Base {
		return false
	}
	ref, err := stagedPatchReference(c.Proposal, record.Manifest)
	return err == nil && c.PatchRef == ref && eligibleGeneration(lease, horde.Candidate{
		WorkerID: c.WorkerID, Model: c.Model, NativeState: c.NativeState, FinishReason: c.FinishReason,
	})
}

func eligibleGeneration(lease *Lease, result horde.Candidate) bool {
	return result.NativeState == "ok" && result.FinishReason == "stop" && result.Model == lease.Request.Model &&
		slices.Contains(lease.Request.WorkerIDs, result.WorkerID)
}

func stagedPatchReference(proposal contracts.PatchProposal, manifest contracts.TaskManifest) (contracts.ArtifactRef, error) {
	metadata, err := artifacts.ValidateProposal(proposal, manifest.Base, manifest.ChangeScope)
	if err != nil {
		return contracts.ArtifactRef{}, ErrCandidateRejected
	}
	return contracts.ArtifactRef{
		Location: "sha256:" + digestKey(metadata.Digest), Digest: metadata.Digest, SizeBytes: metadata.SizeBytes,
	}, nil
}
