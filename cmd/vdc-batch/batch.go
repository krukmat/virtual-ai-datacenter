package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
)

type batchInput struct {
	Tasks []batchTask
}

type batchTask struct {
	Manifest  contracts.TaskManifest
	Event     []byte
	Messages  []horde.Message
	Artifacts []store.SnapshotArtifact
}

type batchPolicy struct {
	Origin, Account, Actor string
	Profiles               []profiles.Profile
	Tasks                  []taskAuthorization
}

type taskAuthorization struct {
	Task                           contracts.TaskRevision
	Profile                        profiles.Ref
	PublicInput                    bool
	Request                        horde.Request
	AvailableWorkers               []string
	ModelKudos                     map[string]int `json:",omitempty"`
	InputTokens, ContextMargin     uint64
	QueueWindow, DataRetention     time.Duration
	ReplayRetention, LeaseDuration time.Duration
}

type taskResult struct {
	Task        contracts.TaskRevision  `json:"task"`
	State       contracts.RevisionState `json:"state,omitempty"`
	Reason      string                  `json:"reason,omitempty"`
	Candidate   *store.LeaseIdentity    `json:"candidate,omitempty"`
	Publication *store.Publication      `json:"publication,omitempty"`
	Patch       []byte                  `json:"patch,omitempty"`
	Report      []byte                  `json:"report,omitempty"`
}

func (input batchInput) validate() error {
	if len(input.Tasks) == 0 {
		return errors.New("batch requires at least one task")
	}
	type taskKey struct {
		project contracts.ProjectID
		task    contracts.TaskID
	}
	seen := make(map[taskKey]bool, len(input.Tasks))
	for _, item := range input.Tasks {
		task := item.Manifest.Task
		key := taskKey{task.ProjectID, task.TaskID}
		if seen[key] {
			return errors.New("a batch may reference one revision per project task")
		}
		seen[key] = true
	}
	return nil
}

func (policy batchPolicy) authorizations() (map[contracts.TaskRevision]taskAuthorization, error) {
	if policy.Actor == "" || strings.TrimSpace(policy.Actor) != policy.Actor || len(policy.Actor) > 128 {
		return nil, errors.New("operator policy requires a valid actor")
	}
	authorizations := make(map[contracts.TaskRevision]taskAuthorization, len(policy.Tasks))
	for _, item := range policy.Tasks {
		if _, exists := authorizations[item.Task]; exists {
			return nil, errors.New("operator policy defines more than one authorization for a revision")
		}
		if item.Request.OperationKey != "" || len(item.Request.Messages) != 0 ||
			len(item.Request.Models) != 0 || len(item.Request.WorkerModels) != 0 || item.LeaseDuration <= 0 {
			return nil, errors.New("operator authorization requires a positive lease duration and leaves operation identity, messages and model alternatives to the coordinator")
		}
		authorizations[item.Task] = item
	}
	return authorizations, nil
}

func advanceBatch(ctx context.Context, coordinator *store.Store, client *horde.Client, input batchInput,
	authorizations map[contracts.TaskRevision]taskAuthorization, actor string, register bool) []taskResult {
	results := make([]taskResult, len(input.Tasks))
	// Record all revisions first so snapshot resolution sees the full plan.
	for i, item := range input.Tasks {
		manifest := item.Manifest
		result := &results[i]
		result.Task = manifest.Task
		if !register {
			continue
		}
		if ctx.Err() != nil {
			result.Reason = "INTERRUPTED"
			continue
		}
		if _, err := coordinator.RecordEvent(manifest.Task.ProjectID, manifest.EventID, item.Event, actor); err != nil {
			result.Reason = reasonFor(err, "EVENT_RECORD_FAILED")
			continue
		}
		if _, err := coordinator.RecordRevision(manifest, actor); err != nil {
			result.Reason = reasonFor(err, "REVISION_RECORD_FAILED")
		}
	}
	// Store fences each remote exchange under its mutation lock. A submission
	// returns a receipt before generation finishes, so native work can overlap.
	for i, item := range input.Tasks {
		if results[i].Reason != "" {
			continue
		}
		authorization, authorized := authorizations[item.Manifest.Task]
		reason := advanceTask(ctx, coordinator, client, item, authorization, authorized, actor)
		result := readResult(coordinator, item, false)
		if reason != "" {
			result.Reason = reason
		}
		results[i] = result
	}
	return results
}

func advanceTask(ctx context.Context, coordinator *store.Store, client *horde.Client, item batchTask,
	authorization taskAuthorization, authorized bool, actor string) string {
	if ctx.Err() != nil {
		return "INTERRUPTED"
	}
	manifest := item.Manifest
	record, err := matchingRevision(coordinator, manifest)
	if err != nil {
		return reasonFor(err, "REVISION_UNAVAILABLE")
	}
	switch record.State {
	case contracts.Received, contracts.Blocked, contracts.InProgress:
	default:
		return ""
	}
	if !authorized {
		return string(store.AdmissionAuthorization)
	}
	pinned, err := coordinator.PinSnapshot(manifest.Task, manifest.PlanRevision, item.Messages, item.Artifacts)
	if err != nil {
		return reasonFor(err, "SNAPSHOT_FAILED")
	}
	profile, err := coordinator.LookupProfile(manifest.Task.ProjectID, authorization.Profile)
	if err != nil {
		return reasonFor(err, "PROFILE_UNAVAILABLE")
	}
	if profile.Compatibility != nil && !authorization.PublicInput {
		return string(store.AdmissionAuthorization)
	}
	if profile.Compatibility != nil && authorization.Request.Model != "" {
		return "AUTHORIZATION_MISMATCH"
	}
	attempt := batchAttemptID(manifest.Task)
	lease, err := coordinator.LookupLease(manifest.Task, attempt)
	if errors.Is(err, store.ErrLeaseNotFound) && len(record.Attempts) == 0 {
		lease, err = reserveTask(coordinator, client, authorization, profile, manifest, pinned, attempt, actor)
		if errors.Is(err, store.ErrIdentityConflict) || errors.Is(err, store.ErrLeaseIneligible) {
			// A competing invocation may have reserved this same revision.
			if known, findErr := coordinator.LookupLease(manifest.Task, attempt); findErr == nil {
				lease, err = known, nil
			}
		}
	}
	if err != nil {
		return reasonFor(err, "RESERVATION_UNAVAILABLE")
	}
	if lease.Profile != authorization.Profile || lease.Snapshot != pinned.Ref ||
		!matchesAuthorizedRequest(client, authorization, pinned.Messages, lease) {
		return "AUTHORIZATION_MISMATCH"
	}
	if lease.EndedBy != "" {
		return ""
	}
	progress, err := coordinator.AdvanceDispatch(ctx, lease.Identity, client, actor)
	if err != nil {
		return reasonFor(err, "DISPATCH_FAILED")
	}
	if progress.HasCandidate() {
		if _, err := coordinator.StageCandidate(progress, actor); err != nil {
			return reasonFor(err, "STAGING_FAILED")
		}
	}
	return ""
}

func matchesAuthorizedRequest(client *horde.Client, authorization taskAuthorization, messages []horde.Message, lease store.Lease) bool {
	request, frozen := authorization.Request, lease.Request
	if len(frozen.Models) != 0 {
		quote, ok := horde.MaxModelKudos(frozen.Models, authorization.ModelKudos)
		if !ok || quote > frozen.MaxKudos || frozen.MaxKudos > request.MaxKudos ||
			slices.ContainsFunc(frozen.WorkerIDs, func(worker string) bool { return !slices.Contains(request.WorkerIDs, worker) }) {
			return false
		}
		request.Models, request.WorkerModels = frozen.Models, frozen.WorkerModels
		request.WorkerIDs, request.MaxKudos = frozen.WorkerIDs, frozen.MaxKudos
	} else if request.Model == "" {
		request.Model = frozen.Model
	}
	request.OperationKey = lease.Request.OperationKey
	request.Messages = messages
	prepared, err := client.Prepare(request)
	if err != nil {
		return false
	}
	metadata := prepared.Metadata()
	return prepared.Body() == lease.Body && metadata.Destination == lease.Request.Destination &&
		metadata.MaxPatchBytes == lease.Request.MaxPatchBytes
}

func reserveTask(coordinator *store.Store, client *horde.Client, authorization taskAuthorization,
	profile profiles.Profile, manifest contracts.TaskManifest, pinned store.ExecutionSnapshot, attempt, actor string) (store.Lease, error) {
	request := authorization.Request
	if profile.Compatibility == nil {
		if request.Model != "" && request.Model != profile.Variant.Model {
			return store.Lease{}, store.ErrLeaseIneligible
		}
		request.Model = profile.Variant.Model
	} else {
		destination := client.Destination()
		if profile.Compatibility.Account != destination.Account {
			return store.Lease{}, profiles.ErrProfileNotFound
		}
		if request.MaxContextLength <= 0 || request.MaxCompletionTokens <= 0 {
			return store.Lease{}, store.ErrInvalidInput
		}
		if err := selectModelOptions(&request, authorization, profile, manifest, destination); err != nil {
			return store.Lease{}, err
		}
	}
	request.OperationKey = horde.NewOperationKey()
	request.Messages = pinned.Messages
	prepared, err := client.Prepare(request)
	if err != nil {
		return store.Lease{}, err
	}
	evidence := store.AdmissionEvidence{
		PlanRevision: pinned.PlanRevision, Snapshot: pinned.Ref, Profile: authorization.Profile,
		Variant: profile.Variant, PublicInput: authorization.PublicInput, Destination: prepared.Metadata().Destination,
		AvailableWorkers: authorization.AvailableWorkers, ModelKudos: authorization.ModelKudos, InputTokens: authorization.InputTokens,
		ContextMargin: authorization.ContextMargin, QueueWindow: authorization.QueueWindow,
		DataRetention: authorization.DataRetention, ReplayRetention: authorization.ReplayRetention,
	}
	return coordinator.AdmitAndReserve(authorization.Task, attempt, time.Now().Add(authorization.LeaseDuration), prepared, evidence, actor)
}

func batchAttemptID(task contracts.TaskRevision) string {
	identity, _ := json.Marshal(task)
	return fmt.Sprintf("attempt-%x", sha256.Sum256(identity))
}

func matchingRevision(coordinator *store.Store, manifest contracts.TaskManifest) (store.RevisionRecord, error) {
	record, err := coordinator.CurrentRevision(manifest.Task.ProjectID, manifest.Task.TaskID)
	if err != nil {
		return store.RevisionRecord{}, err
	}
	if record.Manifest.Task != manifest.Task {
		return store.RevisionRecord{}, store.ErrStaleRevision
	}
	contents, err := json.Marshal(manifest)
	if err != nil || sha256.Sum256(contents) != record.Digest {
		return store.RevisionRecord{}, store.ErrIdentityConflict
	}
	return record, nil
}

func readResults(coordinator *store.Store, input batchInput, export bool) []taskResult {
	results := make([]taskResult, len(input.Tasks))
	for i, item := range input.Tasks {
		results[i] = readResult(coordinator, item, export)
	}
	return results
}

func readResult(coordinator *store.Store, item batchTask, export bool) taskResult {
	result := taskResult{Task: item.Manifest.Task}
	record, err := matchingRevision(coordinator, item.Manifest)
	if err != nil {
		result.Reason = reasonFor(err, "REVISION_UNAVAILABLE")
		return result
	}
	result.State = record.State
	if record.Staged != nil && record.State == contracts.Validating {
		result.Candidate = &record.Staged.Identity
	}
	if record.State == contracts.Accepted {
		if export {
			publication, patch, report, err := coordinator.LookupPublishedEvidence(result.Task)
			if err != nil {
				result.Reason = reasonFor(err, "PUBLICATION_UNAVAILABLE")
			} else {
				result.Publication, result.Patch, result.Report = &publication, patch, report
			}
		} else if publication, err := coordinator.LookupPublication(result.Task); err == nil {
			result.Publication = &publication
		} else {
			result.Reason = reasonFor(err, "PUBLICATION_UNAVAILABLE")
		}
	} else if len(record.Attempts) != 0 {
		last := record.Attempts[len(record.Attempts)-1]
		if last.EndedBy != "" && last.EndedBy != store.LeaseCompleted {
			result.Reason = string(last.EndedBy)
		}
	} else if record.State != contracts.Received {
		history, err := coordinator.History(result.Task.ProjectID)
		if err != nil {
			result.Reason = reasonFor(err, "HISTORY_UNAVAILABLE")
		} else {
			for i := len(history) - 1; i >= 0; i-- {
				entry := history[i]
				if entry.TaskID == result.Task.TaskID && entry.Revision == result.Task.Revision && entry.AdmissionReason != "" {
					result.Reason = string(entry.AdmissionReason)
					break
				}
			}
		}
	}
	return result
}

func reasonFor(err error, fallback string) string {
	var admission *store.AdmissionError
	var native *horde.APIError
	switch {
	case errors.As(err, &admission):
		return string(admission.Reason)
	case errors.Is(err, store.ErrDispatchUncertain):
		return "DISPATCH_UNCERTAIN"
	case errors.As(err, &native):
		return string(native.Kind)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "INTERRUPTED"
	case errors.Is(err, store.ErrIdentityConflict):
		return "IDENTITY_CONFLICT"
	case errors.Is(err, store.ErrStaleRevision):
		return "STALE_REVISION"
	case errors.Is(err, store.ErrDependencyUnavailable):
		return string(store.AdmissionDependencies)
	case errors.Is(err, profiles.ErrProfileNotFound), errors.Is(err, profiles.ErrProfileRevoked),
		errors.Is(err, profiles.ErrProfileExpired), errors.Is(err, profiles.ErrProfileNotYetValid):
		return string(store.AdmissionAuthorization)
	case errors.Is(err, store.ErrModelIncompatible):
		return string(store.AdmissionCompatibility)
	case errors.Is(err, store.ErrLeaseExpired):
		return "LEASE_EXPIRED"
	case errors.Is(err, store.ErrCandidateRejected):
		return "CANDIDATE_REJECTED"
	case errors.Is(err, store.ErrBusy):
		return "STORE_BUSY"
	case errors.Is(err, store.ErrCommitUncertain):
		return "STORE_COMMIT_UNCERTAIN"
	default:
		return fallback
	}
}
