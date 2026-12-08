package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// EventRecord identifies the batch by project and event and fixes its input digest.
type EventRecord struct {
	ProjectID contracts.ProjectID `json:"project_id"`
	EventID   contracts.EventID   `json:"event_id"`
	Digest    contracts.SHA256    `json:"digest"`
}

// RevisionRecord holds the immutable manifest and the observed revision state.
type RevisionRecord struct {
	Publication       *Publication            `json:"publication,omitempty"`
	Validation        *validationReservation  `json:"validation_reservation,omitempty"`
	ValidationReports []validationRecord      `json:"validation_reports,omitempty"`
	Staged            *StagedCandidate        `json:"staged_candidate,omitempty"`
	Manifest          contracts.TaskManifest  `json:"manifest"`
	Digest            contracts.SHA256        `json:"digest"`
	State             contracts.RevisionState `json:"state"`
	Admission         *leaseAdmission         `json:"admission,omitempty"`
	Attempts          []Lease                 `json:"attempts,omitempty"`
}

type HistoryCause string

const (
	EventRecorded        HistoryCause = "event_recorded"
	EventConflict        HistoryCause = "event_conflict"
	RevisionRecorded     HistoryCause = "revision_recorded"
	RevisionConflict     HistoryCause = "revision_conflict"
	RevisionObsoleted    HistoryCause = "revision_obsoleted"
	AdmissionRejected    HistoryCause = "admission_rejected"
	LeaseReserved        HistoryCause = "lease_reserved"
	LeaseReceiptBound    HistoryCause = "lease_receipt_bound"
	LeaseReceiptConflict HistoryCause = "lease_receipt_conflict"
	LeaseCompleted       HistoryCause = "lease_completed"
	LeaseFailed          HistoryCause = "lease_failed"
	LeaseExpired         HistoryCause = "lease_expired"
	LeaseCanceled        HistoryCause = "lease_canceled"
	LeaseUncertain       HistoryCause = "lease_uncertain"
	CandidateStaged      HistoryCause = "candidate_staged"
	CandidateCanceled    HistoryCause = "candidate_canceled"
	ValidationReserved   HistoryCause = "validation_reserved"
	ValidationObserved   HistoryCause = "validation_observed"
	CandidatePublished   HistoryCause = "candidate_published"
)

// HistoryEntry records a committed observation in project order.
type HistoryEntry struct {
	AdmissionReason AdmissionReason     `json:"admission_reason,omitempty"`
	At              time.Time           `json:"at"`
	Actor           string              `json:"actor"`
	Cause           HistoryCause        `json:"cause"`
	ProjectID       contracts.ProjectID `json:"project_id"`
	EventID         contracts.EventID   `json:"event_id"`
	TaskID          contracts.TaskID    `json:"task_id,omitempty"`
	Revision        contracts.Revision  `json:"revision,omitempty"`
	Digest          contracts.SHA256    `json:"digest"`
	AttemptID       string              `json:"attempt_id,omitempty"`
	Generation      uint64              `json:"generation,omitempty"`
	NativeID        string              `json:"native_id,omitempty"`
}

// RecordEvent records the batch or returns the original record for identical input.
func (s *Store) RecordEvent(projectID contracts.ProjectID, eventID contracts.EventID, input []byte, actor string) (EventRecord, error) {
	if !validID(string(projectID)) || !validID(string(eventID)) || !validID(actor) || len(input) == 0 {
		return EventRecord{}, fmt.Errorf("%w: event requires project, ID, input bytes and actor", ErrInvalidInput)
	}
	event := EventRecord{ProjectID: projectID, EventID: eventID, Digest: sha256.Sum256(input)}
	var result EventRecord
	var outcome error
	err := s.updateState(func(state *storeState) bool {
		project := state.Projects[projectID]
		if project == nil {
			project = &projectState{
				Events: map[contracts.EventID]EventRecord{},
				Tasks:  map[contracts.TaskID]*taskState{},
			}
			state.Projects[projectID] = project
		}
		entry := HistoryEntry{
			At: time.Now().UTC(), Actor: actor, Cause: EventRecorded,
			ProjectID: projectID, EventID: eventID, Digest: event.Digest,
		}
		if existing, ok := project.Events[eventID]; ok {
			if existing.Digest == event.Digest {
				result = existing
				return false
			}
			entry.Cause = EventConflict
			outcome = ErrIdentityConflict
		} else {
			project.Events[eventID] = event
			result = event
		}
		project.History = append(project.History, entry)
		return true
	})
	if err != nil {
		return EventRecord{}, err
	}
	return result, outcome
}

// RecordRevision records an immutable manifest and supersedes an earlier revision.
func (s *Store) RecordRevision(manifest contracts.TaskManifest, actor string) (RevisionRecord, error) {
	if !validManifestIdentity(manifest) || !validID(actor) {
		return RevisionRecord{}, fmt.Errorf("%w: invalid manifest version, identity, plan ordinal or actor", ErrInvalidInput)
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		return RevisionRecord{}, fmt.Errorf("%w: encode manifest: %v", ErrInvalidInput, err)
	}
	revision := RevisionRecord{Digest: sha256.Sum256(payload), State: contracts.Received}
	if err := json.Unmarshal(payload, &revision.Manifest); err != nil {
		return RevisionRecord{}, fmt.Errorf("%w: decode manifest: %v", ErrInvalidInput, err)
	}

	var result RevisionRecord
	var outcome error
	err = s.updateState(func(state *storeState) bool {
		identity := manifest.Task
		project := state.Projects[identity.ProjectID]
		if project == nil {
			outcome = ErrEventNotFound
			return false
		}
		task := project.Tasks[identity.TaskID]
		now := s.leaseTime()
		if task != nil {
			if existing, ok := task.Revisions[identity.Revision]; ok {
				if existing.Digest == revision.Digest {
					result = existing
					return false
				}
				entry := revisionEntry(existing, RevisionConflict, now, actor)
				entry.Digest = revision.Digest
				project.History = append(project.History, entry)
				outcome = ErrIdentityConflict
				return true
			}
		}
		if _, ok := project.Events[manifest.EventID]; !ok {
			outcome = ErrEventNotFound
			return false
		}
		if task == nil {
			task = &taskState{Revisions: map[contracts.Revision]RevisionRecord{}}
			project.Tasks[identity.TaskID] = task
		} else {
			if identity.Revision < task.Current {
				outcome = ErrStaleRevision
				return false
			}
			previous := task.Revisions[task.Current]
			if err := project.invalidateDependents(previous, now, actor); err != nil {
				outcome = err
				return false
			}
			if err := project.obsoleteRevision(&previous, now, actor); err != nil {
				outcome = err
				return false
			}
			task.Revisions[task.Current] = previous
		}
		task.Current = identity.Revision
		task.Revisions[identity.Revision] = revision
		project.History = append(project.History, revisionEntry(revision, RevisionRecorded, now, actor))
		result = revision
		return true
	})
	if err != nil {
		return RevisionRecord{}, err
	}
	return result, outcome
}

func (p *projectState) obsoleteRevision(record *RevisionRecord, now time.Time, actor string) error {
	switch record.State {
	case contracts.InProgress:
		if !validLeaseActor(actor) {
			return ErrInvalidInput
		}
		retireLease(p, record, RevisionObsoleted, now, actor)
	case contracts.Obsolete:
	default:
		record.State = contracts.Obsolete
		p.History = append(p.History, revisionEntry(*record, RevisionObsoleted, now, actor))
	}
	return nil
}

func validManifestIdentity(manifest contracts.TaskManifest) bool {
	return manifest.SchemaVersion == contracts.ManifestVersion &&
		validID(string(manifest.Task.ProjectID)) && validID(string(manifest.Task.TaskID)) &&
		validID(string(manifest.EventID)) && manifest.Task.Revision > 0 && manifest.PlanRevision > 0
}

func revisionEntry(record RevisionRecord, cause HistoryCause, at time.Time, actor string) HistoryEntry {
	task := record.Manifest.Task
	return HistoryEntry{
		At: at, Actor: actor, Cause: cause, Digest: record.Digest,
		ProjectID: task.ProjectID, EventID: record.Manifest.EventID, TaskID: task.TaskID, Revision: task.Revision,
	}
}

// CurrentRevision returns the current revision of a task.
func (s *Store) CurrentRevision(projectID contracts.ProjectID, taskID contracts.TaskID) (RevisionRecord, error) {
	state, err := s.readState()
	if err != nil {
		return RevisionRecord{}, err
	}
	project := state.Projects[projectID]
	if project == nil || project.Tasks[taskID] == nil {
		return RevisionRecord{}, ErrRevisionNotFound
	}
	task := project.Tasks[taskID]
	return task.Revisions[task.Current], nil
}

// History returns a project's committed history in storage order.
func (s *Store) History(projectID contracts.ProjectID) ([]HistoryEntry, error) {
	state, err := s.readState()
	if err != nil {
		return nil, err
	}
	if project := state.Projects[projectID]; project != nil {
		return project.History, nil
	}
	return nil, nil
}
