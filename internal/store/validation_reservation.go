package store

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

type validationReservation struct {
	Request validation.Request `json:"request"`
	At      time.Time          `json:"at"`
}

// ReserveCandidateValidation binds one request to the current staged attempt
// and the coordinator's independently selected CI run before execution.
// Identical replay reads the original reservation without granting another run.
func (s *Store) ReserveCandidateValidation(identity LeaseIdentity, id string, run validation.RunIdentity, actor string) (validation.Request, error) {
	if !boundedLeaseID(id) || !validLeaseActor(actor) {
		return validation.Request{}, ErrInvalidInput
	}
	var result validation.Request
	var outcome error
	err := s.updateState(func(state *storeState) bool {
		project, task := state.findTask(identity.Revision)
		if task == nil || task.Current != identity.Revision.Revision {
			outcome = ErrCandidateUnavailable
			return false
		}
		record := task.Revisions[task.Current]
		if record.Staged == nil || record.Staged.Identity != identity {
			outcome = ErrCandidateUnavailable
			return false
		}
		if record.Validation != nil {
			request := record.Validation.Request
			if request.ID != id || request.Run != run {
				outcome = ErrIdentityConflict
			} else {
				result = request
			}
			return false
		}
		if record.State != contracts.Validating {
			outcome = ErrCandidateUnavailable
			return false
		}
		now, err := s.currentCandidateContext(project, record, record.latestLease())
		if err != nil {
			outcome = err
			return false
		}
		stagedAt := project.stagedTime(record.Manifest.Task)
		deadline := stagedAt.Add(record.Manifest.Budget.ValidationWindow)
		if record.Manifest.Budget.Deadline.Before(deadline) {
			deadline = record.Manifest.Budget.Deadline
		}
		request := validation.Request{
			ID: id, Candidate: identity, Profile: record.Staged.Profile,
			Snapshot: record.Staged.Snapshot, Base: record.Staged.Base, Patch: record.Staged.PatchRef,
			Scope: record.Manifest.ChangeScope, Acceptance: record.Manifest.Acceptance,
			Deadline: deadline.UTC(), Run: run,
		}
		reserved := validationReservation{Request: request, At: now}
		if !validValidationReservation(record, reserved, stagedAt) {
			outcome = ErrValidationMismatch
			return false
		}
		if project.containsValidationID(id) || project.containsValidationReservation(id) {
			outcome = ErrIdentityConflict
			return false
		}
		record.Validation = &reserved
		task.Revisions[task.Current] = record
		entry := revisionEntry(record, ValidationReserved, now, actor)
		entry.Digest = reserved.digest()
		project.History = append(project.History, entry)
		result = request
		return true
	})
	if err != nil {
		return validation.Request{}, err
	}
	return result, outcome
}

// LookupCandidateValidation reads the durable request for a current candidate.
func (s *Store) LookupCandidateValidation(identity LeaseIdentity) (validation.Request, error) {
	state, err := s.readState()
	if err != nil {
		return validation.Request{}, err
	}
	_, task := state.findTask(identity.Revision)
	if task == nil || task.Current != identity.Revision.Revision {
		return validation.Request{}, ErrCandidateUnavailable
	}
	record := task.Revisions[task.Current]
	if record.Validation == nil || record.Validation.Request.Candidate != identity {
		return validation.Request{}, ErrCandidateUnavailable
	}
	return record.Validation.Request, nil
}

func (p *projectState) containsValidationReservation(id string) bool {
	for _, task := range p.Tasks {
		for _, record := range task.Revisions {
			if record.Validation != nil && record.Validation.Request.ID == id {
				return true
			}
		}
	}
	return false
}

func validValidationReservation(record RevisionRecord, reserved validationReservation, stagedAt time.Time) bool {
	request := reserved.Request
	return !stagedAt.IsZero() && !reserved.At.Before(stagedAt) && reserved.At.Before(request.Deadline) &&
		validation.CheckGoRequest(request) == nil &&
		matchesValidationContract(record, request, validation.Report{StartedAt: reserved.At}, stagedAt)
}

func (r validationReservation) digest() contracts.SHA256 {
	payload, _ := json.Marshal(r.Request) // Request contains only JSON-serializable fields.
	return contentReference(payload).Digest
}

func (r RevisionRecord) matchesValidationReservation(request validation.Request, report validation.Report) bool {
	if r.Manifest.Base.Repository != validation.GoRepository {
		return true // Historical synthetic path.
	}
	return r.Validation != nil && reflect.DeepEqual(r.Validation.Request, request) &&
		!report.StartedAt.Before(r.Validation.At)
}
