package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestStagingCommitsImmutableCandidateAndLeaseTogether(t *testing.T) {
	fixture, lease := reserveDispatchFixture(t)
	first := dispatchCandidateJSON(t)
	second := strings.ReplaceAll(first, "+new", "+another")
	client := stagedResultClient(t, lease, first, second)
	progress := observedDispatchResult(t, fixture, lease, client)
	other, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
	if err != nil || !other.HasCandidate() {
		t.Fatalf("second observation = %v", err)
	}
	candidate, err := fixture.store.StageCandidate(progress, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if candidate.PatchRef.Digest != sha256.Sum256([]byte(candidate.Proposal.Patch)) ||
		candidate.PatchRef.SizeBytes != uint64(len(candidate.Proposal.Patch)) || candidate.Native.RequestID != testNative ||
		candidate.Identity != lease.Identity || candidate.Profile != lease.Profile || candidate.Snapshot != lease.Snapshot ||
		candidate.Base != fixture.manifest.Base || candidate.Model != fixture.profile.Variant.Model ||
		candidate.WorkerID != lease.Request.WorkerIDs[0] || candidate.NativeState != "ok" || candidate.FinishReason != "stop" {
		t.Fatal("staged candidate lost identity, scope or bytes")
	}
	candidate.Proposal.Files[0] = "changed after staging"
	store := reopenLeaseStore(t, fixture.dir)
	stored, err := store.LookupStagedCandidate(lease.Identity)
	if err != nil || stored.PatchRef != candidate.PatchRef || stored.Proposal.Files[0] != "main.go" {
		t.Fatalf("reopened candidate = %v", err)
	}
	if duplicate, err := store.StageCandidate(progress, "scheduler"); err != nil || duplicate.PatchRef != stored.PatchRef {
		t.Fatalf("identical replay did not return original reference: %v", err)
	}
	if _, err := store.StageCandidate(other, "scheduler"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("conflicting replay = %v", err)
	}
	revision, err := store.CurrentRevision(lease.Identity.Revision.ProjectID, lease.Identity.Revision.TaskID)
	if err != nil || revision.State != contracts.Validating || revision.latestLease().EndedBy != LeaseCompleted {
		t.Fatalf("staging state = %s, %v", revision.State, err)
	}
	history, err := store.History(lease.Identity.Revision.ProjectID)
	if err != nil || len(history) != 6 || history[4].Cause != LeaseCompleted || history[5].Cause != CandidateStaged ||
		history[5].Digest != stored.PatchRef.Digest {
		t.Fatalf("staging history = %+v, %v", history, err)
	}
	fixture.store = store
	fixture.revoke(t, leaseStart)
	if _, err := store.LookupStagedCandidate(lease.Identity); !errors.Is(err, profiles.ErrProfileRevoked) {
		t.Fatalf("revoked staged lookup = %v", err)
	}
	replacement := fixture.manifest
	replacement.Task.Revision++
	if _, err := store.RecordRevision(replacement, "owner"); err != nil {
		t.Fatal(err)
	}
	state, err := store.readState()
	if err != nil {
		t.Fatal(err)
	}
	_, task := state.findTask(lease.Identity.Revision)
	historical := task.Revisions[lease.Identity.Revision.Revision]
	if historical.State != contracts.Obsolete || historical.Staged.PatchRef != stored.PatchRef {
		t.Fatal("replacement lost the historical staging reference")
	}
}

func TestStagingRejectsScopeAndLateObservations(t *testing.T) {
	for _, name := range []string{"outside scope", "lease expiry", "cancellation", "revision replacement", "profile revoked"} {
		t.Run(name, func(t *testing.T) {
			fixture, lease := reserveDispatchFixture(t)
			body := dispatchCandidateJSON(t)
			if name == "outside scope" {
				body = strings.ReplaceAll(body, "main.go", "other.go")
			}
			progress := observedDispatchResult(t, fixture, lease, stagedResultClient(t, lease, body))
			var want error
			switch name {
			case "outside scope":
				want = ErrCandidateRejected
			case "lease expiry":
				fixture.store.clock = func() time.Time { return lease.ExpiresAt }
				want = ErrLeaseExpired
			case "cancellation":
				if _, err := fixture.store.CloseLease(lease.Identity, LeaseCanceled, "scheduler"); err != nil {
					t.Fatal(err)
				}
				want = ErrLeaseInactive
			case "revision replacement":
				replacement := fixture.manifest
				replacement.Task.Revision++
				if _, err := fixture.store.RecordRevision(replacement, "owner"); err != nil {
					t.Fatal(err)
				}
				want = ErrLeaseInactive
			case "profile revoked":
				fixture.revoke(t, leaseStart)
				want = profiles.ErrProfileRevoked
			}
			if _, err := fixture.store.StageCandidate(progress, "scheduler"); !errors.Is(err, want) {
				t.Fatalf("stage = %v, want %v", err, want)
			}
			if _, err := fixture.store.LookupStagedCandidate(lease.Identity); !errors.Is(err, ErrCandidateUnavailable) {
				t.Fatalf("rejected result available for validation: %v", err)
			}
		})
	}
}

func TestStagingRejectsCorruptCandidateAfterReopen(t *testing.T) {
	fixture, lease := reserveDispatchFixture(t)
	progress := observedDispatchResult(t, fixture, lease, stagedResultClient(t, lease, dispatchCandidateJSON(t)))
	if _, err := fixture.store.StageCandidate(progress, "scheduler"); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.disk.update(func(payload []byte) ([]byte, error) {
		state, err := decodeState(payload)
		if err != nil {
			return nil, err
		}
		_, task := state.findTask(lease.Identity.Revision)
		task.Revisions[task.Current].Staged.Proposal.Patch += "corrupt bytes"
		return json.Marshal(state)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(fixture.dir); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("corrupt candidate reopened: %v", err)
	}
}

func observedDispatchResult(t *testing.T, fixture *admissionFixture, lease Lease, client *horde.Client) DispatchProgress {
	t.Helper()
	if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); err != nil {
		t.Fatal(err)
	}
	progress, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
	if err != nil || !progress.HasCandidate() {
		t.Fatalf("observed candidate = %v", err)
	}
	return progress
}

func stagedResultClient(t *testing.T, lease Lease, results ...string) *horde.Client {
	t.Helper()
	return newDispatchClient(t, lease.Request.Destination.Account, func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodPost {
			return dispatchResponse(http.StatusAccepted, dispatchReceiptJSON()), nil
		}
		if request.Method != http.MethodGet || len(results) == 0 {
			t.Fatalf("unexpected %s request", request.Method)
		}
		body := results[0]
		results = results[1:]
		return dispatchResponse(http.StatusOK, body), nil
	})
}
