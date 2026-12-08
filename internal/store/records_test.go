//go:build darwin || linux

package store

import (
	"crypto/sha256"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

func TestEventReplayAndConflictSurviveReopen(t *testing.T) {
	dir, store := newRecordStore(t)
	input := []byte("batch contents")
	first, err := store.RecordEvent("project", "event", input, "submitter")
	if err != nil || first != (EventRecord{ProjectID: "project", EventID: "event", Digest: sha256.Sum256(input)}) {
		t.Fatalf("register event = (%+v, %v)", first, err)
	}
	if _, err := store.RecordRevision(testManifest(1), "submitter"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent("other", "event", []byte("other project"), "submitter"); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := store.RecordEvent("project", "event", input, "retry"); err != nil || replay != first {
		t.Fatalf("replay event = (%+v, %v), want original batch", replay, err)
	}
	conflicting := []byte("different batch")
	if result, err := store.RecordEvent("project", "event", conflicting, "release reviewer"); !errors.Is(err, ErrIdentityConflict) || result != (EventRecord{}) {
		t.Fatalf("conflicting event = (%+v, %v)", result, err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := store.RecordEvent("project", "event", input, "retry"); err != nil || replay != first {
		t.Fatalf("replay after conflict = (%+v, %v), want original batch", replay, err)
	}
	history, err := store.History("project")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 || history[0].Cause != EventRecorded || history[1].Cause != RevisionRecorded {
		t.Fatalf("unexpected event history: %+v", history)
	}
	conflict := history[2]
	if conflict.At.IsZero() || conflict.At.Location() != time.UTC || conflict.Actor != "release reviewer" ||
		conflict.Cause != EventConflict || conflict.ProjectID != "project" || conflict.EventID != "event" ||
		conflict.Digest != sha256.Sum256(conflicting) {
		t.Fatalf("unexpected conflict entry: %+v", conflict)
	}
}

func TestRevisionCopiesManifestAndAdvancesCurrentAtomically(t *testing.T) {
	dir, store := newRecordStore(t)
	manifest := testManifest(1)
	if _, err := store.RecordRevision(manifest, "submitter"); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("revision before event = %v", err)
	}
	if _, err := store.RecordEvent("project", "event", []byte("batch"), "submitter"); err != nil {
		t.Fatal(err)
	}

	first, err := store.RecordRevision(manifest, "submitter")
	if err != nil || first.State != contracts.Received {
		t.Fatalf("record first revision = (%+v, %v)", first, err)
	}
	manifest.Context.Inputs[0].Location = "changed by caller"
	first.Manifest.Context.Inputs[0].Location = "changed in result"
	current, err := store.CurrentRevision("project", "task")
	if err != nil || !reflect.DeepEqual(current.Manifest, testManifest(1)) {
		t.Fatalf("read first revision = (%+v, %v)", current, err)
	}
	current.Manifest.Context.Inputs[0].Location = "changed in read"

	newer := testManifest(3)
	if _, err := store.RecordRevision(newer, "planner"); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, err := store.RecordRevision(testManifest(1), "retry")
	if err != nil || old.State != contracts.Obsolete || !reflect.DeepEqual(old.Manifest, testManifest(1)) || old.Digest != first.Digest {
		t.Fatalf("replay superseded revision = (%+v, %v)", old, err)
	}
	if _, err := store.RecordRevision(testManifest(2), "planner"); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("insert older unknown revision = %v", err)
	}
	conflicting := testManifest(3)
	conflicting.PlanRevision++
	if _, err := store.RecordRevision(conflicting, "reviewer"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("conflicting revision = %v", err)
	}
	current, err = store.CurrentRevision("project", "task")
	if err != nil || !reflect.DeepEqual(current.Manifest, newer) || current.State != contracts.Received {
		t.Fatalf("current revision after conflict = (%+v, %v)", current, err)
	}

	history, err := store.History("project")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 5 || history[2].Cause != RevisionObsoleted || history[2].Revision != 1 ||
		history[3].Cause != RevisionRecorded || history[3].Revision != 3 ||
		history[4].Cause != RevisionConflict || history[4].Actor != "reviewer" || history[4].Revision != 3 {
		t.Fatalf("unexpected revision history: %+v", history)
	}
	if history[2].At != history[3].At || history[2].Actor != "planner" || history[3].Actor != "planner" {
		t.Fatalf("replacement history does not share transaction context: %+v", history[2:4])
	}
}

func TestRecordsValidateIdentityAndActor(t *testing.T) {
	_, store := newRecordStore(t)
	for _, invalid := range []contracts.TaskManifest{
		{},
		{SchemaVersion: 2, EventID: "event", PlanRevision: 1, Task: testManifest(1).Task},
		{SchemaVersion: 1, EventID: "event", PlanRevision: 0, Task: testManifest(1).Task},
		{SchemaVersion: 1, EventID: "event", PlanRevision: 1, Task: testManifest(0).Task},
	} {
		if _, err := store.RecordRevision(invalid, "planner"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid manifest = %v", err)
		}
	}
	if _, err := store.RecordRevision(testManifest(1), ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing revision actor = %v", err)
	}
	if _, err := store.RecordEvent("project", "event", nil, "submitter"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing event bytes = %v", err)
	}
	if _, err := store.RecordEvent("project", "event", []byte("batch"), "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing event actor = %v", err)
	}
	if _, err := store.RecordEvent("project ", "event", []byte("batch"), "submitter"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("project ID with surrounding space = %v", err)
	}
	invalidTask := testManifest(1)
	invalidTask.Task.TaskID = " task"
	if _, err := store.RecordRevision(invalidTask, "planner"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("task ID with surrounding space = %v", err)
	}
	if _, err := store.CurrentRevision("project", "task"); !errors.Is(err, ErrRevisionNotFound) {
		t.Fatalf("unknown revision = %v", err)
	}
	history, err := store.History("project")
	if err != nil || len(history) != 0 {
		t.Fatalf("history after invalid inputs = (%+v, %v)", history, err)
	}
}

func TestStoreContentionAndInvalidRecordsFailClosed(t *testing.T) {
	dir, store := newRecordStore(t)
	err := store.disk.withLock(false, func(*os.File) error {
		if record, err := store.RecordEvent("project", "event", []byte("batch"), "submitter"); !errors.Is(err, ErrBusy) || record != (EventRecord{}) {
			t.Errorf("contended event = (%+v, %v)", record, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	history, err := store.History("project")
	if err != nil || len(history) != 0 {
		t.Fatalf("history after contention = (%+v, %v)", history, err)
	}
	for _, invalid := range []string{
		`{"version":2,"projects":{}}`,
		`{"version":1,"projects":{}} {"extra":true}`,
		`{"version":1,"projects":{"project":null}}`,
	} {
		if err := store.disk.update(func([]byte) ([]byte, error) { return []byte(invalid), nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir); !errors.Is(err, ErrInvalidState) {
			t.Fatalf("open invalid record payload = %v", err)
		}
		if _, err := store.RecordEvent("project", "event", []byte("batch"), "submitter"); !errors.Is(err, ErrInvalidState) {
			t.Fatalf("update invalid record payload = %v", err)
		}
		assertState(t, store.disk, invalid)
	}
}

func newRecordStore(t *testing.T) (string, *Store) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := Initialize(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, store
}

func testManifest(revision contracts.Revision) contracts.TaskManifest {
	return contracts.TaskManifest{
		SchemaVersion: contracts.ManifestVersion,
		EventID:       "event",
		PlanRevision:  1,
		Task:          contracts.TaskRevision{ProjectID: "project", TaskID: "task", Revision: revision},
		Context:       contracts.TaskContext{Inputs: []contracts.ArtifactRef{{Location: "fixed input"}}},
	}
}
