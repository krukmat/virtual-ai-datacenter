package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestProfileAndSnapshotShareReopenedTransaction(t *testing.T) {
	dir, store := newRecordStore(t)
	manifest := testManifest(1)
	manifest.Context.Inputs = nil
	project := manifest.Task.ProjectID
	profile := testProfileApproval(project)
	if _, err := store.RecordProfile(profile); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent(project, manifest.EventID, []byte("event"), "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRevision(manifest, "owner"); err != nil {
		t.Fatal(err)
	}
	messages := []horde.Message{{Role: "user", Content: "authorized input"}}
	snapshot, err := store.PinSnapshot(manifest.Task, manifest.PlanRevision, messages, nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.updateState(func(state *storeState) bool {
		projectState, _ := state.findTask(manifest.Task)
		if _, err := projectState.activeProfile(project, profile.Ref, profile.Approval.ApprovedAt); err != nil {
			t.Error(err)
		}
		current, err := projectState.currentSnapshot(manifest.Task, manifest.PlanRevision)
		if err != nil || current.Ref != snapshot.Ref {
			t.Errorf("current snapshot reference = %v, %v", current.Ref, err)
		}
		return false
	}); err != nil {
		t.Fatal(err)
	}
}

func TestProfileRegistrySurvivesReopen(t *testing.T) {
	dir, store := newRecordStore(t)
	profile := testProfileApproval("project")
	approval := profile.Approval
	stored, err := store.RecordProfile(profile)
	if err != nil {
		t.Fatal(err)
	}
	profile.Scope.Languages[0] = "changed input"
	stored.DataPolicy.Destinations[0].WorkerIDs[0] = "changed result"
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent(approval.ProjectID, "event", []byte("event"), "owner"); err != nil {
		t.Fatal(err)
	}
	stored, err = store.LookupProfile(approval.ProjectID, profile.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Scope.Languages[0] != "Go" || stored.DataPolicy.Destinations[0].WorkerIDs[0] != "worker" ||
		stored.Approval.ApprovedAt.Location() != time.UTC {
		t.Fatalf("stored profile changed: %+v", stored)
	}
	if _, err := store.RecordProfile(testProfileApproval(approval.ProjectID)); err != nil {
		t.Fatalf("profile replay: %v", err)
	}
	if _, err := store.RecordProfile(profile); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("profile conflict: %v", err)
	}

	for _, test := range []struct {
		at   time.Time
		want error
	}{
		{approval.ApprovedAt.Add(-time.Nanosecond), profiles.ErrProfileNotYetValid},
		{approval.ApprovedAt, nil},
		{approval.ExpiresAt.Add(-time.Nanosecond), nil},
		{approval.ExpiresAt, profiles.ErrProfileExpired},
	} {
		if _, err := store.ActiveProfile(approval.ProjectID, profile.Ref, test.at); !errors.Is(err, test.want) {
			t.Fatalf("active at %v: got %v, want %v", test.at, err, test.want)
		}
	}
	assertProfileRevocation(t, dir, store, approval, profile.Ref)
}

func assertProfileRevocation(t *testing.T, dir string, store *Store, approval profiles.Approval, ref profiles.Ref) {
	t.Helper()
	revocation := profiles.Revocation{Ref: ref, At: approval.ApprovedAt.Add(time.Hour)}
	if err := store.RevokeProfile(approval.ProjectID, revocation); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeProfile(approval.ProjectID, revocation); err != nil {
		t.Fatalf("revocation replay: %v", err)
	}
	if err := store.RevokeProfile(approval.ProjectID, profiles.Revocation{Ref: ref, At: revocation.At.Add(time.Minute)}); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("revocation conflict: %v", err)
	}
	var before, at error
	if err := store.updateState(func(state *storeState) bool {
		project := state.Projects[approval.ProjectID]
		_, before = project.activeProfile(approval.ProjectID, ref, revocation.At.Add(-time.Nanosecond))
		_, at = project.activeProfile(approval.ProjectID, ref, revocation.At)
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if before != nil || !errors.Is(at, profiles.ErrProfileRevoked) {
		t.Fatalf("transactional revocation boundary: before %v, at %v", before, at)
	}
	if _, err := store.LookupProfile(approval.ProjectID, ref); err != nil {
		t.Fatalf("historical lookup: %v", err)
	}
}

func TestProfileRegistryUsesExactProjectAndRevision(t *testing.T) {
	_, store := newRecordStore(t)
	profile := testProfileApproval("project")
	other := testProfileApproval("other")
	if _, err := store.RecordEvent(other.Approval.ProjectID, "event", []byte("legacy"), "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordProfile(profile); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ActiveProfile(other.Approval.ProjectID, profile.Ref, profile.Approval.ApprovedAt); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("cross-project active lookup: %v", err)
	}
	if err := store.RevokeProfile(other.Approval.ProjectID, profiles.Revocation{Ref: profile.Ref, At: profile.Approval.ApprovedAt}); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("cross-project revocation: %v", err)
	}
	if _, err := store.RecordProfile(other); err != nil {
		t.Fatal(err)
	}
	if stored, err := store.LookupProfile(other.Approval.ProjectID, other.Ref); err != nil || stored.Approval.ProjectID != other.Approval.ProjectID {
		t.Fatalf("other project's own profile: %+v, %v", stored, err)
	}
	ref := profile.Ref
	ref.Revision++
	if _, err := store.LookupProfile(profile.Approval.ProjectID, ref); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("unregistered revision lookup: %v", err)
	}
	profile.Ref = ref
	if _, err := store.RecordProfile(profile); err != nil {
		t.Fatal(err)
	}
}

func TestProfileRegistryRejectsPersistedApprovalFromAnotherProject(t *testing.T) {
	dir, store := newRecordStore(t)
	profile := testProfileApproval("project")
	if _, err := store.RecordProfile(profile); err != nil {
		t.Fatal(err)
	}
	if err := store.disk.update(func(payload []byte) ([]byte, error) {
		state, err := decodeState(payload)
		if err != nil {
			return nil, err
		}
		state.Projects[profile.Approval.ProjectID].ProfileRegistry.Profiles[0].Approval.ProjectID = "other"
		return json.Marshal(state)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("open inconsistent approval: %v", err)
	}
}

func TestProfileRegistryRejectsUnusableApproval(t *testing.T) {
	_, store := newRecordStore(t)
	profile := testProfileApproval("project")
	profile.Ref.ID = strings.Repeat("a", maxLeaseIDBytes+1)
	if _, err := store.RecordProfile(profile); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("oversized profile reference: %v", err)
	}
	profile = testProfileApproval("project")
	profile.DataPolicy.Destinations[0].WorkerIDs[0] = "worker\xff"
	if _, err := store.RecordProfile(profile); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("lossy profile encoding: %v", err)
	}
}

func testProfileApproval(projectID contracts.ProjectID) profiles.Profile {
	at := time.Date(2026, 12, 8, 8, 0, 0, 0, time.FixedZone("test", 3600))
	artifact := contracts.ArtifactRef{Location: "test:acceptance", Digest: contracts.SHA256{1}, SizeBytes: 1}
	return profiles.Profile{
		Ref:     profiles.Ref{ID: "profile", Revision: 1},
		Scope:   profiles.Scope{Class: "code", MaxImpact: "low", Difficulty: "simple", Languages: []string{"Go"}},
		Variant: profiles.Variant{Model: "model", Revision: "r1", Quantization: "test", Tokenizer: "tokenizer", Template: "template", Runtime: "runtime", Configuration: "configuration"},
		Limits:  profiles.Limits{MaxContextTokens: 4096, MaxOutputTokens: 512},
		DataPolicy: contracts.DataPolicy{Destinations: []contracts.InferenceDestination{
			{ServiceID: "service", WorkerIDs: []string{"worker"}},
		}},
		Evidence: profiles.Evidence{Artifacts: []contracts.ArtifactRef{artifact}, At: at, N: 2, K: 2},
		Approval: profiles.Approval{ProjectID: projectID, Policy: artifact, ApprovedBy: "owner", ApprovedAt: at, ExpiresAt: at.Add(24 * time.Hour)},
	}
}
