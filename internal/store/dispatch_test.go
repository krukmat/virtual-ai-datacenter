package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestDispatchRecoversExactRequestAfterRestart(t *testing.T) {
	fixture, lease := reserveDispatchFixture(t)
	posts, reads := 0, 0
	client := newDispatchClient(t, lease.Request.Destination.Account, func(request *http.Request) (*http.Response, error) {
		switch request.Method {
		case http.MethodPost:
			posts++
			if body, err := io.ReadAll(request.Body); err != nil || string(body) != lease.Body {
				t.Errorf("POST body differs from the persisted request: %v", err)
			}
			if posts == 1 {
				return nil, io.ErrUnexpectedEOF
			}
			return dispatchResponse(http.StatusOK, dispatchReceiptJSON()), nil
		case http.MethodGet:
			reads++
			if !strings.HasSuffix(request.URL.Path, "/"+testNative) {
				t.Errorf("GET queried %s", request.URL.Path)
			}
			return dispatchResponse(http.StatusOK, dispatchCandidateJSON(t)), nil
		default:
			t.Fatalf("unexpected method %s", request.Method)
			return nil, nil
		}
	})
	if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); !errors.Is(err, ErrDispatchUncertain) {
		t.Fatalf("ambiguous send = %v", err)
	}
	store := reopenLeaseStore(t, fixture.dir)
	progress, err := store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
	if err != nil || progress.Lease.Receipt == nil || progress.Lease.Receipt.RequestID != testNative {
		t.Fatalf("replay did not durably bind the same receipt: %v", err)
	}
	store = reopenLeaseStore(t, fixture.dir)
	progress, err = store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
	if err != nil || progress.candidate == nil || progress.candidate.lease != lease.Identity || progress.candidate.ref != *progress.Lease.Receipt {
		t.Fatalf("query did not return a correlated candidate: %v", err)
	}
	if posts != 2 || reads != 1 {
		t.Fatalf("transport saw %d POSTs and %d GETs", posts, reads)
	}
}

func TestDispatchFencesBeforeTransport(t *testing.T) {
	for _, name := range []string{"replay expiry", "lease expiry", "revocation", "wrong account", "uncertain durability"} {
		t.Run(name, func(t *testing.T) {
			fixture, lease := reserveDispatchFixture(t)
			account := lease.Request.Destination.Account
			var want error
			var ended HistoryCause
			switch name {
			case "replay expiry":
				fixture.store.clock = func() time.Time { return lease.ReplayUntil }
				want, ended = ErrDispatchUncertain, LeaseUncertain
			case "lease expiry":
				fixture.store.clock = func() time.Time { return lease.ExpiresAt }
				want, ended = ErrLeaseExpired, LeaseExpired
			case "revocation":
				fixture.revoke(t, leaseStart)
				want, ended = profiles.ErrProfileRevoked, LeaseCanceled
			case "wrong account":
				account, want = "wrong-account", horde.ErrCorrelation
			case "uncertain durability":
				fixture.store.disk.syncDirectory = func(*os.File) error { return io.ErrUnexpectedEOF }
				want = errDiskStoreUncertain
			}
			client := newDispatchClient(t, account, func(*http.Request) (*http.Response, error) {
				t.Error("unfenced transport call")
				return nil, io.ErrUnexpectedEOF
			})
			progress, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
			if !errors.Is(err, want) || progress.Lease.EndedBy != ended {
				t.Fatalf("dispatch = %s, %v, want %s, %v", progress.Lease.EndedBy, err, ended, want)
			}
		})
	}
}

func TestDispatchReconcilesUncertainReceiptCommit(t *testing.T) {
	fixture, lease := reserveDispatchFixture(t)
	syncs, posts := 0, 0
	fixture.store.disk.syncDirectory = func(directory *os.File) error {
		syncs++
		if syncs == 2 {
			return io.ErrUnexpectedEOF
		}
		return directory.Sync()
	}
	client := newDispatchClient(t, lease.Request.Destination.Account, func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodPost {
			posts++
			return dispatchResponse(http.StatusAccepted, dispatchReceiptJSON()), nil
		}
		return dispatchResponse(http.StatusOK, dispatchCandidateJSON(t)), nil
	})
	if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); !errors.Is(err, errDiskStoreUncertain) {
		t.Fatalf("receipt commit = %v", err)
	}
	store := reopenLeaseStore(t, fixture.dir)
	progress, err := store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
	if err != nil || progress.candidate == nil || posts != 1 {
		t.Fatalf("receipt recovery returned candidate %t after %d POSTs, %v", progress.candidate != nil, posts, err)
	}
}

func TestDispatchKnownIDNeverFallsBackToPost(t *testing.T) {
	for _, name := range []string{"missing native ID", "result at expiry"} {
		t.Run(name, func(t *testing.T) {
			fixture, lease := reserveDispatchFixture(t)
			calls := 0
			client := newDispatchClient(t, lease.Request.Destination.Account, func(request *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					if request.Method != http.MethodPost {
						t.Errorf("initial method = %s", request.Method)
					}
					return dispatchResponse(http.StatusAccepted, dispatchReceiptJSON()), nil
				}
				if request.Method != http.MethodGet {
					t.Errorf("known receipt used %s", request.Method)
				}
				if name == "missing native ID" {
					return dispatchResponse(http.StatusNotFound, `{}`), nil
				}
				fixture.store.clock = func() time.Time { return lease.ExpiresAt }
				return dispatchResponse(http.StatusOK, dispatchCandidateJSON(t)), nil
			})
			if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); err != nil {
				t.Fatal(err)
			}
			progress, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler")
			want, ended := ErrDispatchUncertain, LeaseUncertain
			if name == "result at expiry" {
				want, ended = ErrLeaseExpired, LeaseExpired
			}
			if !errors.Is(err, want) || progress.candidate != nil || progress.Lease.EndedBy != ended || progress.Lease.Receipt == nil {
				t.Fatalf("reconciliation = %s, %v, candidate %t", progress.Lease.EndedBy, err, progress.candidate != nil)
			}
			if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); !errors.Is(err, ErrLeaseInactive) {
				t.Fatalf("closed attempt = %v", err)
			}
			if calls != 2 {
				t.Fatalf("transport calls = %d", calls)
			}
		})
	}
}

func TestDispatchSerializesWritersAndCancelsAfterLocalClose(t *testing.T) {
	fixture, lease := reserveDispatchFixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	client := newDispatchClient(t, lease.Request.Destination.Account, func(request *http.Request) (*http.Response, error) {
		switch request.Method {
		case http.MethodPost:
			close(entered)
			<-release
			return dispatchResponse(http.StatusAccepted, dispatchReceiptJSON()), nil
		case http.MethodDelete:
			stored, err := fixture.store.LookupLease(lease.Identity.Revision, lease.Identity.AttemptID)
			if err != nil || stored.EndedBy != LeaseCanceled {
				t.Errorf("DELETE preceded durable local cancellation: %v", err)
			}
			return dispatchResponse(http.StatusOK, `{"done":false,"faulted":false,"is_possible":true,"context_adjustments":null,"generations":[]}`), nil
		default:
			return nil, fmt.Errorf("unexpected method %s", request.Method)
		}
	})
	go func() {
		_, err := fixture.store.AdvanceDispatch(context.Background(), lease.Identity, client, "scheduler")
		result <- err
	}()
	select {
	case <-entered:
	case err := <-result:
		t.Fatalf("dispatch failed before the POST: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("transport was not called")
	}
	if _, err := fixture.store.AdvanceDispatch(t.Context(), lease.Identity, client, "scheduler"); !errors.Is(err, ErrBusy) {
		t.Errorf("concurrent dispatch = %v", err)
	}
	if _, err := fixture.store.CancelDispatch(t.Context(), lease.Identity, client, "scheduler"); !errors.Is(err, ErrBusy) {
		t.Errorf("concurrent cancellation = %v", err)
	}
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.CancelDispatch(t.Context(), lease.Identity, client, "scheduler"); err != nil {
		t.Fatal(err)
	}
}

func reserveDispatchFixture(t *testing.T) (*admissionFixture, Lease) {
	t.Helper()
	fixture := newAdmissionFixture(t, nil)
	lease, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, fixture.prepare(t), fixture.evidence, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	return fixture, lease
}

type dispatchTransport func(*http.Request) (*http.Response, error)

func (f dispatchTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func newDispatchClient(t *testing.T, account string, transport dispatchTransport) *horde.Client {
	t.Helper()
	client, err := horde.NewClient("https://horde.example", account, "fixture-secret", &http.Client{Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func dispatchResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func dispatchReceiptJSON() string { return `{"id":"` + testNative + `","kudos":1}` }

func dispatchCandidateJSON(t *testing.T) string {
	t.Helper()
	return dispatchCandidateForPath(t, "main.go")
}

func dispatchCandidateForPath(t *testing.T, path string) string {
	t.Helper()
	proposal, err := json.Marshal(map[string]any{
		"patch": fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n-old\n+new\n", path, path, path, path),
		"files": []string{path},
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"done":true,"faulted":false,"is_possible":true,"context_adjustments":null,"generations":[{"state":"ok","finish_reason":"stop","worker_id":"0dd00000-0000-0000-0000-000000000006","model":"model","message":{"role":"assistant","content":%q}}]}`, proposal)
}
