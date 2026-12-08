package store

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func TestAdmissionAcceptsExactRecipeResults(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*contracts.AcceptanceCheck)
	}{
		{name: "certified recipe"},
		{name: "empty result", mutate: func(check *contracts.AcceptanceCheck) { check.ExpectedResult = "" }},
		{name: "reserved failure", mutate: func(check *contracts.AcceptanceCheck) { check.ExpectedResult = "fail" }},
		{name: "untrimmed ID", mutate: func(check *contracts.AcceptanceCheck) { check.ID += "\n" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newAdmissionFixture(t, func(f *admissionFixture) {
				checks := validation.SyntheticChecks()
				if test.mutate != nil {
					test.mutate(&checks[1])
				}
				f.manifest.Acceptance.Checks = checks
			})
			prepared := fixture.prepare(t)
			_, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, prepared, fixture.evidence, "scheduler")
			if test.mutate == nil {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var rejection *AdmissionError
			if !errors.As(err, &rejection) || rejection.Reason != AdmissionInvalidManifest {
				t.Fatalf("admission = %v, want invalid manifest", err)
			}
		})
	}
}

func TestAdmissionBindsAccreditationSnapshotAndPreparedBody(t *testing.T) {
	fixture := newAdmissionFixture(t, nil)
	prepared := fixture.prepare(t)
	lease, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, prepared, fixture.evidence, "scheduler")
	if err != nil {
		t.Fatal(err)
	}
	if lease.Profile != fixture.profile.Ref || lease.Snapshot != fixture.evidence.Snapshot || lease.Body != prepared.Body() ||
		lease.Request.BodySHA256 != prepared.Metadata().BodySHA256 || !lease.ReplayUntil.Equal(leaseStart.Add(time.Minute)) {
		t.Fatalf("lease does not bind the exact approved request: %+v", lease.Identity)
	}
	store := reopenLeaseStore(t, fixture.dir)
	stored, err := store.CheckLease(lease.Identity)
	if err != nil || stored.Body != prepared.Body() || stored.Profile != lease.Profile || stored.Snapshot != lease.Snapshot {
		t.Fatalf("reopened lease binding = %+v, %v", stored.Identity, err)
	}
	if _, err := store.AdmitAndReserve(fixture.manifest.Task, "second", fixture.expiresAt, prepared, fixture.evidence, "scheduler"); !errors.Is(err, ErrLeaseIneligible) {
		t.Fatalf("second reservation = %v", err)
	}
	assertLeaseHistory(t, store, LeaseReserved)
	if fixture.network.calls != 0 {
		t.Fatalf("admission sent %d requests", fixture.network.calls)
	}
}

func TestAdmissionRejectsBeforeTransport(t *testing.T) {
	for _, test := range []struct {
		name       string
		setup      func(*admissionFixture)
		mutate     func(*testing.T, *admissionFixture)
		reason     AdmissionReason
		underlying error
		state      contracts.RevisionState
	}{
		{name: "profile approval for different project", setup: func(f *admissionFixture) { f.profile.Approval.ProjectID = "other" }, reason: AdmissionAuthorization, underlying: profiles.ErrProfileNotFound},
		{name: "different profile revision", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.Profile.Revision++ }, reason: AdmissionAuthorization, underlying: profiles.ErrProfileNotFound},
		{name: "expired compatibility", setup: func(f *admissionFixture) {
			f.useCompatibility()
			f.profile.Approval.ExpiresAt = leaseStart
		}, reason: AdmissionAuthorization, underlying: profiles.ErrProfileExpired},
		{name: "revoked compatibility", setup: (*admissionFixture).useCompatibility, mutate: func(t *testing.T, f *admissionFixture) { f.revoke(t, leaseStart) }, reason: AdmissionAuthorization, underlying: profiles.ErrProfileRevoked},
		{name: "model not declared", setup: (*admissionFixture).useCompatibility, mutate: func(_ *testing.T, f *admissionFixture) { f.request.Model = "unlisted" }, reason: AdmissionCompatibility, underlying: ErrModelIncompatible},
		{name: "strict schema unavailable", setup: func(f *admissionFixture) {
			f.useCompatibility()
			f.profile.Compatibility.Observations[0].SupportsStrictSchema = false
		}, reason: AdmissionCompatibility, underlying: ErrModelIncompatible},
		{name: "input lacks public authorization", setup: (*admissionFixture).useCompatibility, mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.PublicInput = false }, reason: AdmissionAuthorization, underlying: ErrLeaseIneligible},
		{name: "compatibility for another account", setup: func(f *admissionFixture) {
			f.useCompatibility()
			f.profile.Compatibility.Account = "other"
		}, reason: AdmissionAuthorization, underlying: ErrLeaseIneligible},
		{name: "protected test outside Go maintenance scope", setup: func(f *admissionFixture) {
			f.useCompatibility()
			f.manifest.ChangeScope.Allowed[0].Path = "internal/contracts/manifest_test.go"
		}, reason: AdmissionAuthorization, underlying: ErrLeaseIneligible},
		{name: "revocation inside lease", mutate: func(t *testing.T, f *admissionFixture) { f.revoke(t, leaseStart.Add(time.Minute)) }, reason: AdmissionAuthorization, underlying: profiles.ErrProfileRevoked},
		{name: "same model different template", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.Variant.Template = "other" }, reason: AdmissionCompatibility, underlying: ErrLeaseIneligible},
		{name: "class outside approval", setup: func(f *admissionFixture) { f.manifest.Requirements.Class = "other" }, reason: AdmissionAuthorization, underlying: ErrLeaseIneligible},
		{name: "account outside perimeter", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.Destination.Account = "other" }, reason: AdmissionPerimeter, underlying: ErrLeaseIneligible},
		{name: "worker only authorized by profile", setup: func(f *admissionFixture) {
			f.manifest.Requirements.DataPolicy.Destinations[0].WorkerIDs = []string{"0dd00000-0000-0000-0000-000000000007"}
		}, reason: AdmissionPerimeter, underlying: ErrLeaseIneligible},
		{name: "retention greater than allowed", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.DataRetention = 2 * time.Hour }, reason: AdmissionPerimeter, underlying: ErrLeaseIneligible},
		{name: "same model different messages", mutate: func(_ *testing.T, f *admissionFixture) { f.request.Messages[0].Content = "other input" }, reason: AdmissionPreparedInput, underlying: ErrLeaseIneligible},
		{name: "same messages different snapshot", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.Snapshot.Digest[0] ^= 1 }, reason: AdmissionPreparedInput, underlying: ErrLeaseIneligible},
		{name: "wrong plan", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.PlanRevision++ }, reason: AdmissionInvalidManifest, underlying: ErrStaleRevision, state: contracts.Received},
		{name: "context includes margin and output", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.InputTokens++ }, reason: AdmissionContextLimit, underlying: ErrLeaseIneligible},
		{name: "context arithmetic is bounded", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.ContextMargin = ^uint64(0) }, reason: AdmissionContextLimit, underlying: ErrLeaseIneligible},
		{name: "output exceeds manifest", mutate: func(_ *testing.T, f *admissionFixture) { f.request.MaxCompletionTokens++ }, reason: AdmissionContextLimit, underlying: ErrLeaseIneligible},
		{name: "no eligible available workers", mutate: func(_ *testing.T, f *admissionFixture) { f.evidence.AvailableWorkers = nil }, reason: AdmissionPoolUnavailable, underlying: ErrLeaseIneligible},
		{name: "insufficient validation time", mutate: func(_ *testing.T, f *admissionFixture) { f.expiresAt = f.manifest.Budget.Deadline }, reason: AdmissionTimeWindow, underlying: ErrLeaseExpired},
		{name: "kudos exceeds budget", mutate: func(_ *testing.T, f *admissionFixture) { f.request.MaxKudos++ }, reason: AdmissionBudget, underlying: ErrLeaseBudget},
		{name: "invalid patch path", setup: func(f *admissionFixture) { f.manifest.ChangeScope.Allowed[0].Path = "../outside" }, reason: AdmissionInvalidManifest, underlying: ErrInvalidInput},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newAdmissionFixture(t, test.setup)
			if test.mutate != nil {
				test.mutate(t, fixture)
			}
			_, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, fixture.prepare(t), fixture.evidence, "scheduler")
			var rejection *AdmissionError
			if !errors.As(err, &rejection) || rejection.Reason != test.reason || !errors.Is(err, test.underlying) {
				t.Fatalf("admission rejection = %v, want %s and %v", err, test.reason, test.underlying)
			}
			store := reopenLeaseStore(t, fixture.dir)
			record, err := store.CurrentRevision(fixture.manifest.Task.ProjectID, fixture.manifest.Task.TaskID)
			want := test.state
			if want == "" {
				want = test.reason.revisionState()
			}
			if err != nil || record.State != want || len(record.Attempts) != 0 {
				t.Fatalf("rejected revision = %s with %d attempts, %v", record.State, len(record.Attempts), err)
			}
			if test.state == "" {
				history, err := store.History(fixture.manifest.Task.ProjectID)
				if err != nil || len(history) != 3 || history[2].Cause != AdmissionRejected || history[2].AdmissionReason != test.reason {
					t.Fatalf("rejection history = %+v, %v", history, err)
				}
			}
			if fixture.network.calls != 0 {
				t.Fatalf("rejected admission sent %d requests", fixture.network.calls)
			}
		})
	}
}

func TestAdmissionBindsAlternativePairsAndWorstQuote(t *testing.T) {
	for _, tt := range []struct {
		name      string
		configure func(*admissionFixture)
		want      error
	}{
		{name: "both pairs and full quote"},
		{name: "crossed pairs", configure: func(f *admissionFixture) {
			pairs := f.request.WorkerModels
			pairs[0].Model, pairs[1].Model = pairs[1].Model, pairs[0].Model
		}, want: ErrModelIncompatible},
		{name: "below worst quote", configure: func(f *admissionFixture) {
			f.request.MaxKudos--
		}, want: ErrLeaseBudget},
		{name: "missing quote", configure: func(f *admissionFixture) {
			delete(f.evidence.ModelKudos, "alternative")
		}, want: ErrLeaseBudget},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newAdmissionFixture(t, func(f *admissionFixture) {
				f.useCompatibility()
				first := f.profile.Compatibility.Observations[0]
				first.RefusesPromptOverflow = true
				second := first
				second.WorkerID, second.Model = "0dd00000-0000-0000-0000-000000000007", "alternative"
				second.SupportsJSONSchema, second.SupportsStrictSchema = true, false
				f.profile.Compatibility.Observations = []profiles.CapabilityObservation{first, second}
				f.request.Model = ""
				f.request.Models = []string{first.Model, second.Model}
				f.request.WorkerIDs = []string{first.WorkerID, second.WorkerID}
				f.request.WorkerModels = []horde.WorkerModel{
					{WorkerID: first.WorkerID, Model: first.Model},
					{WorkerID: second.WorkerID, Model: second.Model},
				}
				f.profile.DataPolicy.Destinations[0].WorkerIDs = f.request.WorkerIDs
				f.manifest.Requirements.DataPolicy = f.profile.DataPolicy
				f.evidence.AvailableWorkers = f.request.WorkerIDs
				f.evidence.ModelKudos = map[string]int{first.Model: 2, second.Model: 5}
				if tt.configure != nil {
					tt.configure(f)
				}
			})
			_, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt",
				fixture.expiresAt, fixture.prepare(t), fixture.evidence, "scheduler")
			if !errors.Is(err, tt.want) {
				t.Fatalf("admission = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAdmissionReevaluatesBlockedSnapshotAndPool(t *testing.T) {
	fixture := newAdmissionFixture(t, func(f *admissionFixture) { f.skipSnapshot = true })
	prepared := fixture.prepare(t)
	_, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, prepared, fixture.evidence, "scheduler")
	var rejection *AdmissionError
	if !errors.As(err, &rejection) || rejection.Reason != AdmissionDependencies || !errors.Is(err, ErrSnapshotNotFound) {
		t.Fatalf("admission before snapshot = %v", err)
	}
	fixture.pinSnapshot(t)
	workers := fixture.evidence.AvailableWorkers
	fixture.evidence.AvailableWorkers = nil
	_, err = fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, prepared, fixture.evidence, "scheduler")
	if !errors.As(err, &rejection) || rejection.Reason != AdmissionPoolUnavailable {
		t.Fatalf("first admission = %v", err)
	}
	fixture.evidence.AvailableWorkers = workers
	if _, err := fixture.store.AdmitAndReserve(fixture.manifest.Task, "attempt", fixture.expiresAt, prepared, fixture.evidence, "scheduler"); err != nil {
		t.Fatal(err)
	}
	history, err := fixture.store.History(fixture.manifest.Task.ProjectID)
	if err != nil || len(history) != 5 || history[2].AdmissionReason != AdmissionDependencies ||
		history[3].AdmissionReason != AdmissionPoolUnavailable || history[4].Cause != LeaseReserved {
		t.Fatalf("history = %+v, %v", history, err)
	}
}

type admissionFixture struct {
	dir          string
	store        *Store
	manifest     contracts.TaskManifest
	profile      profiles.Profile
	request      horde.Request
	evidence     AdmissionEvidence
	expiresAt    time.Time
	network      *admissionTransport
	skipSnapshot bool
}

func newAdmissionFixture(t *testing.T, configure func(*admissionFixture)) *admissionFixture {
	t.Helper()
	dir, store := newRecordStore(t)
	store.clock = func() time.Time { return leaseStart }
	manifest := testManifest(1)
	manifest.Base = contracts.GitBase{Repository: "fixture repository", Commit: contracts.CommitID(strings.Repeat("a", 40))}
	manifest.Context = contracts.TaskContext{Objective: "update the fixture"}
	worker := "0dd00000-0000-0000-0000-000000000006"
	destination := horde.Destination{Instance: "https://horde.example", Account: "test-account"}
	manifest.Requirements = contracts.TaskRequirements{
		Class: "code", Impact: "low", Difficulty: "simple", Languages: []string{"Go"},
		MaxContextTokens: 64, MaxOutputTokens: 16, ResultFormat: horde.PatchResultFormat, RequiredProvenance: horde.ObservedProvenance,
		DataPolicy: contracts.DataPolicy{MaxRetention: time.Hour, Destinations: []contracts.InferenceDestination{
			{ServiceID: destination.Instance, WorkerIDs: []string{worker}},
		}},
	}
	manifest.ChangeScope = contracts.ChangeScope{
		MaxFiles: 1, MaxBytes: 256, Allowed: []contracts.AllowedChange{
			{Path: "main.go", Operations: []contracts.ChangeOperation{contracts.ModifyFile}},
		},
	}
	reference := contracts.ArtifactRef{Location: "fixture:policy", Digest: contracts.SHA256{1}, SizeBytes: 1}
	manifest.Acceptance = contracts.AcceptanceCriteria{Recipe: reference, Environment: reference, IntegrationGate: reference,
		Checks: []contracts.AcceptanceCheck{{ID: "test", ExpectedResult: "pass"}}}
	manifest.Budget = contracts.TaskBudget{Deadline: leaseStart.Add(time.Hour), GenerationWindow: 5 * time.Minute,
		ValidationWindow: time.Minute, MaxAttempts: 1, MaxInferenceTokens: 16, MaxValidations: 1,
		MaxCredit: contracts.CreditLimit{Amount: 5, Unit: "kudos"}}
	profile := testProfileApproval(manifest.Task.ProjectID)
	profile.Evidence.At = leaseStart.Add(-time.Hour)
	profile.Approval.ApprovedAt = profile.Evidence.At
	profile.Approval.ExpiresAt = leaseStart.Add(time.Hour)
	profile.DataPolicy = contracts.DataPolicy{MaxRetention: time.Hour, Destinations: []contracts.InferenceDestination{
		{ServiceID: destination.Instance, WorkerIDs: []string{worker}},
	}}
	fixture := &admissionFixture{dir: dir, store: store, manifest: manifest, profile: profile,
		expiresAt: leaseStart.Add(2 * time.Minute), network: &admissionTransport{},
		request: horde.Request{OperationKey: testOperation, Model: profile.Variant.Model,
			Messages: []horde.Message{{Role: "user", Content: "authorized input"}}, WorkerIDs: []string{worker},
			MaxCompletionTokens: 16, MaxContextLength: 64, MaxKudos: 5, MaxPatchBytes: 256},
		evidence: AdmissionEvidence{PlanRevision: manifest.PlanRevision, Profile: profile.Ref, Variant: profile.Variant,
			Destination: destination, AvailableWorkers: []string{worker}, InputTokens: 40, ContextMargin: 8,
			DataRetention: time.Hour, ReplayRetention: time.Minute},
	}
	if configure != nil {
		configure(fixture)
	}
	manifest = fixture.manifest
	if _, err := store.RecordProfile(fixture.profile); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent(manifest.Task.ProjectID, manifest.EventID, []byte("event"), "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordRevision(manifest, "owner"); err != nil {
		t.Fatal(err)
	}
	if !fixture.skipSnapshot {
		fixture.pinSnapshot(t)
	}
	return fixture
}

func (f *admissionFixture) pinSnapshot(t *testing.T) {
	t.Helper()
	snapshot, err := f.store.PinSnapshot(f.manifest.Task, f.manifest.PlanRevision, f.request.Messages, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.evidence.Snapshot = snapshot.Ref
}

func (f *admissionFixture) useCompatibility() {
	f.manifest.Base.Repository = validation.GoRepository
	f.manifest.Acceptance.Recipe.Location = validation.Repository + "/" + validation.Workflow + "@" + string(f.manifest.Base.Commit)
	f.manifest.Acceptance.Environment = validation.GoEnvironment()
	f.manifest.Acceptance.Checks = validation.GoChecks()
	f.manifest.ChangeScope.Allowed[0].Path = "internal/contracts/manifest.go"
	f.profile.Variant, f.evidence.Variant = profiles.Variant{}, profiles.Variant{}
	f.profile.Evidence = profiles.Evidence{}
	f.profile.Compatibility = &profiles.Compatibility{
		Account: f.evidence.Destination.Account,
		Observations: []profiles.CapabilityObservation{{
			Source: "fixture", ObservedAt: f.profile.Approval.ApprovedAt,
			ServiceID: f.evidence.Destination.Instance, WorkerID: f.request.WorkerIDs[0], Model: f.request.Model,
			MaxContextTokens: 64, MaxOutputTokens: 16, SupportsChat: true, SupportsStrictSchema: true, Available: true,
		}},
	}
	f.evidence.PublicInput = true
}

func (f *admissionFixture) revoke(t *testing.T, at time.Time) {
	t.Helper()
	if err := f.store.RevokeProfile(f.profile.Approval.ProjectID, profiles.Revocation{Ref: f.profile.Ref, At: at}); err != nil {
		t.Fatal(err)
	}
}

func (f *admissionFixture) prepare(t *testing.T) horde.PreparedRequest {
	t.Helper()
	client, err := horde.NewClient("https://horde.example", "test-account", "fixture-secret", &http.Client{Transport: f.network})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := client.Prepare(f.request)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

type admissionTransport struct{ calls int }

func (t *admissionTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.calls++
	return nil, errors.New("admission attempted transport")
}
