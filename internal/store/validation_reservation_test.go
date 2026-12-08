package store

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func TestGoValidationRequiresDurableExactReservation(t *testing.T) {
	fixture, expected, contract := newPublicationFixture(t, func(f *admissionFixture) {
		f.manifest.Base.Repository = validation.GoRepository
		f.manifest.Acceptance.Recipe.Location = validation.Repository + "/" + validation.Workflow + "@" + strings.Repeat("a", 40)
		f.manifest.Acceptance.Environment = validation.GoEnvironment()
		f.manifest.Acceptance.Checks = validation.GoChecks()
		f.manifest.Budget.MaxValidations = 2
	})
	boundAt := leaseStart.Add(time.Second)
	finished := boundAt.Add(time.Second)
	passing := verifiedPublicationReport(t, expected, validation.Pass, boundAt, finished)
	if _, err := fixture.store.PublishCandidate(passing, contract, "publisher"); !errors.Is(err, ErrValidationMismatch) {
		t.Fatalf("publication without reservation = %v", err)
	}
	wrong := expected.Run
	wrong.Attempt = "2"
	if _, err := fixture.store.ReserveCandidateValidation(expected.Candidate, expected.ID, wrong, "scheduler"); !errors.Is(err, ErrValidationMismatch) {
		t.Fatalf("reserving a rerun = %v", err)
	}
	reserved, err := fixture.store.ReserveCandidateValidation(expected.Candidate, expected.ID, expected.Run, "scheduler")
	if err != nil || !reflect.DeepEqual(reserved, expected) {
		t.Fatalf("reservation = %+v, %v", reserved, err)
	}
	fixture.store = reopenLeaseStore(t, fixture.dir)
	fixture.store.clock = func() time.Time { return finished }
	read, err := fixture.store.LookupCandidateValidation(expected.Candidate)
	if err != nil || !reflect.DeepEqual(read, reserved) {
		t.Fatalf("reservation after reopen = %+v, %v", read, err)
	}
	replayed, err := fixture.store.ReserveCandidateValidation(expected.Candidate, expected.ID, expected.Run, "scheduler")
	if err != nil || !reflect.DeepEqual(replayed, reserved) {
		t.Fatalf("reserve replay = %+v, %v", replayed, err)
	}
	other := expected
	other.Run.ID = "456"
	for _, another := range []validation.Request{other, {ID: "different-id", Run: expected.Run}} {
		if _, err := fixture.store.ReserveCandidateValidation(expected.Candidate, another.ID, another.Run, "scheduler"); !errors.Is(err, ErrIdentityConflict) {
			t.Fatalf("reserving duplicate CI = %v", err)
		}
	}
	unbound := verifiedPublicationReport(t, other, validation.Pass, boundAt, finished)
	tooEarly := verifiedPublicationReport(t, expected, validation.Pass, leaseStart, finished)
	for _, rejected := range []validation.VerifiedReport{unbound, tooEarly} {
		if _, err := fixture.store.PublishCandidate(rejected, contract, "publisher"); !errors.Is(err, ErrValidationMismatch) {
			t.Fatalf("publication with unreserved execution = %v", err)
		}
	}
	publication, err := fixture.store.PublishCandidate(passing, contract, "publisher")
	if err != nil {
		t.Fatal(err)
	}
	reopened := reopenLeaseStore(t, fixture.dir)
	got, patch, report, err := reopened.LookupPublishedEvidence(expected.Candidate.Revision)
	_, _, signed, _ := passing.Evidence()
	if err != nil || got != publication || contentReference(patch) != publication.Patch || !bytes.Equal(report, signed) {
		t.Fatalf("exact publication evidence after reopen = %+v, %v", got, err)
	}
	history, err := reopened.History(expected.Candidate.Revision.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range history {
		if entry.Cause == ValidationReserved {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("durable reservation count = %d", count)
	}
}
