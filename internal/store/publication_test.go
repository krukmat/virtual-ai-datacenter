package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func newPublicationFixture(t *testing.T, setup func(*admissionFixture)) (*admissionFixture, validation.Request, SnapshotArtifact) {
	t.Helper()
	fixture := newAdmissionFixture(t, setup)
	lease, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, fixture.prepare(t), fixture.evidence, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	path := fixture.manifest.ChangeScope.Allowed[0].Path
	client := stagedResultClient(t, lease, dispatchCandidateForPath(t, path))
	progress := observedDispatchResult(t, fixture, lease, client)
	candidate, err := fixture.store.StageCandidate(progress, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	fixture.store.clock = func() time.Time { return leaseStart.Add(time.Second) }
	request := validation.Request{
		ID: "validation", Candidate: candidate.Identity, Profile: candidate.Profile,
		Snapshot: candidate.Snapshot, Base: candidate.Base, Patch: candidate.PatchRef,
		Scope: fixture.manifest.ChangeScope, Acceptance: fixture.manifest.Acceptance,
		Deadline: leaseStart.Add(fixture.manifest.Budget.ValidationWindow),
		Run: validation.RunIdentity{
			Repository: validation.Repository, Workflow: validation.Workflow,
			Commit: contracts.CommitID(strings.Repeat("a", 40)), ID: "123", Attempt: "1",
		},
	}
	output := []byte("patch interface version 1")
	return fixture, request, SnapshotArtifact{Ref: contentReference(output), Bytes: output}
}

func verifiedPublicationReport(t *testing.T, request validation.Request, verdict validation.Verdict, started, finished time.Time) validation.VerifiedReport {
	t.Helper()
	request.Deadline = request.Deadline.UTC()
	requestBytes, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	report := validation.Report{
		RequestID: request.ID, RequestHash: sha256.Sum256(requestBytes), Candidate: request.Candidate,
		Profile: request.Profile, Base: request.Base, Snapshot: request.Snapshot, Patch: request.Patch,
		Recipe: request.Acceptance.Recipe, Environment: request.Acceptance.Environment, Run: request.Run,
		StartedAt: started, FinishedAt: finished, Verdict: verdict,
	}
	if verdict == validation.Pass {
		for _, check := range request.Acceptance.Checks {
			report.Checks = append(report.Checks, validation.CheckResult{ID: check.ID, Result: check.ExpectedResult})
		}
	} else {
		report.Reason = "synthetic validation result"
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	// The coordinator calls the real verification boundary. This local CLI
	// fixture supplies only the already verified certificate and witness fields.
	attestation := fmt.Sprintf(`[{"certificate":{"runInvocationURI":"https://github.com/%s/actions/runs/%s/attempts/%s","buildTrigger":"workflow_dispatch","runnerEnvironment":"github-hosted","sourceRepositoryIdentifier":"1487673654"},"timestamps":[{"timestamp":%q}]}]`,
		request.Run.Repository, request.Run.ID, request.Run.Attempt, finished.Format(time.RFC3339Nano))
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nprintf '%s\\n' \"$VDC_PUBLICATION_TEST_ATTESTATION\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VDC_PUBLICATION_TEST_ATTESTATION", attestation)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	evidence, err := validation.VerifyEvidence(t.Context(), request, path)
	if err != nil {
		t.Fatal(err)
	}
	return evidence
}

func TestPublicationIsAtomicIdempotentAndConflictSafe(t *testing.T) {
	fixture, request, contract := newPublicationFixture(t, nil)
	evidence := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
	contradiction := verifiedPublicationReport(t, request, validation.FailCandidate, leaseStart, leaseStart.Add(time.Second))
	if _, err := fixture.store.PublishCandidate(validation.VerifiedReport{}, contract, "publisher"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unauthenticated report = %v", err)
	}
	unbound := request
	unbound.ID = "different-scope"
	unbound.Scope.MaxBytes++
	wrongScope := verifiedPublicationReport(t, unbound, validation.Pass, leaseStart, leaseStart.Add(time.Second))
	if _, err := fixture.store.PublishCandidate(wrongScope, contract, "publisher"); !errors.Is(err, ErrValidationMismatch) {
		t.Fatalf("independently verified evidence for different scope = %v", err)
	}

	result, err := fixture.store.PublishCandidate(evidence, contract, "publisher")
	_, _, payload, _ := evidence.Evidence()
	if err != nil || result.Candidate != request.Candidate || result.Report != contentReference(payload) ||
		result.Patch != request.Patch || result.Contract != contract.Ref || result.Snapshot != request.Snapshot {
		t.Fatalf("publish = %+v, %v", result, err)
	}
	store := reopenLeaseStore(t, fixture.dir)
	if got, err := store.PublishCandidate(evidence, contract, "publisher"); err != nil || got != result {
		t.Fatalf("duplicate publication = %+v, %v", got, err)
	}
	if _, err := store.PublishCandidate(contradiction, contract, "publisher"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("contradictory authentic report = %v", err)
	}
	other := SnapshotArtifact{Ref: contentReference([]byte("other interface")), Bytes: []byte("other interface")}
	if _, err := store.PublishCandidate(evidence, other, "publisher"); !errors.Is(err, ErrIdentityConflict) {
		t.Fatalf("same report with a different interface = %v", err)
	}
	if got, err := store.LookupPublication(fixture.manifest.Task); err != nil || got != result {
		t.Fatalf("lookup = %+v, %v", got, err)
	}
	record, err := store.CurrentRevision(fixture.manifest.Task.ProjectID, fixture.manifest.Task.TaskID)
	if err != nil || record.State != contracts.Accepted || len(record.ValidationReports) != 4 ||
		record.ValidationReports[0].Decision != validationMismatch ||
		record.ValidationReports[1].Decision != validationPublished ||
		record.ValidationReports[2].Decision != validationConflict || record.ValidationReports[3].Decision != validationConflict {
		t.Fatalf("validation history = %+v, %v", record.ValidationReports, err)
	}

	replacement := fixture.manifest
	replacement.Task.Revision++
	if _, err := store.RecordRevision(replacement, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LookupPublication(fixture.manifest.Task); !errors.Is(err, ErrPublicationUnavailable) {
		t.Fatalf("historical output was available for dependency resolution: %v", err)
	}
	if got, err := store.PublishCandidate(evidence, contract, "publisher"); err != nil || got != result {
		t.Fatalf("historical replay = %+v, %v", got, err)
	}
}

func TestPublicationRejectsInactiveCandidates(t *testing.T) {
	for _, name := range []string{"deadline", "revocation", "cancellation", "replacement"} {
		t.Run(name, func(t *testing.T) {
			fixture, request, contract := newPublicationFixture(t, nil)
			evidence := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
			var want error
			switch name {
			case "deadline":
				fixture.store.clock = func() time.Time { return request.Deadline }
				want = ErrLeaseExpired
			case "revocation":
				fixture.revoke(t, leaseStart.Add(time.Second))
				want = profiles.ErrProfileRevoked
			case "cancellation":
				if _, err := fixture.store.CloseLease(request.Candidate, LeaseCanceled, "scheduler"); err != nil {
					t.Fatal(err)
				}
				want = ErrLeaseInactive
			case "replacement":
				replacement := fixture.manifest
				replacement.Task.Revision++
				if _, err := fixture.store.RecordRevision(replacement, "owner"); err != nil {
					t.Fatal(err)
				}
				want = ErrLeaseInactive
			}
			if _, err := fixture.store.PublishCandidate(evidence, contract, "publisher"); !errors.Is(err, want) {
				t.Fatalf("publish = %v, want %v", err, want)
			}
			if _, err := reopenLeaseStore(t, fixture.dir).LookupPublication(fixture.manifest.Task); !errors.Is(err, ErrPublicationUnavailable) {
				t.Fatalf("reopened publication = %v", err)
			}
		})
	}
}

func TestCompatibilityApprovalMustRemainActiveThroughPublication(t *testing.T) {
	for _, expire := range []bool{false, true} {
		name := "revoked"
		if expire {
			name = "expired"
		}
		t.Run(name, func(t *testing.T) {
			fixture, expected, contract := newPublicationFixture(t, func(f *admissionFixture) {
				f.useCompatibility()
				f.profile.Approval.ExpiresAt = f.expiresAt
			})
			if _, err := fixture.store.ReserveCandidateValidation(expected.Candidate, expected.ID, expected.Run, "scheduler"); err != nil {
				t.Fatal(err)
			}
			evidence := verifiedPublicationReport(t, expected, validation.Pass, leaseStart.Add(time.Second), leaseStart.Add(2*time.Second))
			want := profiles.ErrProfileRevoked
			if expire {
				fixture.store.clock = func() time.Time { return fixture.expiresAt }
				want = profiles.ErrProfileExpired
			} else {
				fixture.revoke(t, leaseStart.Add(time.Second))
			}
			if _, err := fixture.store.PublishCandidate(evidence, contract, "publisher"); !errors.Is(err, want) {
				t.Fatalf("publish = %v, want %v", err, want)
			}
			if _, err := fixture.store.LookupPublication(expected.Candidate.Revision); !errors.Is(err, ErrPublicationUnavailable) {
				t.Fatalf("lookup publication = %v", err)
			}
		})
	}
}

func TestPublicationRetriesOnlyInfrastructureFailureWithinBudget(t *testing.T) {
	for _, test := range []struct {
		name    string
		verdict validation.Verdict
		budget  uint64
		want    error
	}{
		{"infrastructure can retry", validation.FailInfra, 2, nil},
		{"infrastructure budget spent", validation.FailInfra, 1, ErrValidationBudget},
		{"candidate failure is terminal", validation.FailCandidate, 2, ErrValidationBudget},
		{"inconclusive is terminal", validation.Inconclusive, 2, ErrValidationBudget},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, request, contract := newPublicationFixture(t, func(f *admissionFixture) {
				f.manifest.Budget.MaxValidations = test.budget
			})
			first := verifiedPublicationReport(t, request, test.verdict, leaseStart, leaseStart)
			if _, err := fixture.store.PublishCandidate(first, SnapshotArtifact{}, "publisher"); !errors.Is(err, ErrValidationRejected) {
				t.Fatalf("first verdict = %v", err)
			}
			if _, err := fixture.store.LookupPublication(fixture.manifest.Task); !errors.Is(err, ErrPublicationUnavailable) {
				t.Fatalf("negative verdict made an output available: %v", err)
			}
			request.ID = "validation-retry"
			request.Run.Attempt = "2"
			second := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
			if _, err := fixture.store.PublishCandidate(second, contract, "publisher"); !errors.Is(err, test.want) {
				t.Fatalf("retry = %v, want %v", err, test.want)
			}
		})
	}
}

func TestPublicationSerializesAgainstRevisionReplacement(t *testing.T) {
	fixture, request, contract := newPublicationFixture(t, nil)
	evidence := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
	invalidator := reopenLeaseStore(t, fixture.dir)
	entered, release := make(chan struct{}), make(chan struct{})
	invalidator.clock = func() time.Time {
		close(entered)
		<-release
		return leaseStart.Add(time.Second)
	}
	replacement := fixture.manifest
	replacement.Task.Revision++
	done := make(chan error, 1)
	go func() {
		_, err := invalidator.RecordRevision(replacement, "owner")
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("revision replacement did not take the lock: %v", err)
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("revision replacement did not take the lock")
	}
	_, concurrentErr := fixture.store.PublishCandidate(evidence, contract, "publisher")
	close(release)
	if !errors.Is(concurrentErr, ErrBusy) {
		t.Fatalf("concurrent publication = %v", concurrentErr)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.store.PublishCandidate(evidence, contract, "publisher"); !errors.Is(err, ErrLeaseInactive) {
		t.Fatalf("publication after committed invalidation = %v", err)
	}
	if _, err := reopenLeaseStore(t, fixture.dir).LookupPublication(fixture.manifest.Task); !errors.Is(err, ErrPublicationUnavailable) {
		t.Fatalf("reopened publication = %v", err)
	}
}

func TestPublicationRecoversOneOutcomeAfterUncertainCommit(t *testing.T) {
	fixture, request, contract := newPublicationFixture(t, nil)
	evidence := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
	fixture.store.disk.syncDirectory = func(*os.File) error { return io.ErrClosedPipe }
	if got, err := fixture.store.PublishCandidate(evidence, contract, "publisher"); got != (Publication{}) ||
		!errors.Is(err, ErrCommitUncertain) {
		t.Fatalf("uncertain commit disclosed publication = %+v, %v", got, err)
	}
	if got, err := fixture.store.LookupPublication(fixture.manifest.Task); got != (Publication{}) ||
		!errors.Is(err, ErrCommitUncertain) {
		t.Fatalf("unconfirmed read disclosed publication = %+v, %v", got, err)
	}
	store := reopenLeaseStore(t, fixture.dir)
	got, err := store.PublishCandidate(evidence, contract, "publisher")
	if err != nil || got.Candidate != request.Candidate {
		t.Fatalf("replayed commit = %+v, %v", got, err)
	}
	history, err := store.History(fixture.manifest.Task.ProjectID)
	if err != nil || history[len(history)-1].Cause != CandidatePublished {
		t.Fatalf("recovered history = %+v, %v", history, err)
	}
	count := 0
	for _, entry := range history {
		if entry.Cause == CandidatePublished {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("recovered %d publication events, want 1", count)
	}
	if err := store.disk.update(func(payload []byte) ([]byte, error) {
		state, err := decodeState(payload)
		if err != nil {
			return nil, err
		}
		_, task := state.findTask(fixture.manifest.Task)
		task.Revisions[task.Current].ValidationReports[0].Bytes[0] = '!'
		return json.Marshal(state)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(fixture.dir); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("store opened with corrupt publication report: %v", err)
	}
}
