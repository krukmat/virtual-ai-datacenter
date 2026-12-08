//go:build darwin || linux

package store

import (
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
)

func TestSnapshotPinsAcceptedDependenciesAndDeduplicatesBytes(t *testing.T) {
	dir, store, parent, prepared := readyLeaseStore(t, nil)
	contract := snapshotArtifact("contract", "versioned interface")
	output := snapshotArtifact("output", "accepted data")
	duplicate := snapshotArtifact("input", "accepted data")
	consumer := snapshotManifest(parent, "consumer", 1, contract.Ref)
	consumer.Context.Inputs = []contracts.ArtifactRef{duplicate.Ref}
	if _, err := store.RecordRevision(consumer, "planner"); err != nil {
		t.Fatal(err)
	}
	messages := []horde.Message{{Role: "user", Content: "context <exact>\n"}}
	inputs := []SnapshotArtifact{duplicate}
	if _, err := store.PinSnapshot(consumer.Task, 1, messages, inputs); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("unaccepted dependency: %v", err)
	}

	lease := reserveTestLease(t, store, parent, prepared, "accept-parent")
	receipt, ok := prepared.Metadata().RequestReference("0dd00000-0000-0000-0000-000000000022")
	if !ok {
		t.Fatal("invalid fixture receipt")
	}
	if _, err := store.BindReceipt(lease.Identity, receipt, "scheduler"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CloseLease(lease.Identity, LeaseCompleted, "scheduler"); err != nil {
		t.Fatal(err)
	}
	acceptSnapshotOutput(t, store, parent.Task, contract, output)

	if _, err := store.PinSnapshot(consumer.Task, 2, messages, inputs); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("wrong plan: %v", err)
	}
	wrongDigest := snapshotManifest(parent, "wrong-digest", 1, contract.Ref)
	wrongDigest.Context.Inputs = nil
	digest := output.Ref.Digest
	digest[0] ^= 0xff
	wrongDigest.Dependencies[0].ExpectedDigest = &digest
	if _, err := store.RecordRevision(wrongDigest, "planner"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PinSnapshot(wrongDigest.Task, 1, messages, nil); !errors.Is(err, ErrDependencyUnavailable) {
		t.Fatalf("wrong dependency digest: %v", err)
	}
	if _, err := store.PinSnapshot(consumer.Task, 1, messages, []SnapshotArtifact{{Ref: duplicate.Ref, Bytes: []byte("other data")}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("wrong input bytes: %v", err)
	}
	first, err := store.PinSnapshot(consumer.Task, 1, messages, inputs)
	if err != nil || len(first.Dependencies) != 1 || first.Dependencies[0].Artifact != output.Ref {
		t.Fatalf("pin snapshot: %+v, %v", first, err)
	}
	messages[0].Content = "mutable caller input"
	inputs[0].Bytes[0] = '!'
	store = reopenLeaseStore(t, dir)
	state, err := store.readState()
	if err != nil {
		t.Fatal(err)
	}
	project := state.Projects[consumer.Task.ProjectID]
	stored, err := project.currentSnapshot(consumer.Task, 1)
	if err != nil || !reflect.DeepEqual(stored, first) || len(project.Snapshots.Blobs) != 3 {
		t.Fatalf("reopen snapshot: %+v, %v, %d blobs", stored, err, len(project.Snapshots.Blobs))
	}
	if _, err := store.PinSnapshot(consumer.Task, 1, messages, []SnapshotArtifact{snapshotArtifact("input", "accepted data")}); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("different rendered messages: %v", err)
	}
	if replay, err := store.PinSnapshot(consumer.Task, 1, stored.Messages, []SnapshotArtifact{snapshotArtifact("input", "accepted data")}); err != nil || replay.Ref != first.Ref {
		t.Fatalf("snapshot replay: %+v, %v", replay, err)
	}

	replacement := parent
	replacement.Task.Revision++
	if _, err := store.RecordRevision(replacement, "planner"); err != nil {
		t.Fatal(err)
	}
	store = reopenLeaseStore(t, dir)
	state, err = store.readState()
	if err != nil {
		t.Fatal(err)
	}
	project = state.Projects[parent.Task.ProjectID]
	if _, err := project.currentSnapshot(consumer.Task, 1); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("snapshot after invalidation: %v", err)
	}
	if historical, ok := project.snapshotRecord(consumer.Task); !ok || historical.reference() != first.Ref {
		t.Fatal("historical snapshot lost after invalidation")
	}
}

func TestSnapshotInvalidationRetiresTransitiveLeaseWithinPlan(t *testing.T) {
	dir, store, leaf, prepared := readyLeaseStore(t, func(manifest *contracts.TaskManifest) {
		manifest.Task.TaskID = "leaf"
		manifest.Dependencies = []contracts.Dependency{{Task: contracts.TaskRevision{ProjectID: "project", TaskID: "middle", Revision: 1}}}
	})
	root := testManifest(1)
	root.Task.TaskID = "root"
	middle := snapshotManifest(root, "middle", 1, contracts.ArtifactRef{})
	otherPlan := snapshotManifest(root, "other-plan", 2, contracts.ArtifactRef{})
	malformed := snapshotManifest(root, "malformed", 1, contracts.ArtifactRef{})
	malformed.Dependencies[0].Task = malformed.Task // Recorded before snapshot validation.
	for _, manifest := range []contracts.TaskManifest{root, middle, otherPlan, malformed} {
		if _, err := store.RecordRevision(manifest, "planner"); err != nil {
			t.Fatal(err)
		}
	}
	lease := reserveTestLease(t, store, leaf, prepared, "old-leaf-lease")
	newRoot := root
	newRoot.Task.Revision++
	newRoot.PlanRevision++
	if _, err := store.RecordRevision(newRoot, "planner"); err != nil {
		t.Fatal(err)
	}
	store = reopenLeaseStore(t, dir)
	for task, state := range map[contracts.TaskID]contracts.RevisionState{
		"middle": contracts.Obsolete, "leaf": contracts.Obsolete, "root": contracts.Received,
		"other-plan": contracts.Received, "malformed": contracts.Received,
	} {
		record, err := store.CurrentRevision("project", task)
		if err != nil || record.State != state {
			t.Fatalf("current %s: %s, %v; want %s", task, record.State, err, state)
		}
	}
	if _, err := store.CheckLease(lease.Identity); !errors.Is(err, ErrLeaseInactive) {
		t.Fatalf("lease after ancestor replacement: %v", err)
	}
	if retired, err := store.LookupLease(leaf.Task, lease.Identity.AttemptID); err != nil || retired.EndedBy != RevisionObsoleted {
		t.Fatalf("retired lease = %+v, %v", retired, err)
	}
	middle.Task.Revision++
	if _, err := store.RecordRevision(middle, "planner"); err != nil {
		t.Fatalf("replace invalidated current revision: %v", err)
	}
}

func snapshotArtifact(location, content string) SnapshotArtifact {
	data := []byte(content)
	return SnapshotArtifact{Ref: contracts.ArtifactRef{Location: location, Digest: sha256.Sum256(data), SizeBytes: uint64(len(data))}, Bytes: data}
}

func snapshotManifest(parent contracts.TaskManifest, taskID contracts.TaskID, plan contracts.Revision, contract contracts.ArtifactRef) contracts.TaskManifest {
	manifest := testManifest(1)
	manifest.Task.TaskID = taskID
	manifest.PlanRevision = plan
	manifest.Dependencies = []contracts.Dependency{{Task: parent.Task, Output: "patch", Contract: contract}}
	return manifest
}

func acceptSnapshotOutput(t *testing.T, store *Store, revision contracts.TaskRevision, contract, output SnapshotArtifact) {
	t.Helper()
	var outcome error
	if err := store.updateState(func(state *storeState) bool {
		project, task := state.findTask(revision)
		record := task.Revisions[revision.Revision]
		record.State = contracts.Accepted
		task.Revisions[revision.Revision] = record
		outcome = project.recordAcceptedOutput(revision, "patch", contract, output)
		return outcome == nil
	}); err != nil || outcome != nil {
		t.Fatalf("record fixture accepted output: %v, %v", err, outcome)
	}
}
