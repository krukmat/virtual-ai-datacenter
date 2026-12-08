package profiles_test

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestActiveUsesTheExactProfileRevisionAndApprovalWindow(t *testing.T) {
	first := exampleProfile()
	second := exampleProfile()
	second.Ref.Revision++
	second.Variant.Revision = "weights-v2"
	registry := newRegistry(t, []profiles.Profile{first, second}, nil)

	for _, profile := range []profiles.Profile{first, second} {
		got, err := registry.Active(profile.Ref, profile.Approval.ApprovedAt)
		if err != nil || !reflect.DeepEqual(got, profile) {
			t.Fatalf("Active(%+v) = %+v, %v, want %+v", profile.Ref, got, err, profile)
		}
	}
	unknown := profiles.Ref{ID: first.Ref.ID, Revision: second.Ref.Revision + 1}
	for _, test := range []struct {
		name string
		ref  profiles.Ref
		at   time.Time
		want error
	}{
		{"unknown revision", unknown, first.Approval.ApprovedAt, profiles.ErrProfileNotFound},
		{"different identifier case", profiles.Ref{ID: "Patch", Revision: 1}, first.Approval.ApprovedAt, profiles.ErrProfileNotFound},
		{"before approval", first.Ref, first.Approval.ApprovedAt.Add(-time.Nanosecond), profiles.ErrProfileNotYetValid},
		{"before expiration", first.Ref, first.Approval.ExpiresAt.Add(-time.Nanosecond), nil},
		{"at expiration", first.Ref, first.Approval.ExpiresAt, profiles.ErrProfileExpired},
		{"missing evaluation time", first.Ref, time.Time{}, profiles.ErrInvalidLookupTime},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := registry.Active(test.ref, test.at); !errors.Is(err, test.want) {
				t.Fatalf("Active error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestRevocationIsEffectiveAtItsInstantForOneRevision(t *testing.T) {
	first := exampleProfile()
	second := exampleProfile()
	second.Ref.Revision++
	revokedAt := first.Approval.ApprovedAt.Add(time.Hour)
	otherZone := time.FixedZone("other", -3*60*60)
	revocations := []profiles.Revocation{{Ref: first.Ref, At: revokedAt.In(otherZone)}}
	registry := newRegistry(t, []profiles.Profile{first, second}, revocations)
	revocations[0].At = time.Time{}

	if _, err := registry.Active(first.Ref, revokedAt.Add(-time.Nanosecond)); err != nil {
		t.Fatalf("Active before revocation = %v", err)
	}
	if _, err := registry.Active(first.Ref, revokedAt); !errors.Is(err, profiles.ErrProfileRevoked) {
		t.Fatalf("Active at revocation = %v, want %v", err, profiles.ErrProfileRevoked)
	}
	if _, err := registry.Active(second.Ref, revokedAt); err != nil {
		t.Fatalf("other revision at revocation = %v", err)
	}
	if got, ok := registry.Lookup(first.Ref); !ok || !reflect.DeepEqual(got, first) {
		t.Fatalf("historical record = %+v, %t, want %+v", got, ok, first)
	}
}

func TestRegistryRetainsAndReturnsIndependentCopies(t *testing.T) {
	snapshot := []profiles.Profile{exampleProfile()}
	want := exampleProfile()
	registry := newRegistry(t, snapshot, nil)
	mutateProfile(&snapshot[0])

	active, err := registry.Active(want.Ref, want.Approval.ApprovedAt)
	if err != nil || !reflect.DeepEqual(active, want) {
		t.Fatalf("Active after modifying snapshot = %+v, %v, want %+v", active, err, want)
	}
	mutateProfile(&active)

	lookedUp, ok := registry.Lookup(want.Ref)
	if !ok || !reflect.DeepEqual(lookedUp, want) {
		t.Fatalf("Lookup after modifying Active result = %+v, %t, want %+v", lookedUp, ok, want)
	}
	mutateProfile(&lookedUp)
	if got, ok := registry.Lookup(want.Ref); !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("Lookup after modifying Lookup result = %+v, %t, want %+v", got, ok, want)
	}
}

func TestRegistryRejectsMalformedProfiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*profiles.Profile)
	}{
		{"missing identifier", func(p *profiles.Profile) { p.Ref.ID = " " }},
		{"missing revision", func(p *profiles.Profile) { p.Ref.Revision = 0 }},
		{"missing scope", func(p *profiles.Profile) { p.Scope.Class = "" }},
		{"unknown model configuration", func(p *profiles.Profile) { p.Variant.Runtime = "" }},
		{"unknown context limit", func(p *profiles.Profile) { p.Limits.MaxContextTokens = 0 }},
		{"unknown output limit", func(p *profiles.Profile) { p.Limits.MaxOutputTokens = 0 }},
		{"negative retention", func(p *profiles.Profile) { p.DataPolicy.MaxRetention = -1 }},
		{"missing service", func(p *profiles.Profile) { p.DataPolicy.Destinations = nil }},
		{"missing worker allowlist", func(p *profiles.Profile) { p.DataPolicy.Destinations[0].WorkerIDs = nil }},
		{"duplicate worker", func(p *profiles.Profile) {
			p.DataPolicy.Destinations[0].WorkerIDs = []string{"worker-1", "worker-1"}
		}},
		{"duplicate service", func(p *profiles.Profile) {
			p.DataPolicy.Destinations = append(p.DataPolicy.Destinations, p.DataPolicy.Destinations[0])
		}},
		{"missing evidence", func(p *profiles.Profile) { p.Evidence.Artifacts = nil }},
		{"unpinned evidence", func(p *profiles.Profile) { p.Evidence.Artifacts[0].Digest = contracts.SHA256{} }},
		{"missing denominator", func(p *profiles.Profile) { p.Evidence.N = 0 }},
		{"inconsistent counts", func(p *profiles.Profile) { p.Evidence.K = p.Evidence.N + 1 }},
		{"unexplained exclusion", func(p *profiles.Profile) { p.Evidence.Exclusions[0].Reason = "" }},
		{"evidence after approval", func(p *profiles.Profile) { p.Evidence.At = p.Approval.ApprovedAt.Add(time.Second) }},
		{"missing approval policy", func(p *profiles.Profile) { p.Approval.Policy = contracts.ArtifactRef{} }},
		{"missing approver", func(p *profiles.Profile) { p.Approval.ApprovedBy = "" }},
		{"missing start of approval", func(p *profiles.Profile) { p.Approval.ApprovedAt = time.Time{} }},
		{"empty approval window", func(p *profiles.Profile) { p.Approval.ExpiresAt = p.Approval.ApprovedAt }},
	} {
		t.Run(test.name, func(t *testing.T) {
			profile := exampleProfile()
			test.change(&profile)
			if got, err := profiles.NewRegistry([]profiles.Profile{profile}, nil); err == nil || got != nil {
				t.Fatalf("NewRegistry = %v, %v, want no registry and an error", got, err)
			}
		})
	}
}

func TestRegistryRejectsConflictingSnapshotEntries(t *testing.T) {
	profile := exampleProfile()
	revocation := profiles.Revocation{Ref: profile.Ref, At: profile.Approval.ApprovedAt}
	for _, test := range []struct {
		name        string
		snapshot    []profiles.Profile
		revocations []profiles.Revocation
	}{
		{"duplicate profile revision", []profiles.Profile{profile, profile}, nil},
		{"unknown revoked revision", nil, []profiles.Revocation{revocation}},
		{"missing revocation date", []profiles.Profile{profile}, []profiles.Revocation{{Ref: profile.Ref}}},
		{"duplicate revocation", []profiles.Profile{profile}, []profiles.Revocation{revocation, revocation}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := profiles.NewRegistry(test.snapshot, test.revocations); err == nil || got != nil {
				t.Fatalf("NewRegistry = %v, %v, want no registry and an error", got, err)
			}
		})
	}
}

func TestDeclaredCapabilityIsSeparateFromAccreditation(t *testing.T) {
	profile := exampleProfile()
	observation := profiles.CapabilityObservation{
		Source: "catalog", ObservedAt: profile.Approval.ApprovedAt,
		ServiceID: "service-1", WorkerID: "worker-1", Model: "declared-model",
		MaxContextTokens: 4096, MaxOutputTokens: 256,
		SupportsChat: true, SupportsStrictSchema: true, Available: true,
	}
	profile.Variant.Model = observation.Model
	profile.Limits = profiles.Limits{MaxContextTokens: observation.MaxContextTokens, MaxOutputTokens: observation.MaxOutputTokens}
	profile.DataPolicy.Destinations = []contracts.InferenceDestination{
		{ServiceID: observation.ServiceID, WorkerIDs: []string{observation.WorkerID}},
	}
	profile.Evidence = profiles.Evidence{}
	profile.Approval = profiles.Approval{}
	if got, err := profiles.NewRegistry([]profiles.Profile{profile}, nil); err == nil || got != nil {
		t.Fatalf("NewRegistry with only declared capability = %v, %v, want no registry and an error", got, err)
	}
	registry := newRegistry(t, nil, nil)
	if _, err := registry.Active(profile.Ref, observation.ObservedAt); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("Active with only declared capability = %v, want %v", err, profiles.ErrProfileNotFound)
	}
}

func newRegistry(t *testing.T, snapshot []profiles.Profile, revocations []profiles.Revocation) *profiles.Registry {
	t.Helper()
	registry, err := profiles.NewRegistry(snapshot, revocations)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func exampleProfile() profiles.Profile {
	approved := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	return profiles.Profile{
		Ref:   profiles.Ref{ID: "patch", Revision: 1},
		Scope: profiles.Scope{Class: "bounded patch", MaxImpact: "local", Difficulty: "isolated validation", Languages: []string{"Go"}, Tools: []string{"go test"}},
		Variant: profiles.Variant{
			Model: "model", Revision: "weights-v1", Quantization: "bf16", Tokenizer: "tokenizer-v1",
			Template: "template-v1", Runtime: "runtime-v1", Configuration: "config-v1",
		},
		Limits: profiles.Limits{MaxContextTokens: 4096, MaxOutputTokens: 256},
		DataPolicy: contracts.DataPolicy{
			Destinations: []contracts.InferenceDestination{
				{ServiceID: "service-1", WorkerIDs: []string{"worker-1", "worker-2"}},
				{ServiceID: "service-2", WorkerIDs: []string{"worker-1"}},
			},
		},
		Evidence: profiles.Evidence{
			Artifacts: []contracts.ArtifactRef{artifact("results")}, At: approved.Add(-time.Hour), N: 30, K: 30,
			Exclusions: []profiles.Exclusion{{CaseID: "infra-1", Reason: "independently verified outage"}},
		},
		Approval: profiles.Approval{
			ProjectID: "project", Policy: artifact("policy"), ApprovedBy: "reviewer",
			ApprovedAt: approved, ExpiresAt: approved.Add(24 * time.Hour),
		},
	}
}

func artifact(location string) contracts.ArtifactRef {
	return contracts.ArtifactRef{
		Location: location, Digest: sha256.Sum256([]byte(location)), SizeBytes: uint64(len(location)),
	}
}

func mutateProfile(profile *profiles.Profile) {
	profile.Scope.Languages[0] = "changed"
	profile.Scope.Tools[0] = "changed"
	profile.DataPolicy.Destinations[0].WorkerIDs[0] = "changed"
	profile.DataPolicy.Destinations[1].ServiceID = "changed"
	profile.Evidence.Artifacts[0].Location = "changed"
	profile.Evidence.Exclusions[0].Reason = "changed"
}
