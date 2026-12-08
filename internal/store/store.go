package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

var (
	ErrBusy             = errDiskStoreBusy
	ErrCommitUncertain  = errDiskStoreUncertain
	ErrInvalidState     = errDiskStoreCorrupt
	ErrInvalidInput     = errors.New("invalid coordinator storage input")
	ErrIdentityConflict = errors.New("record identity already has different content")
	ErrEventNotFound    = errors.New("event does not exist")
	ErrRevisionNotFound = errors.New("task revision does not exist")
	ErrStaleRevision    = errors.New("revision ordinal precedes the current revision")
	ErrStateTooLarge    = errDiskStoreTooLarge
)

const stateSchemaVersion = 1

// Store holds the coordinator state in a dedicated local directory.
type Store struct {
	disk  *diskStore
	clock func() time.Time
}

type storeState struct {
	Version  uint16                                `json:"version"`
	Projects map[contracts.ProjectID]*projectState `json:"projects"`
	leases   leaseIndex
}

type projectState struct {
	Events          map[contracts.EventID]EventRecord `json:"events"`
	Tasks           map[contracts.TaskID]*taskState   `json:"tasks"`
	History         []HistoryEntry                    `json:"history"`
	ProfileRegistry *profileRegistryState             `json:"profile_registry,omitempty"`
	Snapshots       *snapshotState                    `json:"snapshots,omitempty"`
}

type taskState struct {
	Current   contracts.Revision                    `json:"current"`
	Revisions map[contracts.Revision]RevisionRecord `json:"revisions"`
}

// Initialize claims a new empty directory and writes the initial state.
func Initialize(dir string) (*Store, error) {
	payload, err := json.Marshal(storeState{
		Version:  stateSchemaVersion,
		Projects: map[contracts.ProjectID]*projectState{},
	})
	if err != nil {
		return nil, err
	}
	disk, err := initializeDiskStore(dir, payload)
	if err != nil {
		return nil, err
	}
	return &Store{disk: disk}, nil
}

// Open verifies an existing store and its state before allowing further access.
func Open(dir string) (*Store, error) {
	disk, err := openDiskStore(dir)
	if err != nil {
		return nil, err
	}
	store := &Store{disk: disk}
	if _, err := store.readState(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *Store) readState() (*storeState, error) {
	payload, err := s.disk.read()
	if err != nil {
		return nil, err
	}
	return decodeState(payload)
}

func (s *Store) updateState(change func(*storeState) bool) error {
	return s.changeState(s.disk.update, change)
}

func (s *Store) changeState(update func(func([]byte) ([]byte, error)) error, change func(*storeState) bool) error {
	return update(func(payload []byte) ([]byte, error) {
		state, err := decodeState(payload)
		if err != nil {
			return nil, err
		}
		if !change(state) {
			return nil, nil
		}
		next, err := json.Marshal(state)
		if err != nil {
			return nil, err
		}
		if err := state.checkLeaseCapacity(len(next)); err != nil {
			return nil, err
		}
		return next, nil
	})
}

func decodeState(payload []byte) (*storeState, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var state storeState
	if err := decoder.Decode(&state); err != nil {
		return nil, fmt.Errorf("%w: decode records: %v", ErrInvalidState, err)
	}
	if decoder.Decode(new(json.RawMessage)) != io.EOF {
		return nil, fmt.Errorf("%w: extra data after records", ErrInvalidState)
	}
	if state.Version != stateSchemaVersion || state.Projects == nil {
		return nil, fmt.Errorf("%w: unsupported record format", ErrInvalidState)
	}
	state.leases = leaseIndex{
		attempts:   make(map[string]*Lease),
		operations: make(map[operationIdentity]struct{}),
		receipts:   make(map[nativeIdentity]struct{}),
	}
	for projectID, project := range state.Projects {
		if !state.leases.validProject(projectID, project) {
			return nil, fmt.Errorf("%w: inconsistent project records", ErrInvalidState)
		}
	}
	if err := state.checkLeaseCapacity(len(payload)); err != nil {
		return nil, fmt.Errorf("%w: insufficient lease capacity", ErrInvalidState)
	}
	return &state, nil
}

func (i *leaseIndex) validProject(projectID contracts.ProjectID, project *projectState) bool {
	if !validID(string(projectID)) || project == nil || project.Events == nil || project.Tasks == nil ||
		!project.validProfileRegistry(projectID) {
		return false
	}
	if len(project.Events) == 0 {
		return len(project.Tasks) == 0 && len(project.History) == 0 && project.ProfileRegistry != nil && project.Snapshots == nil
	}
	if len(project.History) == 0 {
		return false
	}
	for eventID, event := range project.Events {
		if !validID(string(eventID)) || event.ProjectID != projectID || event.EventID != eventID {
			return false
		}
	}
	for taskID, task := range project.Tasks {
		if !i.validTask(projectID, taskID, task, project.Events) {
			return false
		}
	}
	if !project.validSnapshots(projectID) {
		return false
	}
	history := make(map[string]*leaseHistory)
	obsoleted := make(map[contracts.TaskRevision]bool)
	rejections := make(map[contracts.TaskRevision]AdmissionReason)
	staged := make(map[contracts.TaskRevision]bool)
	canceled := make(map[contracts.TaskRevision]bool)
	for _, entry := range project.History {
		if entry.ProjectID != projectID || entry.At.IsZero() || entry.At.Location() != time.UTC || !validID(entry.Actor) ||
			(entry.AdmissionReason != "" && (entry.Cause != AdmissionRejected || entry.AttemptID != "")) {
			return false
		}
		if _, ok := project.Events[entry.EventID]; !ok {
			return false
		}
		if entry.Cause == RevisionObsoleted {
			obsoleted[contracts.TaskRevision{ProjectID: projectID, TaskID: entry.TaskID, Revision: entry.Revision}] = true
		}
		if entry.AttemptID != "" {
			task := project.Tasks[entry.TaskID]
			if task == nil {
				return false
			}
			record := task.Revisions[entry.Revision]
			lease := i.attempts[entry.AttemptID]
			trace := history[entry.AttemptID]
			if trace == nil {
				trace = &leaseHistory{}
				history[entry.AttemptID] = trace
			}
			if record.Manifest.EventID != entry.EventID || !trace.observe(entry, record, lease) {
				return false
			}
			continue
		}
		if entry.Generation != 0 || entry.NativeID != "" {
			return false
		}
		switch entry.Cause {
		case EventRecorded, EventConflict:
			if entry.TaskID != "" || entry.Revision != 0 {
				return false
			}
		case RevisionRecorded, RevisionConflict, RevisionObsoleted, ValidationReserved, ValidationObserved, CandidatePublished:
			task := project.Tasks[entry.TaskID]
			if task == nil || task.Revisions[entry.Revision].Manifest.EventID != entry.EventID {
				return false
			}
		case AdmissionRejected:
			task := project.Tasks[entry.TaskID]
			if task == nil || entry.AdmissionReason.revisionState() == "" {
				return false
			}
			record := task.Revisions[entry.Revision]
			if record.Manifest.EventID != entry.EventID || record.Digest != entry.Digest {
				return false
			}
			rejections[record.Manifest.Task] = entry.AdmissionReason
		case CandidateStaged:
			task := project.Tasks[entry.TaskID]
			if task == nil {
				return false
			}
			record := task.Revisions[entry.Revision]
			if record.Staged == nil || record.Manifest.EventID != entry.EventID || staged[record.Manifest.Task] ||
				record.Staged.PatchRef.Digest != entry.Digest {
				return false
			}
			trace := history[record.Staged.Identity.AttemptID]
			if trace == nil || !trace.closed {
				return false
			}
			staged[record.Manifest.Task] = true
		case CandidateCanceled:
			task := project.Tasks[entry.TaskID]
			if task == nil {
				return false
			}
			record := task.Revisions[entry.Revision]
			revision := record.Manifest.Task
			if !staged[revision] || canceled[revision] || record.Manifest.EventID != entry.EventID ||
				record.Staged.PatchRef.Digest != entry.Digest ||
				(record.State != contracts.Canceled && record.State != contracts.Obsolete) {
				return false
			}
			canceled[revision] = true
		default:
			return false
		}
	}
	for _, task := range project.Tasks {
		current := task.Revisions[task.Current]
		if current.State == contracts.Obsolete && !obsoleted[current.Manifest.Task] {
			return false
		}
		if current.Admission == nil {
			switch current.State {
			case contracts.Rejected, contracts.Blocked, contracts.Replan, contracts.Exhausted:
				if rejections[current.Manifest.Task].revisionState() != current.State {
					return false
				}
			}
		}
		for _, record := range task.Revisions {
			if (record.Staged != nil) != staged[record.Manifest.Task] {
				return false
			}
			if record.Staged != nil && record.State == contracts.Canceled && !canceled[record.Manifest.Task] {
				return false
			}
			for _, lease := range record.Attempts {
				trace := history[lease.Identity.AttemptID]
				if trace == nil || !trace.reserved || trace.bound != (lease.Receipt != nil) || trace.closed != (lease.EndedBy != "") {
					return false
				}
			}
		}
	}
	return validPublicationHistory(project)
}

func (i *leaseIndex) validTask(projectID contracts.ProjectID, taskID contracts.TaskID, task *taskState, events map[contracts.EventID]EventRecord) bool {
	if task == nil || task.Current == 0 || task.Revisions[task.Current].State == "" {
		return false
	}
	for ordinal, record := range task.Revisions {
		if record.Manifest.Task != (contracts.TaskRevision{ProjectID: projectID, TaskID: taskID, Revision: ordinal}) ||
			!validManifestIdentity(record.Manifest) || ordinal > task.Current {
			return false
		}
		if _, ok := events[record.Manifest.EventID]; !ok {
			return false
		}
		if ordinal < task.Current && record.State != contracts.Obsolete {
			return false
		}
		if !i.validRevisionLeases(record) {
			return false
		}
		if record.Staged != nil && !record.Staged.validFor(record) {
			return false
		}
	}
	return true
}

func validID(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value)
}
