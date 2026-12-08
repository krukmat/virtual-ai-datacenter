// Package profiles holds versioned project approvals and declared observations.
package profiles

import (
	"errors"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// Ref identifies one revision of a profile. ID is opaque and case-sensitive.
type Ref struct {
	ID       string
	Revision contracts.Revision
}

// Scope describes the work covered by the approval.
type Scope struct {
	Class      string
	MaxImpact  string
	Difficulty string
	Languages  []string
	Tools      []string
}

// Variant identifies the model and each part of its material configuration.
type Variant struct {
	Model         string
	Revision      string
	Quantization  string
	Tokenizer     string
	Template      string
	Runtime       string
	Configuration string
}

type Limits struct {
	MaxContextTokens uint64
	MaxOutputTokens  uint64
}

type Exclusion struct {
	CaseID string
	Reason string
}

// Evidence references the independently evaluated cases retained by their owners.
// N is the full evaluable denominator, K counts successes, and At dates the evidence.
type Evidence struct {
	Artifacts  []contracts.ArtifactRef
	At         time.Time
	N          uint64
	K          uint64
	Exclusions []Exclusion
}

// Approval records the project's decision against a referenced acceptance policy.
type Approval struct {
	ProjectID  contracts.ProjectID
	Policy     contracts.ArtifactRef
	ApprovedBy string
	ApprovedAt time.Time
	ExpiresAt  time.Time
}

// Compatibility authorizes declared technical options for one submitting
// account. Observations describe capabilities, not past task outcomes.
type Compatibility struct {
	Account      string
	Observations []CapabilityObservation
}

// Profile records the scope, effective limits and worker allowlist of one approval.
type Profile struct {
	Ref           Ref
	Scope         Scope
	Variant       Variant
	Limits        Limits
	DataPolicy    contracts.DataPolicy
	Evidence      Evidence
	Approval      Approval
	Compatibility *Compatibility `json:"Compatibility,omitempty"`
}

func (p Profile) validate() error {
	if !p.Ref.valid() {
		return errors.New("profile requires an identifier and a positive revision")
	}
	if !present(p.Scope.Class, p.Scope.MaxImpact, p.Scope.Difficulty) ||
		!validSet(p.Scope.Languages) || !validSet(p.Scope.Tools) {
		return errors.New("invalid profile scope")
	}
	if p.Limits.MaxContextTokens == 0 || p.Limits.MaxOutputTokens == 0 {
		return errors.New("profile requires positive context and output limits")
	}
	if err := validateDataPolicy(p.DataPolicy); err != nil {
		return err
	}
	approval := p.Approval
	if !present(string(approval.ProjectID), approval.ApprovedBy) || !validArtifact(approval.Policy) {
		return errors.New("profile requires a project approval and a pinned acceptance policy")
	}
	if approval.ApprovedAt.IsZero() || approval.ExpiresAt.IsZero() || !approval.ExpiresAt.After(approval.ApprovedAt) ||
		p.Evidence.At.After(approval.ApprovedAt) {
		return errors.New("invalid profile approval dates")
	}
	if p.Compatibility != nil {
		return p.validateCompatibility()
	}
	if !present(p.Variant.Model, p.Variant.Revision, p.Variant.Quantization,
		p.Variant.Tokenizer, p.Variant.Template, p.Variant.Runtime, p.Variant.Configuration) {
		return errors.New("incomplete model variant")
	}
	return p.Evidence.validate()
}

func (r Ref) valid() bool {
	return r.Revision > 0 && present(r.ID)
}

func validateDataPolicy(policy contracts.DataPolicy) error {
	if policy.MaxRetention < 0 || len(policy.Destinations) == 0 {
		return errors.New("profile requires a worker allowlist and nonnegative retention")
	}
	services := make([]string, 0, len(policy.Destinations))
	for _, destination := range policy.Destinations {
		services = append(services, destination.ServiceID)
		if len(destination.WorkerIDs) == 0 || !validSet(destination.WorkerIDs) {
			return errors.New("each profile service requires explicit, distinct worker identifiers")
		}
	}
	if !validSet(services) {
		return errors.New("profile requires distinct service identifiers")
	}
	return nil
}

func (e Evidence) validate() error {
	if len(e.Artifacts) == 0 || e.N == 0 || e.K > e.N || e.At.IsZero() {
		return errors.New("profile requires dated evidence with references and consistent case counts")
	}
	for _, artifact := range e.Artifacts {
		if !validArtifact(artifact) {
			return errors.New("profile evidence requires a pinned artifact reference")
		}
	}
	cases := make([]string, 0, len(e.Exclusions))
	for _, exclusion := range e.Exclusions {
		if !present(exclusion.Reason) {
			return errors.New("profile evidence exclusions require a reason")
		}
		cases = append(cases, exclusion.CaseID)
	}
	if !validSet(cases) {
		return errors.New("profile evidence exclusions require distinct case identifiers")
	}
	return nil
}

func validArtifact(ref contracts.ArtifactRef) bool {
	return present(ref.Location) && ref.Digest != (contracts.SHA256{}) && ref.SizeBytes > 0
}

func validSet(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists || !present(value) {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func present(values ...string) bool {
	for _, value := range values {
		if value == "" || strings.TrimSpace(value) != value {
			return false
		}
	}
	return true
}
