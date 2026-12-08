package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

// AdmissionEvidence is supplied by the trusted coordinator. The approved
// variant and snapshot identify the token measurement for accredited work.
// For compatibility, InputTokens bounds the snapshot across eligible models
// and PublicInput confirms the operator authorized those exact inputs as public.
type AdmissionEvidence struct {
	PlanRevision     contracts.Revision
	Snapshot         contracts.ArtifactRef
	Profile          profiles.Ref
	Variant          profiles.Variant
	PublicInput      bool
	Destination      horde.Destination
	AvailableWorkers []string
	ModelKudos       map[string]int // Upper bounds for these messages and native limits.
	InputTokens      uint64
	ContextMargin    uint64
	QueueWindow      time.Duration
	DataRetention    time.Duration
	ReplayRetention  time.Duration
}

type AdmissionReason string

const (
	AdmissionInvalidManifest AdmissionReason = "INVALID_MANIFEST"
	AdmissionDependencies    AdmissionReason = "DEPENDENCY_UNAVAILABLE"
	AdmissionAccreditation   AdmissionReason = "CAPABILITY_NOT_ACCREDITED" // Historical journal entries.
	AdmissionAuthorization   AdmissionReason = "PROFILE_NOT_AUTHORIZED"
	AdmissionCompatibility   AdmissionReason = "MODEL_INCOMPATIBLE"
	AdmissionPerimeter       AdmissionReason = "PROFILE_OR_DATA_POLICY"
	AdmissionPreparedInput   AdmissionReason = "PREPARED_INPUT_MISMATCH"
	AdmissionContextLimit    AdmissionReason = "CONTEXT_OR_OUTPUT_LIMIT"
	AdmissionPoolUnavailable AdmissionReason = "POOL_UNAVAILABLE"
	AdmissionDeadline        AdmissionReason = "DEADLINE_EXCEEDED"
	AdmissionTimeWindow      AdmissionReason = "INSUFFICIENT_TIME_WINDOW"
	AdmissionBudget          AdmissionReason = "BUDGET_EXHAUSTED"
)

var ErrModelIncompatible = errors.New("no authorized model matches the requested capabilities")

// AdmissionError exposes a stable rejection reason without including inputs or
// request bodies. Its cause preserves the storage or profile error.
type AdmissionError struct {
	Reason AdmissionReason
	cause  error
}

func (e *AdmissionError) Error() string { return fmt.Sprintf("admission: %s: %v", e.Reason, e.cause) }
func (e *AdmissionError) Unwrap() error { return e.cause }

func (r AdmissionReason) revisionState() contracts.RevisionState {
	switch r {
	case AdmissionInvalidManifest:
		return contracts.Rejected
	case AdmissionDependencies, AdmissionPoolUnavailable:
		return contracts.Blocked
	case AdmissionAccreditation, AdmissionAuthorization, AdmissionCompatibility, AdmissionPerimeter, AdmissionPreparedInput, AdmissionContextLimit, AdmissionTimeWindow:
		return contracts.Replan
	case AdmissionDeadline, AdmissionBudget:
		return contracts.Exhausted
	default:
		return ""
	}
}

// AdmitAndReserve authorizes and durably reserves the exact prepared request.
// All profile, dependency and budget checks use the same locked store state.
func (s *Store) AdmitAndReserve(identity contracts.TaskRevision, attemptID string, expiresAt time.Time, prepared horde.PreparedRequest, evidence AdmissionEvidence, actor string) (Lease, error) {
	evidence.AvailableWorkers = slices.Clone(evidence.AvailableWorkers)
	return s.reserveLease(identity, attemptID, expiresAt, prepared, actor, &evidence)
}

func checkAdmission(project *projectState, record RevisionRecord, prepared horde.PreparedRequest, request horde.PreparedMetadata, evidence AdmissionEvidence, now, expiresAt time.Time) *AdmissionError {
	manifest := record.Manifest
	if !validAdmissionManifest(manifest) {
		return &AdmissionError{AdmissionInvalidManifest, ErrInvalidInput}
	}
	snapshot, err := project.currentSnapshot(manifest.Task, evidence.PlanRevision)
	if err != nil {
		reason := AdmissionInvalidManifest
		if errors.Is(err, ErrDependencyUnavailable) || errors.Is(err, ErrSnapshotNotFound) {
			reason = AdmissionDependencies
		}
		return &AdmissionError{reason, err}
	}
	profile, err := project.activeProfile(manifest.Task.ProjectID, evidence.Profile, now)
	if err != nil {
		return &AdmissionError{AdmissionAuthorization, err}
	}
	if !profileCovers(profile.Scope, manifest.Requirements) {
		return &AdmissionError{AdmissionAuthorization, ErrLeaseIneligible}
	}
	if expiresAt.After(now) {
		if _, err := project.activeProfile(manifest.Task.ProjectID, evidence.Profile, expiresAt.Add(-time.Nanosecond)); err != nil {
			return &AdmissionError{AdmissionAuthorization, err}
		}
	}
	if !authorizedDestination(profile, manifest.Requirements.DataPolicy, request, evidence) {
		return &AdmissionError{AdmissionPerimeter, ErrLeaseIneligible}
	}
	messages, contextLimit := prepared.Context()
	if evidence.Snapshot != snapshot.Ref || !slices.Equal(messages, snapshot.Messages) {
		return &AdmissionError{AdmissionPreparedInput, ErrLeaseIneligible}
	}
	if !fitsContext(profile.Limits, manifest.Requirements, request, contextLimit, evidence) || uint64(request.MaxPatchBytes) > manifest.ChangeScope.MaxBytes {
		return &AdmissionError{AdmissionContextLimit, ErrLeaseIneligible}
	}
	if failure := checkModelAuthorization(profile, manifest, request, contextLimit, evidence); failure != nil {
		return failure
	}
	if !includes(evidence.AvailableWorkers, request.WorkerIDs) {
		return &AdmissionError{AdmissionPoolUnavailable, ErrLeaseIneligible}
	}
	budget := manifest.Budget
	if !now.Before(budget.Deadline) {
		return &AdmissionError{AdmissionDeadline, ErrLeaseExpired}
	}
	if !expiresAt.After(now) || expiresAt.After(budget.Deadline.Add(-budget.ValidationWindow)) ||
		evidence.QueueWindow < 0 || evidence.QueueWindow >= expiresAt.Sub(now) {
		return &AdmissionError{AdmissionTimeWindow, ErrLeaseExpired}
	}
	if expiresAt.Sub(now) > budget.GenerationWindow || !allowsLease(budget, record.Attempts, request) {
		return &AdmissionError{AdmissionBudget, ErrLeaseBudget}
	}
	return nil
}

func checkModelAuthorization(profile profiles.Profile, manifest contracts.TaskManifest, request horde.PreparedMetadata, contextLimit int, evidence AdmissionEvidence) *AdmissionError {
	if profile.Compatibility == nil {
		if profile.Variant != evidence.Variant {
			return &AdmissionError{AdmissionCompatibility, ErrLeaseIneligible}
		}
		if request.Model != profile.Variant.Model {
			return &AdmissionError{AdmissionPreparedInput, ErrLeaseIneligible}
		}
		return nil
	}
	required := manifest.Requirements
	if !evidence.PublicInput || required.Class != "code" || required.Impact != "low" ||
		!slices.Equal(required.Languages, []string{"Go"}) || len(required.Tools) != 0 ||
		!validation.AllowsGoMaintenance(manifest) || profile.Compatibility.Account != request.Destination.Account {
		return &AdmissionError{AdmissionAuthorization, ErrLeaseIneligible}
	}
	if len(request.Models) == 0 {
		models := profile.CompatibleModels(request.Destination.Instance, request.Destination.Account, request.WorkerIDs,
			uint64(contextLimit), uint64(request.MaxCompletionTokens))
		if !slices.Contains(models, request.Model) {
			return &AdmissionError{AdmissionCompatibility, ErrModelIncompatible}
		}
		return nil
	}
	options := profile.CompatibleOptions(request.Destination.Instance, request.Destination.Account,
		uint64(contextLimit), uint64(request.MaxCompletionTokens))
	eligible := make(map[horde.WorkerModel]bool, len(options))
	for _, option := range options {
		eligible[horde.WorkerModel{WorkerID: option.WorkerID, Model: option.Model}] = true
	}
	for _, pair := range request.WorkerModels {
		if !eligible[pair] {
			return &AdmissionError{AdmissionCompatibility, ErrModelIncompatible}
		}
	}
	if kudos, ok := horde.MaxModelKudos(request.Models, evidence.ModelKudos); !ok || kudos > request.MaxKudos {
		return &AdmissionError{AdmissionBudget, ErrLeaseBudget}
	}
	return nil
}

func profileCovers(scope profiles.Scope, required contracts.TaskRequirements) bool {
	// Impact and difficulty are labels defined by the project policy. With no
	// ordering in that policy contract, only an exact label is authorized.
	return scope.Class == required.Class && scope.MaxImpact == required.Impact &&
		scope.Difficulty == required.Difficulty && includes(scope.Languages, required.Languages) &&
		includes(scope.Tools, required.Tools)
}

func authorizedDestination(profile profiles.Profile, manifest contracts.DataPolicy, request horde.PreparedMetadata, evidence AdmissionEvidence) bool {
	return evidence.Destination == request.Destination && boundedLeaseID(request.Destination.Instance) &&
		boundedLeaseID(request.Destination.Account) && evidence.ReplayRetention > 0 &&
		evidence.DataRetention >= evidence.ReplayRetention && evidence.DataRetention <= profile.DataPolicy.MaxRetention &&
		evidence.DataRetention <= manifest.MaxRetention && workersAuthorized(profile.DataPolicy, request) &&
		workersAuthorized(manifest, request)
}

func workersAuthorized(policy contracts.DataPolicy, request horde.PreparedMetadata) bool {
	for _, destination := range policy.Destinations {
		if destination.ServiceID == request.Destination.Instance {
			return includes(destination.WorkerIDs, request.WorkerIDs)
		}
	}
	return false
}

func includes(allowed, required []string) bool {
	for _, value := range required {
		if !slices.Contains(allowed, value) {
			return false
		}
	}
	return true
}

func fitsContext(limits profiles.Limits, manifest contracts.TaskRequirements, request horde.PreparedMetadata, contextLimit int, evidence AdmissionEvidence) bool {
	if contextLimit <= 0 || request.MaxCompletionTokens <= 0 || evidence.InputTokens == 0 {
		return false
	}
	context, output := uint64(contextLimit), uint64(request.MaxCompletionTokens)
	if context > min(limits.MaxContextTokens, manifest.MaxContextTokens) ||
		output > min(context, limits.MaxOutputTokens, manifest.MaxOutputTokens) {
		return false
	}
	remaining := context - output
	return evidence.InputTokens <= remaining && evidence.ContextMargin <= remaining-evidence.InputTokens
}

func validAdmissionManifest(manifest contracts.TaskManifest) bool {
	required, budget, criteria := manifest.Requirements, manifest.Budget, manifest.Acceptance
	if !validID(manifest.Base.Repository) || !contracts.ValidCommitID(manifest.Base.Commit) ||
		!validID(manifest.Context.Objective) || !validID(required.Class) || !validID(required.Impact) ||
		!validID(required.Difficulty) || required.MaxContextTokens == 0 || required.MaxOutputTokens == 0 ||
		required.ResultFormat != horde.PatchResultFormat || required.RequiredProvenance != horde.ObservedProvenance ||
		!validManifestDataPolicy(required.DataPolicy) || !validChangeScope(manifest.ChangeScope) ||
		!validPinnedArtifact(criteria.Recipe) || !validPinnedArtifact(criteria.Environment) ||
		(criteria.IntegrationGate != (contracts.ArtifactRef{}) && !validPinnedArtifact(criteria.IntegrationGate)) || len(criteria.Checks) == 0 ||
		budget.Deadline.IsZero() || budget.GenerationWindow <= 0 || budget.ValidationWindow <= 0 || budget.MaxValidations == 0 {
		return false
	}
	checks := make(map[string]bool, len(criteria.Checks))
	for _, check := range criteria.Checks {
		if !validID(check.ID) || !contracts.ValidExpectedResult(check.ExpectedResult) || checks[check.ID] {
			return false
		}
		checks[check.ID] = true
	}
	return true
}

func validManifestDataPolicy(policy contracts.DataPolicy) bool {
	if policy.MaxRetention < 0 || len(policy.Destinations) == 0 {
		return false
	}
	services := make(map[string]bool, len(policy.Destinations))
	for _, destination := range policy.Destinations {
		if !validID(destination.ServiceID) || services[destination.ServiceID] || len(destination.WorkerIDs) == 0 {
			return false
		}
		services[destination.ServiceID] = true
		workers := make(map[string]bool, len(destination.WorkerIDs))
		for _, worker := range destination.WorkerIDs {
			if !validID(worker) || workers[worker] {
				return false
			}
			workers[worker] = true
		}
	}
	return true
}

func validChangeScope(scope contracts.ChangeScope) bool {
	if scope.MaxBytes == 0 || scope.MaxFiles == 0 || len(scope.Allowed) == 0 {
		return false
	}
	for _, path := range scope.ProtectedPaths {
		if !contracts.ValidProposalPath(path) {
			return false
		}
	}
	paths := make(map[string]bool, len(scope.Allowed))
	for _, allowed := range scope.Allowed {
		if !contracts.ValidProposalPath(allowed.Path) || paths[allowed.Path] || len(allowed.Operations) == 0 {
			return false
		}
		paths[allowed.Path] = true
		for _, path := range scope.ProtectedPaths {
			if allowed.Path == path || strings.HasPrefix(allowed.Path, path+"/") {
				return false
			}
		}
		for _, operation := range allowed.Operations {
			switch operation {
			case contracts.CreateFile, contracts.ModifyFile, contracts.DeleteFile:
			default:
				return false
			}
		}
	}
	return true
}

func validPinnedArtifact(ref contracts.ArtifactRef) bool {
	return validSnapshot(ref) && ref.SizeBytes > 0
}
