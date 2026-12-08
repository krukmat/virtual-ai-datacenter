package profiles

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// CapabilityObservation records what one source reported at a given instant.
// Source identifies the catalog, report or publisher. An empty WorkerID denotes
// a service-wide observation, which cannot establish the capabilities of a worker.
type CapabilityObservation struct {
	Source                string
	ObservedAt            time.Time
	ServiceID             string
	WorkerID              string
	Model                 string
	MaxContextTokens      uint64
	MaxOutputTokens       uint64
	SupportsChat          bool
	SupportsStrictSchema  bool
	SupportsJSONSchema    bool `json:",omitempty"`
	RefusesPromptOverflow bool `json:",omitempty"`
	Available             bool
}

// ProvenanceObservation records a claim about a worker's variant with any
// associated references. The source and time belong to this claim.
type ProvenanceObservation struct {
	Source     string
	ObservedAt time.Time
	ServiceID  string
	WorkerID   string
	Variant    Variant
	Artifacts  []contracts.ArtifactRef
}

func (p Profile) validateCompatibility() error {
	compatibility := p.Compatibility
	evidence := p.Evidence
	if p.Variant != (Variant{}) || !evidence.At.IsZero() || evidence.N != 0 || evidence.K != 0 ||
		len(evidence.Artifacts) != 0 || len(evidence.Exclusions) != 0 {
		return errors.New("compatibility approval cannot include an accredited variant or evidence")
	}
	if !present(compatibility.Account) || len(compatibility.Observations) == 0 || len(p.Scope.Tools) != 0 {
		return errors.New("compatibility requires an account, capability observations and a tool-free scope")
	}
	type option struct{ service, worker, model string }
	seen := make(map[option]bool, len(compatibility.Observations))
	for _, observation := range compatibility.Observations {
		key := option{observation.ServiceID, observation.WorkerID, observation.Model}
		if !present(observation.Source, key.service, key.worker, key.model) || !utf8.ValidString(key.model) ||
			observation.ObservedAt.IsZero() || observation.ObservedAt.After(p.Approval.ApprovedAt) ||
			observation.MaxContextTokens == 0 || observation.MaxOutputTokens == 0 || seen[key] {
			return errors.New("invalid or duplicate model capability observation")
		}
		if !slices.ContainsFunc(p.DataPolicy.Destinations, func(destination contracts.InferenceDestination) bool {
			return destination.ServiceID == key.service && slices.Contains(destination.WorkerIDs, key.worker)
		}) {
			return errors.New("capability observation is outside the approved service and worker scope")
		}
		seen[key] = true
	}
	return nil
}

// CompatibleModels returns the declared names supported by every requested
// worker, in name order for deterministic selection.
func (p Profile) CompatibleModels(service, account string, workers []string, context, output uint64) []string {
	if len(workers) == 0 || !p.compatibilityFits(account, context, output) {
		return nil
	}
	support := make(map[string]map[string]bool)
	for _, observation := range p.Compatibility.Observations {
		if !observation.supports(service, context, output) || !observation.SupportsStrictSchema {
			continue
		}
		if support[observation.Model] == nil {
			support[observation.Model] = make(map[string]bool)
		}
		support[observation.Model][observation.WorkerID] = true
	}
	var models []string
	for model, supported := range support {
		if !slices.ContainsFunc(workers, func(worker string) bool { return !supported[strings.ToLower(worker)] }) {
			models = append(models, model)
		}
	}
	slices.Sort(models)
	return models
}

// CompatibleOptions returns worker-specific observations for non-strict JSON
// Schema with overflow refusal. Older strict-schema approvals remain readable.
func (p Profile) CompatibleOptions(service, account string, context, output uint64) []CapabilityObservation {
	if !p.compatibilityFits(account, context, output) {
		return nil
	}
	var options []CapabilityObservation
	for _, observation := range p.Compatibility.Observations {
		if observation.supports(service, context, output) && observation.RefusesPromptOverflow &&
			(observation.SupportsJSONSchema || observation.SupportsStrictSchema) {
			options = append(options, observation)
		}
	}
	return options
}

func (p Profile) compatibilityFits(account string, context, output uint64) bool {
	return p.Compatibility != nil && p.Compatibility.Account == account &&
		context > 0 && output > 0 && context <= p.Limits.MaxContextTokens && output <= p.Limits.MaxOutputTokens
}

func (o CapabilityObservation) supports(service string, context, output uint64) bool {
	return o.ServiceID == service && o.WorkerID != "" && o.Available && o.SupportsChat &&
		context <= o.MaxContextTokens && output <= o.MaxOutputTokens
}
