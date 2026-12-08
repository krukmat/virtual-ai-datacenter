package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func TestCompositionRequiresPassingEvidenceForLivePublications(t *testing.T) {
	fixture, request, outputContract := newPublicationFixture(t, nil)
	evidence := verifiedPublicationReport(t, request, validation.Pass, leaseStart, leaseStart.Add(time.Second))
	publication, err := fixture.store.PublishCandidate(evidence, outputContract, "owner")
	if err != nil {
		t.Fatal(err)
	}
	dependent := fixture.manifest
	dependent.Task.TaskID = "dependent"
	dependent.Dependencies = []contracts.Dependency{{
		Task: publication.Candidate.Revision, Output: publishedPatchOutput, Contract: publication.Contract,
	}}
	if _, err := fixture.store.RecordRevision(dependent, "owner"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := fixture.store.PinSnapshot(dependent.Task, dependent.PlanRevision, fixture.request.Messages, nil)
	if err != nil || len(snapshot.Dependencies) != 1 || snapshot.Dependencies[0].Artifact != publication.Patch {
		t.Fatalf("published dependency: %+v, %v", snapshot.Dependencies, err)
	}

	joint := request
	joint.ID = "composition"
	joint.Acceptance.Recipe = fixture.manifest.Acceptance.IntegrationGate
	joint.Composition = &validation.Composition{
		Commit: contracts.CommitID(strings.Repeat("c", 40)), PlanRevision: publication.PlanRevision,
		Members: []validation.CompositionMember{{
			Candidate: publication.Candidate, Patch: publication.Patch, Report: publication.Report, Contract: publication.Contract,
		}},
	}
	started := publication.PublishedAt
	finished := started.Add(time.Second)
	fixture.store = reopenLeaseStore(t, fixture.dir)
	fixture.store.clock = func() time.Time { return finished }
	failed := verifiedPublicationReport(t, joint, validation.FailCandidate, started, finished)
	if err := fixture.store.CheckComposition(failed, joint); !errors.Is(err, validation.ErrInvalidReport) {
		t.Fatalf("failed joint run passed: %v", err)
	}
	passed := verifiedPublicationReport(t, joint, validation.Pass, started, finished)
	if err := fixture.store.CheckComposition(passed, joint); err != nil {
		t.Fatalf("current composition: %v", err)
	}
	altered := joint
	changed := *joint.Composition
	changed.Members = append([]validation.CompositionMember(nil), joint.Composition.Members...)
	changed.Members[0].Report.Digest[0] ^= 1
	altered.Composition = &changed
	alteredEvidence := verifiedPublicationReport(t, altered, validation.Pass, started, finished)
	if err := fixture.store.CheckComposition(alteredEvidence, altered); !errors.Is(err, ErrCompositionStale) {
		t.Fatalf("authenticated but unpublished report reference passed: %v", err)
	}
	fixture.store.clock = func() time.Time { return joint.Deadline }
	if err := fixture.store.CheckComposition(passed, joint); !errors.Is(err, ErrLeaseExpired) {
		t.Fatalf("expired gate: %v", err)
	}
	fixture.store.clock = func() time.Time { return finished }
	replacement := fixture.manifest
	replacement.Task.Revision++
	if _, err := fixture.store.RecordRevision(replacement, "owner"); err != nil {
		t.Fatal(err)
	}
	record, err := fixture.store.CurrentRevision(dependent.Task.ProjectID, dependent.Task.TaskID)
	if err != nil || record.State != contracts.Obsolete {
		t.Fatalf("dependent state after replacement: %s, %v", record.State, err)
	}
	if err := fixture.store.CheckComposition(passed, joint); !errors.Is(err, ErrCompositionStale) {
		t.Fatalf("obsolete member passed: %v", err)
	}
}
