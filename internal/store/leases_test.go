//go:build darwin || linux

package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

const (
	testOperation  = "0dd00000-0000-0000-0000-000000000001"
	otherOperation = "0dd00000-0000-0000-0000-000000000002"
	testNative     = "0dd00000-0000-0000-0000-000000000003"
	otherNative    = "0dd00000-0000-0000-0000-000000000004"
)

var leaseStart = time.Date(2030, 3, 10, 9, 0, 0, 1, time.UTC)

func TestLeaseReopenAndReceiptConflict(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, nil)
	worker := prepared.Metadata().WorkerIDs[0]
	copy := prepared.Metadata()
	copy.WorkerIDs[0] = "changed"
	if prepared.Metadata().WorkerIDs[0] != worker {
		t.Fatal("metadata shares the prepared allowlist")
	}

	lease := reserveTestLease(t, store, manifest, prepared, "attempt")
	if lease.Identity.Generation != 1 || lease.Body != prepared.Body() ||
		lease.Request.BodySHA256 != sha256.Sum256([]byte(prepared.Body())) ||
		lease.Request.Destination.Account != "test-account" || lease.Profile != (profiles.Ref{ID: "test-profile", Revision: 7}) {
		t.Fatal("reservation did not fix the prepared identity")
	}
	store = reopenLeaseStore(t, dir)
	obtained, err := store.CheckLease(lease.Identity)
	if err != nil || !reflect.DeepEqual(obtained, lease) {
		t.Fatalf("reservation changed on reopen: %v", err)
	}
	obtained.Request.WorkerIDs[0] = "changed"

	ref, _ := lease.Request.RequestReference(testNative)
	for field, incompatible := range map[string]horde.RequestRef{
		"account": {Destination: horde.Destination{Instance: ref.Destination.Instance, Account: "other"}, BodySHA256: ref.BodySHA256, OperationKey: ref.OperationKey, RequestID: ref.RequestID},
		"digest":  {Destination: ref.Destination, OperationKey: ref.OperationKey, RequestID: ref.RequestID},
		"key":     {Destination: ref.Destination, BodySHA256: ref.BodySHA256, OperationKey: otherOperation, RequestID: ref.RequestID},
	} {
		if _, err := store.BindReceipt(lease.Identity, incompatible, "binder"); !errors.Is(err, ErrIdentityConflict) {
			t.Fatalf("bind incompatible %s: %v", field, err)
		}
	}
	lease, err = store.BindReceipt(lease.Identity, ref, "binder")
	if err != nil || lease.Receipt == nil || *lease.Receipt != ref || lease.Request.WorkerIDs[0] != worker {
		t.Fatalf("bind receipt: %v", err)
	}

	store = reopenLeaseStore(t, dir)
	replay, err := store.BindReceipt(lease.Identity, ref, "binder")
	if err != nil || !reflect.DeepEqual(lease, replay) {
		t.Fatalf("receipt replay differs: %v", err)
	}
	other := ref
	other.RequestID = otherNative
	if _, err := store.BindReceipt(lease.Identity, other, "binder"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("bind conflicting UUID: %v", err)
	}
	obtained, err = reopenLeaseStore(t, dir).LookupLease(manifest.Task, "attempt")
	if err != nil || !reflect.DeepEqual(obtained, lease) {
		t.Fatalf("conflict overwrote original: %v", err)
	}
	assertLeaseHistory(t, store, LeaseReserved, LeaseReceiptConflict, LeaseReceiptConflict, LeaseReceiptConflict, LeaseReceiptBound, LeaseReceiptConflict)
}

func TestLeaseInvalidation(t *testing.T) {
	for _, cause := range []HistoryCause{LeaseExpired, LeaseCanceled, LeaseCompleted, RevisionObsoleted} {
		t.Run(string(cause), func(t *testing.T) {
			dir, store, manifest, prepared := readyLeaseStore(t, nil)
			lease := reserveTestLease(t, store, manifest, prepared, "attempt")
			ref, _ := lease.Request.RequestReference(testNative)
			stale := lease.Identity
			stale.Generation++
			if _, err := store.CloseLease(stale, LeaseCanceled, "scheduler"); !errors.Is(err, ErrLeaseInactive) {
				t.Fatalf("wrong generation could cancel: %v", err)
			}
			if _, err := store.CloseLease(lease.Identity, LeaseExpired, "scheduler"); !errors.Is(err, ErrLeaseNotExpired) {
				t.Fatalf("premature expiry: %v", err)
			}
			if _, err := store.CloseLease(lease.Identity, LeaseCompleted, "scheduler"); !errors.Is(err, ErrLeaseIneligible) {
				t.Fatalf("completion with missing receipt: %v", err)
			}
			if _, err := store.BindReceipt(lease.Identity, ref, "binder"); err != nil {
				t.Fatal(err)
			}
			now := leaseStart
			want := closedRevisionState(cause, manifest.Budget.Deadline, now)
			if cause == LeaseExpired {
				now = lease.ExpiresAt
				store.clock = func() time.Time { return now }
				if _, err := store.CheckLease(lease.Identity); !errors.Is(err, ErrLeaseExpired) {
					t.Fatalf("usable at exact expiry: %v", err)
				}
				if _, err := store.BindReceipt(lease.Identity, ref, "binder"); !errors.Is(err, ErrLeaseExpired) {
					t.Fatalf("receipt at exact expiry: %v", err)
				}
				if _, err := store.CloseLease(lease.Identity, LeaseCompleted, "scheduler"); !errors.Is(err, ErrLeaseExpired) {
					t.Fatalf("completion at exact expiry: %v", err)
				}
			}
			if cause == RevisionObsoleted {
				if _, err := store.RecordRevision(testManifest(2), "scheduler"); err != nil {
					t.Fatal(err)
				}
				want = contracts.Received
			} else {
				if _, err := store.CloseLease(lease.Identity, cause, "scheduler"); err != nil {
					t.Fatal(err)
				}
			}
			store = reopenLeaseStore(t, dir)
			if _, err := store.CheckLease(lease.Identity); !errors.Is(err, ErrLeaseInactive) {
				t.Fatalf("closed attempt usable: %v", err)
			}
			if _, err := store.BindReceipt(lease.Identity, ref, "binder"); !errors.Is(err, ErrLeaseInactive) {
				t.Fatalf("closed attempt accepted late receipt: %v", err)
			}
			if cause != RevisionObsoleted {
				if _, err := store.CloseLease(lease.Identity, cause, "scheduler"); err != nil {
					t.Fatalf("close replay: %v", err)
				}
			}
			closed, err := store.LookupLease(manifest.Task, "attempt")
			if err != nil || closed.EndedBy != cause || closed.Identity != lease.Identity || closed.Receipt == nil || *closed.Receipt != ref {
				t.Fatalf("closed identity or correlation lost: %v", err)
			}
			current, err := store.CurrentRevision(manifest.Task.ProjectID, manifest.Task.TaskID)
			if err != nil || current.State != want {
				t.Fatalf("current state = %s (%v), want %s", current.State, err, want)
			}
			assertLeaseHistory(t, store, LeaseReserved, LeaseReceiptBound, cause)
		})
	}
}

func TestLeaseRequiresAdmissionAndProfile(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, nil)
	task := manifest.Task
	mutation := func(record *RevisionRecord) {
		record.State = contracts.Received
		record.Admission = nil
	}
	admission := testLeaseAdmission(prepared)
	mutateLeaseRevision(t, store, task, mutation)
	expiry := leaseStart.Add(time.Minute)
	if _, err := store.reserveFixtureLease(task, "attempt", expiry, prepared, "scheduler"); !errors.Is(err, ErrLeaseIneligible) {
		t.Fatalf("received revision won a lease: %v", err)
	}
	mutateLeaseRevision(t, store, task, func(r *RevisionRecord) {
		r.State, r.Admission = contracts.Ready, admission
		r.Admission.Profile = profiles.Ref{}
	})
	if _, err := Open(dir); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("ready revision without a profile reopened: %v", err)
	}
}

func TestLeaseBudgetDeadlineAndGeneration(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, func(m *contracts.TaskManifest) {
		m.Budget.MaxCredit.Amount = 5
		m.Budget.MaxInferenceTokens = 16
	})
	task := manifest.Task
	for _, expiry := range []time.Time{leaseStart, manifest.Budget.Deadline.Add(time.Nanosecond)} {
		if _, err := store.reserveFixtureLease(task, "attempt", expiry, prepared, "scheduler"); !errors.Is(err, ErrLeaseExpired) {
			t.Fatalf("invalid expiry %s: %v", expiry, err)
		}
	}
	otherAccount := testPrepared(t, testOperation, "other-account", "https://horde.example")
	if _, err := store.reserveFixtureLease(task, "attempt", manifest.Budget.Deadline, otherAccount, "scheduler"); !errors.Is(err, ErrLeaseIneligible) {
		t.Fatalf("unauthorized account used: %v", err)
	}
	first, err := store.reserveFixtureLease(task, "attempt", manifest.Budget.Deadline, prepared, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CloseLease(first.Identity, LeaseCanceled, "scheduler"); err != nil {
		t.Fatal(err)
	}
	mutateLeaseRevision(t, store, task, func(r *RevisionRecord) { r.State = contracts.Ready })
	store = reopenLeaseStore(t, dir)
	other := testPrepared(t, otherOperation, "test-account", "https://horde.example")
	if _, err := store.reserveFixtureLease(task, "new-attempt", manifest.Budget.Deadline, other, "scheduler"); !errors.Is(err, ErrLeaseBudget) {
		t.Fatalf("uncertain compute refunded: %v", err)
	}
	if generation, err := nextLeaseGeneration(&Lease{Identity: LeaseIdentity{Generation: math.MaxUint64}}); !errors.Is(err, ErrGenerationExhausted) || generation != 0 {
		t.Fatalf("overflow = %d, %v", generation, err)
	}
	assertLeaseHistory(t, store, LeaseReserved, LeaseCanceled)
}

func TestLeaseKeysAndReceiptsStayUniqueAcrossAttempts(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, nil)
	first := reserveTestLease(t, store, manifest, prepared, "attempt")
	ref, _ := first.Request.RequestReference(testNative)
	if _, err := store.BindReceipt(first.Identity, ref, "binder"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CloseLease(first.Identity, LeaseFailed, "scheduler"); err != nil {
		t.Fatal(err)
	}
	mutateLeaseRevision(t, store, manifest.Task, func(r *RevisionRecord) { r.State = contracts.Ready })
	store = reopenLeaseStore(t, dir)
	expiry := leaseStart.Add(time.Minute)
	if _, err := store.reserveFixtureLease(manifest.Task, "second", expiry, prepared, "scheduler"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("closed operation key reused: %v", err)
	}
	other := testPrepared(t, otherOperation, "test-account", "https://horde.example")
	if _, err := store.reserveFixtureLease(manifest.Task, "attempt", expiry, other, "scheduler"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("closed attempt identity reused: %v", err)
	}
	second := reserveTestLease(t, store, manifest, other, "second")
	if second.Identity.Generation != first.Identity.Generation+1 {
		t.Fatal("generation did not increase")
	}
	duplicate, _ := second.Request.RequestReference(testNative)
	if _, err := store.BindReceipt(second.Identity, duplicate, "binder"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("UUID reused within the instance: %v", err)
	}
	fresh, _ := second.Request.RequestReference(otherNative)
	if _, err := store.BindReceipt(second.Identity, fresh, "binder"); err != nil {
		t.Fatal(err)
	}
	assertLeaseHistory(t, reopenLeaseStore(t, dir), LeaseReserved, LeaseReceiptBound, LeaseFailed, LeaseReserved, LeaseReceiptConflict, LeaseReceiptBound)
}

func TestLeaseCapacityProtectsBindingAndClosure(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, nil)
	lease := reserveTestLease(t, store, manifest, prepared, "attempt")
	second := manifest
	second.Task.TaskID = "second"
	if _, err := store.RecordRevision(second, "tester"); err != nil {
		t.Fatal(err)
	}
	other := testPrepared(t, otherOperation, "test-account", "https://horde.example")
	mutateLeaseRevision(t, store, second.Task, func(r *RevisionRecord) {
		r.State, r.Admission = contracts.Ready, testLeaseAdmission(other)
	})
	padLeaseStore(t, store, manifest.Task, 2048)

	if _, err := store.reserveFixtureLease(second.Task, "second-attempt", lease.ExpiresAt, other, "scheduler"); !errors.Is(err, ErrStateTooLarge) {
		t.Fatalf("new reservation invaded reserved margin: %v", err)
	}
	if _, err := store.RecordEvent(manifest.Task.ProjectID, contracts.EventID(strings.Repeat("<", 256)), []byte("more"), "tester"); !errors.Is(err, ErrStateTooLarge) {
		t.Fatalf("ordinary mutation invaded reserved margin: %v", err)
	}
	ref, _ := lease.Request.RequestReference(testNative)
	maxActor := strings.Repeat("\x00", maxLeaseActorBytes)
	if _, err := store.BindReceipt(lease.Identity, ref, maxActor); err != nil {
		t.Fatalf("reserved binding did not fit: %v", err)
	}
	oversized := testManifest(2)
	oversized.Context.Objective = strings.Repeat("<", 2048)
	if _, err := store.RecordRevision(oversized, maxActor); !errors.Is(err, ErrStateTooLarge) {
		t.Fatalf("oversized successor should roll back: %v", err)
	}
	if _, err := store.RecordRevision(testManifest(2), "scheduler"); err != nil {
		t.Fatalf("successor and reserved invalidation did not fit: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > maxStateSize {
		t.Fatalf("physical file size = %d, limit %d", info.Size(), maxStateSize)
	}
	store = reopenLeaseStore(t, dir)
	history, err := store.History(manifest.Task.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	before, after := history[len(history)-2], history[len(history)-1]
	if before.Cause != RevisionObsoleted || before.AttemptID != "attempt" || after.Cause != RevisionRecorded || after.Revision != 2 {
		t.Fatal("invalidation and successor were not recorded together")
	}
}

func padLeaseStore(t *testing.T, store *Store, task contracts.TaskRevision, spare int) {
	t.Helper()
	err := store.disk.update(func(payload []byte) ([]byte, error) {
		state, err := decodeState(payload)
		if err != nil {
			return nil, err
		}
		_, entry := state.findTask(task)
		record := entry.Revisions[task.Revision]
		margin, err := remainingLeaseMargin(record, record.latestLease())
		if err != nil {
			return nil, err
		}
		record.Manifest.Context.Objective = strings.Repeat("x", maxStateSize-headerSize-len(payload)-margin-spare)
		entry.Revisions[task.Revision] = record
		return json.Marshal(state)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLeaseCommitFailureAndReconciliation(t *testing.T) {
	dir, store, manifest, prepared := readyLeaseStore(t, nil)
	expiry := leaseStart.Add(time.Minute)
	reserve := func() (Lease, error) {
		return store.reserveFixtureLease(manifest.Task, "attempt", expiry, prepared, "scheduler")
	}
	t.Run("before rename", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("permission probe requires a non-root identity")
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)
		if lease, err := reserve(); !errors.Is(err, os.ErrPermission) || lease.Identity != (LeaseIdentity{}) {
			t.Fatalf("failed write exposed a lease: %v", err)
		}
		other := reopenLeaseStore(t, dir)
		if _, err := other.LookupLease(manifest.Task, "attempt"); !errors.Is(err, ErrLeaseNotFound) {
			t.Fatalf("lease visible after rejected write: %v", err)
		}
	})
	store.disk.syncDirectory = func(*os.File) error { return io.ErrClosedPipe }
	if lease, err := reserve(); !errors.Is(err, ErrCommitUncertain) || lease.Identity != (LeaseIdentity{}) {
		t.Fatalf("uncertain replacement exposed a lease: %v", err)
	}
	if lease, err := store.LookupLease(manifest.Task, "attempt"); !errors.Is(err, ErrCommitUncertain) || lease.Identity != (LeaseIdentity{}) {
		t.Fatalf("unconfirmed replay exposed a lease: %v", err)
	}
	store = reopenLeaseStore(t, dir)
	lease, err := store.LookupLease(manifest.Task, "attempt")
	if err != nil || lease.Identity.Generation != 1 || !lease.Request.MatchesBody(prepared.Body()) {
		t.Fatalf("could not reconcile original generation: %v", err)
	}
	if _, err := store.CheckLease(lease.Identity); err != nil {
		t.Fatal(err)
	}
	assertLeaseHistory(t, store, LeaseReserved)
}

func TestLeaseReservationCompetesAcrossProcesses(t *testing.T) {
	dir, store, manifest, _ := readyLeaseStore(t, nil)
	var children []*exec.Cmd
	var starts []io.WriteCloser
	var results [2]bytes.Buffer
	for n := range results {
		child := exec.Command(os.Args[0], "-test.run=^TestLeaseReservationProcess$")
		child.Env = append(os.Environ(), "VDC_LEASE_TEST_DIR="+dir, fmt.Sprintf("VDC_LEASE_TEST_ATTEMPT=attempt-%d", n))
		child.Stdout, child.Stderr = &results[n], &results[n]
		start, err := child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
		children, starts = append(children, child), append(starts, start)
	}
	for _, start := range starts {
		if _, err := start.Write([]byte{1}); err != nil {
			t.Fatal(err)
		}
		if err := start.Close(); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for n, child := range children {
		if err := child.Wait(); err != nil {
			t.Fatalf("child %d: %s (%v)", n, results[n].String(), err)
		}
		if strings.Contains(results[n].String(), "reserved lease") {
			count++
		} else if !strings.Contains(results[n].String(), "rejected lease") {
			t.Fatalf("unrecognized child %d outcome: %s", n, results[n].String())
		}
	}
	current, err := store.CurrentRevision(manifest.Task.ProjectID, manifest.Task.TaskID)
	if err != nil || count != 1 || len(current.Attempts) != 1 || current.Attempts[0].Identity.Generation != 1 {
		t.Fatalf("winners = %d, persisted attempts = %d: %v", count, len(current.Attempts), err)
	}
	assertLeaseHistory(t, store, LeaseReserved)
}

func TestLeaseReservationProcess(t *testing.T) {
	dir := os.Getenv("VDC_LEASE_TEST_DIR")
	if dir == "" {
		return
	}
	if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir)
	if err == nil {
		store.clock = func() time.Time { return leaseStart }
		prepared := testPrepared(t, testOperation, "test-account", "https://horde.example")
		_, err = store.reserveFixtureLease(testManifest(1).Task, os.Getenv("VDC_LEASE_TEST_ATTEMPT"), leaseStart.Add(time.Minute), prepared, "scheduler")
	}
	switch {
	case err == nil:
		fmt.Println("reserved lease")
	case errors.Is(err, ErrBusy), errors.Is(err, ErrLeaseIneligible):
		fmt.Println("rejected lease")
	default:
		t.Fatal(err)
	}
}

func readyLeaseStore(t *testing.T, configure func(*contracts.TaskManifest)) (string, *Store, contracts.TaskManifest, horde.PreparedRequest) {
	t.Helper()
	dir, store := newRecordStore(t)
	store.clock = func() time.Time { return leaseStart }
	manifest := testManifest(1)
	manifest.Budget = contracts.TaskBudget{
		Deadline: leaseStart.Add(time.Hour), GenerationWindow: time.Hour,
		MaxAttempts: 3, MaxInferenceTokens: 48, MaxCredit: contracts.CreditLimit{Amount: 15, Unit: "kudos"},
	}
	if configure != nil {
		configure(&manifest)
	}
	if _, err := store.RecordEvent(manifest.Task.ProjectID, manifest.EventID, []byte("fixture event"), "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRevision(manifest, "tester"); err != nil {
		t.Fatal(err)
	}
	prepared := testPrepared(t, testOperation, "test-account", "https://horde.example")
	mutateLeaseRevision(t, store, manifest.Task, func(r *RevisionRecord) {
		r.State, r.Admission = contracts.Ready, testLeaseAdmission(prepared)
	})
	return dir, store, manifest, prepared
}

func mutateLeaseRevision(t *testing.T, store *Store, identity contracts.TaskRevision, change func(*RevisionRecord)) {
	t.Helper()
	if err := store.updateState(func(state *storeState) bool {
		_, task := state.findTask(identity)
		record := task.Revisions[identity.Revision]
		change(&record)
		task.Revisions[identity.Revision] = record
		return true
	}); err != nil {
		t.Fatal(err)
	}
}

func testLeaseAdmission(prepared horde.PreparedRequest) *leaseAdmission {
	metadata := prepared.Metadata()
	return &leaseAdmission{
		Snapshot: contracts.ArtifactRef{Location: "snapshot", Digest: sha256.Sum256([]byte("fixture snapshot")), SizeBytes: 16},
		Profile:  profiles.Ref{ID: "test-profile", Revision: 7}, Destination: metadata.Destination, WorkerIDs: metadata.WorkerIDs,
	}
}

func testPrepared(t *testing.T, operation, account, instance string) horde.PreparedRequest {
	t.Helper()
	client, err := horde.NewClient(instance, account, "fixture-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	request, err := client.Prepare(horde.Request{
		OperationKey: operation, Model: "fixture-model",
		Messages:            []horde.Message{{Role: "user", Content: "fixture <snapshot>"}},
		WorkerIDs:           []string{"0dd00000-0000-0000-0000-000000000006"},
		MaxCompletionTokens: 16, MaxContextLength: 64, MaxKudos: 5, MaxPatchBytes: 256,
	})
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func reserveTestLease(t *testing.T, store *Store, manifest contracts.TaskManifest, prepared horde.PreparedRequest, attempt string) Lease {
	t.Helper()
	lease, err := store.reserveFixtureLease(manifest.Task, attempt, leaseStart.Add(time.Minute), prepared, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	return lease
}

func reopenLeaseStore(t *testing.T, dir string) *Store {
	t.Helper()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.clock = func() time.Time { return leaseStart }
	return store
}

func assertLeaseHistory(t *testing.T, store *Store, want ...HistoryCause) {
	t.Helper()
	history, err := store.History("project")
	if err != nil {
		t.Fatal(err)
	}
	var got []HistoryCause
	for _, entry := range history {
		if entry.AttemptID != "" {
			got = append(got, entry.Cause)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lease history = %v, want %v", got, want)
	}
}

// reserveFixtureLease exercises lease mechanics with admission injected in the fixture.
func (s *Store) reserveFixtureLease(identity contracts.TaskRevision, attemptID string, expiresAt time.Time, prepared horde.PreparedRequest, actor string) (Lease, error) {
	return s.reserveLease(identity, attemptID, expiresAt, prepared, actor, nil)
}
