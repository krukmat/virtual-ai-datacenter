package store

import (
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

var (
	ErrPublicationUnavailable = errors.New("current candidate publication is unavailable")
	ErrValidationMismatch     = errors.New("validation evidence differs from the staged candidate contract")
	ErrValidationRejected     = errors.New("validation did not accept the staged candidate")
	ErrValidationBudget       = errors.New("no further validation is authorized for the staged candidate")
)

const publishedPatchOutput = "patch"

// Publication records the accepted candidate and its independently authenticated
// validation evidence. Only a current publication can authorize consumption.
type Publication struct {
	Candidate    LeaseIdentity         `json:"candidate"`
	Patch        contracts.ArtifactRef `json:"patch"`
	Report       contracts.ArtifactRef `json:"report"`
	Contract     contracts.ArtifactRef `json:"contract"`
	Snapshot     contracts.ArtifactRef `json:"snapshot"`
	PlanRevision contracts.Revision    `json:"plan_revision"`
	PublishedAt  time.Time             `json:"published_at"`
}

type validationDecision string

const (
	validationPublished validationDecision = "published"
	validationNegative  validationDecision = "negative_verdict"
	validationConflict  validationDecision = "conflict"
	validationMismatch  validationDecision = "contract_mismatch"
	validationInactive  validationDecision = "inactive"
	validationExhausted validationDecision = "budget_exhausted"
)

type validationRecord struct {
	Request  validation.Request    `json:"request"`
	Bytes    []byte                `json:"bytes"`
	Contract contracts.ArtifactRef `json:"contract"`
	Decision validationDecision    `json:"decision"`
	At       time.Time             `json:"at"`
}

// PublishCandidate compares independently approved evidence with the durable
// candidate and its live authorization. The project supplies the interface
// contract for the accepted patch output. Identical replay returns the original
// publication, including after obsolescence.
func (s *Store) PublishCandidate(evidence validation.VerifiedReport, outputContract SnapshotArtifact, actor string) (Publication, error) {
	request, report, payload, verified := evidence.Evidence()
	if !verified || !validLeaseActor(actor) {
		return Publication{}, ErrInvalidInput
	}
	if request.Composition != nil {
		return Publication{}, ErrValidationMismatch
	}
	var contract contracts.ArtifactRef
	if report.Verdict == validation.Pass {
		if len(outputContract.Bytes) == 0 || !artifactMatches(outputContract.Ref, outputContract.Bytes) {
			return Publication{}, ErrInvalidInput
		}
		contract = outputContract.Ref
	}

	observation := validationRecord{Request: request, Bytes: payload, Contract: contract}
	var publication Publication
	var outcome error
	err := s.updateState(func(state *storeState) bool {
		project, task := state.findTask(request.Candidate.Revision)
		if task == nil {
			outcome = ErrCandidateUnavailable
			return false
		}
		ordinal := request.Candidate.Revision.Revision
		record, ok := task.Revisions[ordinal]
		if !ok || record.Staged == nil {
			outcome = ErrCandidateUnavailable
			return false
		}
		if !record.matchesValidationReservation(request, report) {
			outcome = ErrValidationMismatch
			return false
		}
		if record.Validation == nil && project.containsValidationReservation(request.ID) {
			outcome = ErrIdentityConflict
			return false
		}
		reportRef := contentReference(payload)
		if previous := record.findValidation(reportRef, contract); previous != nil {
			switch previous.Decision {
			case validationPublished:
				publication = *record.Publication
			case validationNegative:
				outcome = ErrValidationRejected
			case validationConflict:
				outcome = ErrIdentityConflict
			case validationMismatch:
				outcome = ErrValidationMismatch
			case validationInactive:
				outcome = ErrPublicationUnavailable
			case validationExhausted:
				outcome = ErrValidationBudget
			}
			return false
		}

		stagedAt := project.stagedTime(record.Manifest.Task)
		decision, now, err := s.decideValidation(project, task, record, request, report, stagedAt)
		if now.Before(stagedAt) {
			outcome = ErrValidationMismatch
			return false
		}
		if decision == validationPublished {
			record.State = contracts.Accepted
			record.Publication = &Publication{
				Candidate: request.Candidate, Patch: record.Staged.PatchRef, Report: reportRef,
				Contract: contract, Snapshot: record.Staged.Snapshot,
				PlanRevision: record.Manifest.PlanRevision, PublishedAt: now,
			}
			task.Revisions[ordinal] = record
			patch := SnapshotArtifact{Ref: record.Staged.PatchRef, Bytes: []byte(record.Staged.Proposal.Patch)}
			if err := project.recordAcceptedOutput(record.Manifest.Task, publishedPatchOutput, outputContract, patch); err != nil {
				outcome = err
				return false
			}
			publication = *record.Publication
		}
		observation.At = now
		observation.Decision = decision
		record.ValidationReports = append(record.ValidationReports, observation)
		task.Revisions[ordinal] = record
		entry := revisionEntry(record, ValidationObserved, now, actor)
		entry.Digest = reportRef.Digest
		project.History = append(project.History, entry)
		if decision == validationPublished {
			entry.Cause = CandidatePublished
			project.History = append(project.History, entry)
		}
		outcome = err
		return true
	})
	if err != nil {
		return Publication{}, err
	}
	return publication, outcome
}

func (r RevisionRecord) findValidation(report, contract contracts.ArtifactRef) *validationRecord {
	for i := range r.ValidationReports {
		entry := &r.ValidationReports[i]
		if entry.Contract == contract && contentReference(entry.Bytes) == report {
			return entry
		}
	}
	return nil
}

func (s *Store) decideValidation(project *projectState, task *taskState, record RevisionRecord, request validation.Request, report validation.Report, stagedAt time.Time) (validationDecision, time.Time, error) {
	if record.Publication != nil || project.containsValidationID(request.ID) {
		return validationConflict, s.leaseTime(), ErrIdentityConflict
	}
	if !matchesValidationContract(record, request, report, stagedAt) {
		return validationMismatch, s.leaseTime(), ErrValidationMismatch
	}
	if task.Current != record.Manifest.Task.Revision || record.State != contracts.Validating {
		return validationInactive, s.leaseTime(), ErrLeaseInactive
	}
	now, err := s.currentCandidateContext(project, record, record.latestLease())
	if err != nil {
		if now.IsZero() {
			now = s.leaseTime()
		}
		return validationInactive, now, err
	}
	if !now.Before(request.Deadline) {
		return validationInactive, now, ErrLeaseExpired
	}
	if report.FinishedAt.After(now) {
		return validationMismatch, now, ErrValidationMismatch
	}
	if !record.allowsValidation(report.StartedAt) {
		return validationExhausted, now, ErrValidationBudget
	}
	if report.Verdict != validation.Pass {
		return validationNegative, now, ErrValidationRejected
	}
	return validationPublished, now, nil
}

func matchesValidationContract(record RevisionRecord, request validation.Request, report validation.Report, stagedAt time.Time) bool {
	candidate, manifest := record.Staged, record.Manifest
	if candidate == nil || stagedAt.IsZero() || request.Composition != nil || !boundedLeaseID(request.ID) ||
		request.Candidate != candidate.Identity || request.Profile != candidate.Profile || request.Snapshot != candidate.Snapshot ||
		request.Base != candidate.Base || request.Patch != candidate.PatchRef ||
		!reflect.DeepEqual(request.Scope, manifest.ChangeScope) || !reflect.DeepEqual(request.Acceptance, manifest.Acceptance) {
		return false
	}
	return request.Deadline.After(stagedAt) && !request.Deadline.After(manifest.Budget.Deadline) &&
		!request.Deadline.After(stagedAt.Add(manifest.Budget.ValidationWindow)) && !report.StartedAt.Before(stagedAt)
}

func (p *projectState) stagedTime(revision contracts.TaskRevision) time.Time {
	for i := len(p.History) - 1; i >= 0; i-- {
		entry := p.History[i]
		if entry.Cause == CandidateStaged && entry.TaskID == revision.TaskID && entry.Revision == revision.Revision {
			return entry.At
		}
	}
	return time.Time{}
}

func (p *projectState) containsValidationID(id string) bool {
	for _, task := range p.Tasks {
		for _, record := range task.Revisions {
			for _, observed := range record.ValidationReports {
				if observed.Request.ID == id {
					return true
				}
			}
		}
	}
	return false
}

func (r RevisionRecord) allowsValidation(startedAt time.Time) bool {
	var used uint64
	for _, observed := range r.ValidationReports {
		if observed.Decision != validationNegative {
			continue
		}
		// The bytes have already been checked on reopen.
		report, ok := observed.report()
		if !ok || report.Verdict != validation.FailInfra || startedAt.Before(report.FinishedAt) {
			return false
		}
		used++
	}
	return used < r.Manifest.Budget.MaxValidations
}

// LookupPublication reads the current accepted output in one consistent store
// snapshot. Revisions retained only for history cannot authorize consumption.
func (s *Store) LookupPublication(revision contracts.TaskRevision) (Publication, error) {
	state, err := s.readState()
	if err != nil {
		return Publication{}, err
	}
	project, task := state.findTask(revision)
	if task == nil || task.Current != revision.Revision {
		return Publication{}, ErrPublicationUnavailable
	}
	return currentPublication(project, task.Revisions[task.Current])
}

// LookupPublishedEvidence reads the original patch and verified report bytes
// with the publication that authorizes their consumption.
func (s *Store) LookupPublishedEvidence(revision contracts.TaskRevision) (Publication, []byte, []byte, error) {
	state, err := s.readState()
	if err != nil {
		return Publication{}, nil, nil, err
	}
	project, task := state.findTask(revision)
	if task == nil || task.Current != revision.Revision {
		return Publication{}, nil, nil, ErrPublicationUnavailable
	}
	record := task.Revisions[task.Current]
	publication, err := currentPublication(project, record)
	if err != nil {
		return Publication{}, nil, nil, err
	}
	for _, observation := range record.ValidationReports {
		if observation.Decision == validationPublished && contentReference(observation.Bytes) == publication.Report {
			return publication, []byte(record.Staged.Proposal.Patch), slices.Clone(observation.Bytes), nil
		}
	}
	return Publication{}, nil, nil, ErrInvalidState
}

func currentPublication(project *projectState, record RevisionRecord) (Publication, error) {
	if record.Publication == nil || record.State != contracts.Accepted {
		return Publication{}, ErrPublicationUnavailable
	}
	if _, err := project.currentSnapshot(record.Manifest.Task, record.Manifest.PlanRevision); err != nil {
		return Publication{}, err
	}
	return *record.Publication, nil
}
