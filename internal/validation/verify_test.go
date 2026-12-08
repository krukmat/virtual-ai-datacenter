package validation

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
)

func matchingReport() (Request, Report) {
	ref := func(value string) contracts.ArtifactRef {
		return contracts.ArtifactRef{Location: value, Digest: sha256.Sum256([]byte(value)), SizeBytes: uint64(len(value))}
	}
	start := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	request := Request{
		ID: "synthetic-request", Deadline: start.Add(time.Minute),
		Candidate: store.LeaseIdentity{
			Revision:  contracts.TaskRevision{ProjectID: "synthetic-project", TaskID: "synthetic-task", Revision: 1},
			AttemptID: "synthetic-attempt", Generation: 1,
		},
		Profile:  profiles.Ref{ID: "synthetic-profile", Revision: 1},
		Snapshot: ref("synthetic-snapshot"), Patch: ref("synthetic-patch"),
		Base: contracts.GitBase{Repository: "synthetic-base", Commit: contracts.CommitID(strings.Repeat("d", 40))},
		Acceptance: contracts.AcceptanceCriteria{
			Recipe: ref("synthetic-recipe"), Environment: ref("synthetic-environment"),
			Checks: []contracts.AcceptanceCheck{{ID: "build", ExpectedResult: "success"}, {ID: "negative", ExpectedResult: "2"}},
		},
		Run: RunIdentity{
			Repository: Repository, Workflow: Workflow, Commit: contracts.CommitID(strings.Repeat("a", 40)),
			ID: "123", Attempt: "2",
		},
	}
	report := newReport(request, start)
	report.FinishedAt = start.Add(5 * time.Second)
	report.Verdict = Pass
	report.Checks = []CheckResult{{ID: "build", Result: "success"}, {ID: "negative", Result: "2"}}
	return request, report
}

func TestCheckReportFailsClosed(t *testing.T) {
	request, report := matchingReport()
	if err := CheckReport(request, report); err != nil {
		t.Fatalf("matching report: %v", err)
	}
	cases := map[string]func(*Report){
		"different request":  func(r *Report) { r.RequestID += "-different" },
		"different patch":    func(r *Report) { r.Patch.Digest[0] ^= 1 },
		"different base":     func(r *Report) { r.Base.Commit = contracts.CommitID(strings.Repeat("e", 40)) },
		"different recipe":   func(r *Report) { r.Recipe.Digest[0] ^= 1 },
		"different image":    func(r *Report) { r.Environment.Digest[0] ^= 1 },
		"different snapshot": func(r *Report) { r.Snapshot.Digest[0] ^= 1 },
		"different profile":  func(r *Report) { r.Profile.Revision++ },
		"different lease":    func(r *Report) { r.Candidate.Generation++ },
		"different run":      func(r *Report) { r.Run.ID = "124" },
		"different attempt":  func(r *Report) { r.Run.Attempt = "1" },
		"missing check":      func(r *Report) { r.Checks = r.Checks[:1] },
		"failed negative":    func(r *Report) { r.Checks[1].Result = "fail" },
		"duplicate check":    func(r *Report) { r.Checks[1] = r.Checks[0] },
		"expired":            func(r *Report) { r.FinishedAt = request.Deadline },
		"unknown verdict":    func(r *Report) { r.Verdict = "UNKNOWN" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			request, report := matchingReport()
			change(&report)
			if err := CheckReport(request, report); !errors.Is(err, ErrInvalidReport) {
				t.Fatalf("got %v, want invalid report", err)
			}
		})
	}
}

func TestCheckReportRetainsEvidenceOfNonPass(t *testing.T) {
	request, report := matchingReport()
	for _, verdict := range []Verdict{FailCandidate, FailInfra, Inconclusive} {
		report.Verdict = verdict
		report.Checks = nil
		report.Reason = "synthetic preflight result"
		if err := CheckReport(request, report); err != nil {
			t.Errorf("%s: %v", verdict, err)
		}
	}
}

func TestAttestationBindsRepositoryEventAndAttempt(t *testing.T) {
	request, report := matchingReport()
	var proof verifiedAttestation
	proof.Certificate.BuildTrigger = "workflow_dispatch"
	proof.Certificate.RunnerEnvironment = "github-hosted"
	proof.Certificate.SourceRepositoryID = githubRepositoryID
	proof.Certificate.RunInvocationURI = githubURL + Repository + "/actions/runs/123/attempts/2"
	proof.Timestamps = append(proof.Timestamps, struct {
		Timestamp time.Time `json:"timestamp"`
	}{Timestamp: report.FinishedAt})
	response := func(proof verifiedAttestation) []byte {
		t.Helper()
		data, err := json.Marshal([]verifiedAttestation{proof})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if _, err := attestedRunTimestamps(request, response(proof)); err != nil {
		t.Fatalf("matching certificate rejected: %v", err)
	}
	cases := map[string]func(*verifiedAttestation){
		"wrong attempt": func(p *verifiedAttestation) {
			p.Certificate.RunInvocationURI = strings.TrimSuffix(p.Certificate.RunInvocationURI, "2") + "1"
		},
		"wrong run": func(p *verifiedAttestation) {
			p.Certificate.RunInvocationURI = strings.ReplaceAll(p.Certificate.RunInvocationURI, "123", "124")
		},
		"wrong event":  func(p *verifiedAttestation) { p.Certificate.BuildTrigger = "pull_request" },
		"wrong repo":   func(p *verifiedAttestation) { p.Certificate.SourceRepositoryID = "1487673655" },
		"wrong runner": func(p *verifiedAttestation) { p.Certificate.RunnerEnvironment = "self-hosted" },
		"no timestamp": func(p *verifiedAttestation) { p.Timestamps = nil },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			modified := proof
			change(&modified)
			if _, err := attestedRunTimestamps(request, response(modified)); err == nil {
				t.Fatal("mismatched certificate or timestamp was accepted")
			}
		})
	}
}

func TestPassRequiresTimelyWitness(t *testing.T) {
	request, report := matchingReport()
	if err := checkWitnesses(request, report, []time.Time{report.FinishedAt}); err != nil {
		t.Fatalf("timely witness: %v", err)
	}
	for _, timestamp := range []time.Time{report.StartedAt, request.Deadline, request.Deadline.Add(time.Second)} {
		if err := checkWitnesses(request, report, []time.Time{timestamp}); !errors.Is(err, ErrInvalidReport) {
			t.Errorf("witness outside report window %s: %v", timestamp, err)
		}
	}
}
