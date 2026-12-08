package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

const (
	maintenanceWorker = "0dd00000-0000-0000-0000-000000000006"
	alternativeWorker = "0dd00000-0000-0000-0000-000000000007"
)

var maintenanceFiles = []string{"internal/contracts/patch.go", "internal/plans/graph.go"}

type maintenanceFixture struct {
	root, repository string
	identity         validation.RunIdentity
	proposals        map[string]contracts.PatchProposal
}

// The first phase dispatches only through a fixture transport. Hosted mode
// additionally runs Docker and leaves reports for the independent attestation job.
func TestMaintenanceBatch(t *testing.T) {
	phase := os.Getenv("VDC_ACCEPTANCE_PHASE")
	root := os.Getenv("VDC_ACCEPTANCE_DIR")
	if phase == "" {
		root = t.TempDir()
	} else if root == "" {
		t.Fatal("VDC_ACCEPTANCE_DIR is required for hosted acceptance")
	}
	repository, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fixture := maintenanceFixture{root: root, repository: repository, identity: validation.RunIdentity{
		Repository: validation.Repository, Workflow: validation.Workflow, Commit: contracts.CommitID(strings.TrimSpace(string(maintenanceGit(t, repository, "rev-parse", "HEAD")))),
		ID: os.Getenv("GITHUB_RUN_ID"), Attempt: os.Getenv("GITHUB_RUN_ATTEMPT"),
	}, proposals: make(map[string]contracts.PatchProposal)}
	switch phase {
	case "", "stage", "prepare":
		fixture.stage(t)
		if phase == "prepare" {
			fixture.validate(t)
		}
	case "verify":
		fixture.publish(t)
	default:
		t.Fatalf("unknown acceptance phase %q", phase)
	}
}

func (f maintenanceFixture) stage(t *testing.T) {
	t.Helper()
	t.Setenv("VDC_HORDE_API_KEY", "fixture-only")
	input, policy := f.inputs(t)
	maintenanceJSON(t, f.path("batch.json"), input)
	maintenanceJSON(t, f.path("policy.json"), policy)
	transport := &maintenanceTransport{proposals: f.proposals, submitted: make(map[string]string), posts: make(map[string]int)}
	first := f.cli(t, transport, "run")
	if first[2].Reason == "" || first[2].State == contracts.InProgress || transport.posts["contracts"] != 1 || transport.posts["plans"] != 1 {
		t.Fatalf("admission and first transport exchange: %+v, posts=%v", first, transport.posts)
	}
	// A changed availability observation must not alter an already frozen POST.
	policy.Tasks[0].AvailableWorkers = []string{maintenanceWorker}
	maintenanceJSON(t, f.path("policy.json"), policy)
	second := f.cli(t, transport, "resume")
	if second[0].State != contracts.InProgress || second[1].State != contracts.InProgress || transport.posts["contracts"] != 2 || transport.posts["plans"] != 1 {
		t.Fatalf("expected two active requests after exact replay: %+v, posts=%v", second, transport.posts)
	}
	s, err := store.Open(f.path("store"))
	if err != nil {
		t.Fatal(err)
	}
	task := input.Tasks[0].Manifest.Task
	lease, err := s.LookupLease(task, batchAttemptID(task))
	expectedPairs := []horde.WorkerModel{
		{WorkerID: alternativeWorker, Model: "alternative-model"},
		{WorkerID: maintenanceWorker, Model: "fixture-model"},
	}
	if err != nil || lease.Profile != policy.Profiles[1].Ref || lease.Request.Model != "" ||
		!slices.Equal(lease.Request.Models, []string{"alternative-model", "fixture-model"}) ||
		!slices.Equal(lease.Request.WorkerIDs, []string{maintenanceWorker, alternativeWorker}) ||
		!slices.Equal(lease.Request.WorkerModels, expectedPairs) ||
		lease.Request.ResponseMode != horde.JSONSchemaNonStrict || lease.Request.MaxKudos != 4 ||
		lease.Body != transport.submitted["contracts"] {
		t.Fatalf("expected both disjoint pairs, worst quote and exact bytes on the durable lease: %+v, %v", lease.Request, err)
	}
	approved, err := s.LookupProfile(task.ProjectID, lease.Profile)
	if err != nil || approved.Compatibility == nil || approved.Variant != (profiles.Variant{}) || approved.Evidence.N != 0 {
		t.Fatalf("expected the technical approval without accreditation: %v", err)
	}
	history, err := s.History(input.Tasks[0].Manifest.Task.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	receipts := make(map[string]bool)
	for _, entry := range history {
		if entry.Cause == store.LeaseReceiptBound {
			receipts[entry.NativeID] = true
		}
	}
	if len(receipts) != 2 {
		t.Fatalf("expected two independent native receipts before completion, got %v", receipts)
	}
	transport.finish = true
	third := f.cli(t, transport, "resume")
	for _, result := range third[:2] {
		if result.State != contracts.Validating || result.Candidate == nil || result.Candidate.Generation != 1 {
			t.Fatalf("expected original staged candidate: %+v", result)
		}
	}
	maintenanceJSON(t, f.path("candidates.json"), third[:2])
	t.Log("disjoint worker models and accredited approval dispatched, exact replay recovered, both staged; unauthorized task rejected")
}

func (f maintenanceFixture) inputs(t *testing.T) (batchInput, batchPolicy) {
	t.Helper()
	now := time.Now().UTC()
	policy := batchPolicy{Origin: "https://horde.example", Account: "maintenance-fixture", Actor: "fixture-owner"}
	dataPolicy := contracts.DataPolicy{MaxRetention: time.Hour, Destinations: []contracts.InferenceDestination{
		{ServiceID: policy.Origin, WorkerIDs: []string{maintenanceWorker, alternativeWorker}},
	}}
	policyRef := maintenanceRef("fixture:public-policy", []byte("public fixtures only"))
	profile := profiles.Profile{
		Ref:     profiles.Ref{ID: "fixture-go", Revision: 1},
		Scope:   profiles.Scope{Class: "code", MaxImpact: "low", Difficulty: "simple", Languages: []string{"Go"}},
		Variant: profiles.Variant{Model: "fixture-model", Revision: "1", Quantization: "fixture", Tokenizer: "fixture", Template: "fixture", Runtime: "fixture", Configuration: "fixture"},
		Limits:  profiles.Limits{MaxContextTokens: 256, MaxOutputTokens: 64}, DataPolicy: dataPolicy,
		Evidence: profiles.Evidence{Artifacts: []contracts.ArtifactRef{policyRef}, At: now.Add(-time.Hour), N: 2, K: 2},
		Approval: profiles.Approval{ProjectID: "maintenance-example", Policy: policyRef, ApprovedBy: "fixture-owner", ApprovedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)},
	}
	compatible := profile
	compatible.Ref.ID = "fixture-go-compatibility"
	compatible.Variant, compatible.Evidence = profiles.Variant{}, profiles.Evidence{}
	option := profiles.CapabilityObservation{
		Source: "fixture:capabilities", ObservedAt: profile.Approval.ApprovedAt,
		ServiceID: policy.Origin, WorkerID: maintenanceWorker, Model: "fixture-model",
		MaxContextTokens: 256, MaxOutputTokens: 64, SupportsChat: true, Available: true,
		SupportsJSONSchema: true, RefusesPromptOverflow: true,
	}
	alternative, missingOverflow, tooExpensive := option, option, option
	alternative.WorkerID, alternative.Model = alternativeWorker, "alternative-model"
	missingOverflow.Model, missingOverflow.RefusesPromptOverflow = "missing-overflow", false
	tooExpensive.Model = "too-expensive"
	compatible.Compatibility = &profiles.Compatibility{
		Account: policy.Account, Observations: []profiles.CapabilityObservation{option, missingOverflow, tooExpensive, alternative},
	}
	policy.Profiles = []profiles.Profile{profile, compatible}
	workflow := maintenanceGit(t, f.repository, "show", string(f.identity.Commit)+":"+validation.Workflow)
	recipe := maintenanceRef(validation.Repository+"/"+validation.Workflow+"@"+string(f.identity.Commit), workflow)
	var input batchInput
	for index, name := range []string{"contracts", "plans", "unapproved"} {
		path := maintenanceFiles[index%len(maintenanceFiles)]
		identity := contracts.TaskRevision{ProjectID: profile.Approval.ProjectID, TaskID: contracts.TaskID(name), Revision: 1}
		manifest := contracts.TaskManifest{
			SchemaVersion: contracts.ManifestVersion, Task: identity, EventID: "maintenance-example", PlanRevision: 1,
			Base:    contracts.GitBase{Repository: validation.GoRepository, Commit: f.identity.Commit},
			Context: contracts.TaskContext{Objective: "Exercise the public Go maintenance recipe"},
			Requirements: contracts.TaskRequirements{Class: "code", Impact: "low", Difficulty: "simple", Languages: []string{"Go"},
				MaxContextTokens: 256, MaxOutputTokens: 64, ResultFormat: horde.PatchResultFormat, RequiredProvenance: horde.ObservedProvenance, DataPolicy: dataPolicy},
			ChangeScope: contracts.ChangeScope{MaxFiles: 1, MaxBytes: 2048,
				Allowed: []contracts.AllowedChange{{Path: path, Operations: []contracts.ChangeOperation{contracts.ModifyFile}}}},
			Acceptance: contracts.AcceptanceCriteria{Recipe: recipe, Environment: validation.GoEnvironment(), Checks: validation.GoChecks(), IntegrationGate: policyRef},
			Budget: contracts.TaskBudget{Deadline: now.Add(45 * time.Minute), GenerationWindow: 2 * time.Minute,
				ValidationWindow: 30 * time.Minute, MaxAttempts: 1, MaxInferenceTokens: 64, MaxCredit: contracts.CreditLimit{Amount: 5, Unit: "kudos"}, MaxValidations: 1},
		}
		input.Tasks = append(input.Tasks, batchTask{Manifest: manifest, Event: []byte("public example"), Messages: []horde.Message{{Role: "user", Content: name}}})
		if name == "unapproved" {
			continue
		}
		authorization := taskAuthorization{Task: identity, Profile: profile.Ref,
			Request:          horde.Request{WorkerIDs: []string{maintenanceWorker}, MaxCompletionTokens: 64, MaxContextLength: 256, MaxKudos: 5, MaxPatchBytes: 2048},
			AvailableWorkers: []string{maintenanceWorker}, InputTokens: 64, ContextMargin: 16,
			DataRetention: time.Hour, ReplayRetention: time.Minute, LeaseDuration: 90 * time.Second}
		if name == "contracts" {
			authorization.Profile, authorization.PublicInput = compatible.Ref, true
			authorization.Request.WorkerIDs = []string{alternativeWorker, maintenanceWorker}
			authorization.AvailableWorkers = authorization.Request.WorkerIDs
			authorization.ModelKudos = map[string]int{
				"fixture-model": 2, "alternative-model": 4, "missing-overflow": 1, "too-expensive": 6,
			}
		}
		policy.Tasks = append(policy.Tasks, authorization)
		lines := strings.SplitN(string(maintenanceGit(t, f.repository, "show", string(f.identity.Commit)+":"+path)), "\n", 4)
		patch := fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,3 +1,4 @@\n %s\n+// Maintenance acceptance fixture.\n %s\n %s\n", path, path, path, path, lines[0], lines[1], lines[2])
		f.proposals[name] = contracts.PatchProposal{Patch: patch, Files: []string{path}}
	}
	return input, policy
}

func (f maintenanceFixture) validate(t *testing.T) {
	t.Helper()
	if !trustedValidationRun(f.identity) {
		t.Fatal("prepare requires the exact hosted main run")
	}
	if err := os.Mkdir(f.path("reports"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range f.candidates(t) {
		name := string(candidate.Task.TaskID)
		f.validationCLI(t, candidate, "reserve-validation", "--request", "validate-"+name,
			"--ci-commit", string(f.identity.Commit), "--ci-run", f.identity.ID)
		payload := f.validationCLI(t, candidate, "validate", "--repository", f.repository, "--report", f.path("reports", name+".json"))
		var report validation.Report
		if err := json.Unmarshal(payload, &report); err != nil || report.Verdict != validation.Pass {
			t.Fatalf("%s: expected authentic Go execution PASS, got %s (%s): %v", name, report.Verdict, report.Reason, err)
		}
		t.Logf("%s: isolated Go recipe %s", name, report.Verdict)
	}
}

func (f maintenanceFixture) publish(t *testing.T) {
	t.Helper()
	candidates := f.candidates(t)
	contract := f.path("output-contract.txt")
	if err := os.WriteFile(contract, []byte("Exact independently attested unified diff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := f.path("reports", string(candidates[0].Task.TaskID)+".json")
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	tampered := f.path("tampered.json")
	if err := os.WriteFile(tampered, append(original, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	args := append(f.validationArgs(candidates[0], "publish"), "--report", tampered, "--contract", contract)
	if err := run(t.Context(), args, io.Discard, nil); !errors.Is(err, validation.ErrUnauthenticated) {
		t.Fatalf("mutated report must fail attestation verification: %v", err)
	}
	for _, candidate := range candidates {
		name := string(candidate.Task.TaskID)
		path := f.path("reports", name+".json")
		first := f.validationCLI(t, candidate, "publish", "--report", path, "--contract", contract)
		replay := f.validationCLI(t, candidate, "publish", "--report", path, "--contract", contract)
		if !bytes.Equal(first, replay) {
			t.Fatalf("%s: publication replay changed the record", name)
		}
	}
	results := f.cli(t, nil, "export")
	s, err := store.Open(f.path("store"))
	if err != nil {
		t.Fatal(err)
	}
	history, err := s.History(candidates[0].Task.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	publications := 0
	for _, entry := range history {
		if entry.Cause == store.CandidatePublished {
			publications++
		}
	}
	if publications != 2 || results[0].Publication == nil || results[1].Publication == nil || results[0].Publication.Patch == results[1].Publication.Patch {
		t.Fatalf("expected two unique independent publications; history=%d", publications)
	}
	for _, result := range results[:2] {
		name := string(result.Task.TaskID)
		report, err := os.ReadFile(f.path("reports", name+".json"))
		if err != nil || result.State != contracts.Accepted || !bytes.Equal(result.Report, report) ||
			result.Publication.Report.Digest != sha256.Sum256(result.Report) || result.Publication.Patch.Digest != sha256.Sum256(result.Patch) {
			t.Fatalf("%s: exported patch or report does not match the recorded publication: %v", name, err)
		}
		if !maintenanceBaseMatches(f.identity.Commit, result.Report) || maintenanceBaseMatches("0000000000000000000000000000000000000000", result.Report) {
			t.Fatalf("%s: consumer must revalidate after the base changes", name)
		}
		t.Logf("%s: unique publication, patch %x, report %x", name, result.Publication.Patch.Digest, result.Publication.Report.Digest)
	}
	maintenanceJSON(t, f.path("publications.json"), results)
	t.Log("tampered report rejected; exact export verified; base changes require consumer revalidation")
}

func maintenanceBaseMatches(base contracts.CommitID, evidence []byte) bool {
	var report validation.Report
	return json.Unmarshal(evidence, &report) == nil && report.Base.Commit == base
}

func (f maintenanceFixture) cli(t *testing.T, transport http.RoundTripper, command string) []taskResult {
	t.Helper()
	args := []string{command, "--store", f.path("store"), "--batch", f.path("batch.json")}
	if command == "run" || command == "resume" {
		args = append(args, "--policy", f.path("policy.json"))
	}
	var output bytes.Buffer
	if err := run(t.Context(), args, &output, transport); err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	var results []taskResult
	if err := json.Unmarshal(output.Bytes(), &results); err != nil || len(results) != 3 {
		t.Fatalf("%s result shape: %v, %s", command, err, output.Bytes())
	}
	return results
}

func (f maintenanceFixture) candidates(t *testing.T) []taskResult {
	t.Helper()
	payload, err := os.ReadFile(f.path("candidates.json"))
	var candidates []taskResult
	if err != nil || json.Unmarshal(payload, &candidates) != nil || len(candidates) != 2 {
		t.Fatalf("invalid acceptance candidate checkpoint: %v", err)
	}
	return candidates
}

func (f maintenanceFixture) validationArgs(candidate taskResult, command string) []string {
	return []string{command, "--store", f.path("store"), "--project", string(candidate.Task.ProjectID), "--task", string(candidate.Task.TaskID),
		"--revision", strconv.FormatUint(uint64(candidate.Task.Revision), 10), "--attempt", candidate.Candidate.AttemptID}
}

func (f maintenanceFixture) validationCLI(t *testing.T, candidate taskResult, command string, flags ...string) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := run(t.Context(), append(f.validationArgs(candidate, command), flags...), &output, nil); err != nil {
		t.Fatalf("%s %s: %v", command, candidate.Task.TaskID, err)
	}
	return output.Bytes()
}

func (f maintenanceFixture) path(parts ...string) string {
	return filepath.Join(f.root, filepath.Join(parts...))
}

func maintenanceGit(t *testing.T, repository string, args ...string) []byte {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", repository}, args...)...).Output()
	if err != nil {
		t.Fatalf("read pinned Git checkout: %v", err)
	}
	return output
}

func maintenanceJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func maintenanceRef(location string, contents []byte) contracts.ArtifactRef {
	return contracts.ArtifactRef{Location: location, Digest: sha256.Sum256(contents), SizeBytes: uint64(len(contents))}
}

type maintenanceTransport struct {
	mutex     sync.Mutex
	proposals map[string]contracts.PatchProposal
	submitted map[string]string
	posts     map[string]int
	finish    bool
}

func (tr *maintenanceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	tr.mutex.Lock()
	defer tr.mutex.Unlock()
	ids := map[string]string{"contracts": "00000000-0000-4000-8000-000000000001", "plans": "00000000-0000-4000-8000-000000000002"}
	if request.Method == http.MethodPost {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			return nil, err
		}
		var parsed struct{ Messages []horde.Message }
		if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Messages) != 1 || ids[parsed.Messages[0].Content] == "" {
			return nil, errors.New("unexpected fixture submission")
		}
		name := parsed.Messages[0].Content
		tr.posts[name]++
		if previous := tr.submitted[name]; previous != "" && previous != string(body) {
			return nil, errors.New("resume changed the persisted request or operation key")
		}
		tr.submitted[name] = string(body)
		if name == "contracts" && tr.posts[name] == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return maintenanceResponse(fmt.Sprintf(`{"id":%q,"kudos":1}`, ids[name])), nil
	}
	if request.Method != http.MethodGet {
		return nil, errors.New("unexpected fixture transport method")
	}
	for name, id := range ids {
		if !strings.HasSuffix(request.URL.Path, "/"+id) || tr.submitted[name] == "" {
			continue
		}
		if !tr.finish {
			return maintenanceResponse(`{"done":false,"faulted":false,"is_possible":true,"processing":1}`), nil
		}
		proposal := tr.proposals[name]
		encoded, err := json.Marshal(map[string]any{"patch": proposal.Patch, "files": proposal.Files})
		if err != nil {
			return nil, err
		}
		worker, model := maintenanceWorker, "fixture-model"
		if name == "contracts" {
			worker, model = alternativeWorker, "alternative-model"
		}
		return maintenanceResponse(fmt.Sprintf(`{"done":true,"faulted":false,"is_possible":true,"context_adjustments":null,"generations":[{"state":"ok","finish_reason":"stop","worker_id":%q,"model":%q,"message":{"role":"assistant","content":%q}}]}`, worker, model, encoded)), nil
	}
	return nil, errors.New("unexpected fixture receipt")
}

func maintenanceResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
