package validation

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

func compositionFixture() (Request, Report) {
	request, report := matchingReport()
	request.Scope.Allowed = []contracts.AllowedChange{{Path: "main.go", Operations: []contracts.ChangeOperation{contracts.ModifyFile}}}
	first := CompositionMember{Candidate: request.Candidate, Patch: request.Patch,
		Report: request.Snapshot, Contract: request.Acceptance.Recipe}
	second := first
	second.Candidate.Revision.TaskID += "-second"
	second.Candidate.AttemptID += "-second"
	request.Composition = &Composition{
		Commit: contracts.CommitID(strings.Repeat("e", 40)), PlanRevision: 1,
		Members: []CompositionMember{first, second},
	}
	report.RequestHash = requestHash(request)
	return request, report
}

func TestVerifiedCompositionBindsApprovedInputs(t *testing.T) {
	request, report := compositionFixture()
	verified, raw := verifyFixture(t, request, report)
	if err := CheckComposition(verified, request); err != nil {
		t.Fatal(err)
	}
	for caseName, alter := range map[string]func(*Request){
		"missing composition": func(r *Request) { r.Composition = nil },
		"different commit":    func(r *Request) { r.Composition.Commit = r.Run.Commit },
		"different plan":      func(r *Request) { r.Composition.PlanRevision++ },
		"reordered members": func(r *Request) {
			r.Composition.Members[0], r.Composition.Members[1] = r.Composition.Members[1], r.Composition.Members[0]
		},
		"omitted member":      func(r *Request) { r.Composition.Members = r.Composition.Members[:1] },
		"different patch":     func(r *Request) { r.Composition.Members[0].Patch.Digest[0] ^= 1 },
		"different report":    func(r *Request) { r.Composition.Members[0].Report.Digest[0] ^= 1 },
		"different interface": func(r *Request) { r.Composition.Members[0].Contract.Digest[0] ^= 1 },
		"different recipe":    func(r *Request) { r.Acceptance.Recipe.Digest[0] ^= 1 },
	} {
		t.Run(caseName, func(t *testing.T) {
			other := request.clone()
			alter(&other)
			if err := CheckComposition(verified, other); !errors.Is(err, ErrInvalidReport) {
				t.Fatalf("altered composition accepted: %v", err)
			}
		})
	}
	request.Scope.Allowed[0].Operations[0] = contracts.DeleteFile
	request.Composition.Members[0].Contract.Digest[0] ^= 1
	copied, copiedReport, contents, ok := verified.Evidence()
	if !ok || string(contents) != raw || requestHash(copied) != report.RequestHash {
		t.Fatal("authenticated bytes or request changed")
	}
	copied.Composition.Members[0].Contract.Digest[0] ^= 1
	copied.Acceptance.Checks[0].ID += "-mutated"
	copied.Scope.Allowed[0].Operations[0] = contracts.DeleteFile
	copiedReport.Checks[0].Result = "fail"
	contents[0] ^= 1
	copied, copiedReport, contents, ok = verified.Evidence()
	if !ok || string(contents) != raw || requestHash(copied) != report.RequestHash || copiedReport.Checks[0] != report.Checks[0] {
		t.Fatal("caller mutated authenticated evidence through a defensive copy")
	}
}

func TestCompositionRejectsIncompleteOrNegativeEvidence(t *testing.T) {
	request, report := compositionFixture()
	for name, alter := range map[string]func(*Composition){
		"duplicate revision": func(c *Composition) { c.Members[1].Candidate = c.Members[0].Candidate },
		"other project":      func(c *Composition) { c.Members[0].Candidate.Revision.ProjectID += "-other" },
		"missing acceptance": func(c *Composition) { c.Members[0].Report = contracts.ArtifactRef{} },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := request.clone()
			alter(invalid.Composition)
			recomputed := report
			recomputed.RequestHash = requestHash(invalid)
			if err := CheckReport(invalid, recomputed); !errors.Is(err, ErrInvalidReport) {
				t.Fatalf("incomplete composition accepted: %v", err)
			}
		})
	}
	if err := CheckComposition(VerifiedReport{}, request); !errors.Is(err, ErrInvalidReport) {
		t.Fatalf("zero proof accepted: %v", err)
	}
	report.Verdict, report.Reason = FailCandidate, "combined functional check failed"
	report.Checks[1].Result = "fail"
	verified, _ := verifyFixture(t, request, report)
	if err := CheckComposition(verified, request); !errors.Is(err, ErrInvalidReport) {
		t.Fatalf("negative composition approved: %v", err)
	}
}

func verifyFixture(t *testing.T, request Request, report Report) (VerifiedReport, string) {
	t.Helper()
	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	contents, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	// This controlled verifier response exercises byte retention, witness checks,
	// and request binding without a local credential or a network dependency.
	proof := `[{"certificate":{"runInvocationURI":"https://github.com/` + Repository +
		`/actions/runs/123/attempts/2","buildTrigger":"workflow_dispatch","runnerEnvironment":"github-hosted",` +
		`"sourceRepositoryIdentifier":"` + githubRepositoryID + `"},"timestamps":[{"timestamp":"2026-12-08T08:00:05Z"}]}]`
	t.Setenv("VALIDATION_FIXTURE_PROOF", proof)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nprintf '%s' \"$VALIDATION_FIXTURE_PROOF\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyEvidence(t.Context(), request, reportPath)
	if err != nil {
		t.Fatal(err)
	}
	return verified, string(contents)
}
