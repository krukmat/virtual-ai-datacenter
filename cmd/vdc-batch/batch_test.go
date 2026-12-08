package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
)

func TestBatchResumeRequiresCurrentManifest(t *testing.T) {
	t.Setenv("VDC_HORDE_API_KEY", "fixture-only")
	directory := t.TempDir()
	stateDir := filepath.Join(directory, "store")
	batchPath := filepath.Join(directory, "batch.json")
	policyPath := filepath.Join(directory, "policy.json")
	manifest := contracts.TaskManifest{
		SchemaVersion: contracts.ManifestVersion,
		Task:          contracts.TaskRevision{ProjectID: "fixture", TaskID: "task", Revision: 1},
		EventID:       "event",
		PlanRevision:  1,
	}
	batch := batchInput{Tasks: []batchTask{{Manifest: manifest, Event: []byte("event")}}}
	writeBatchFixture(t, batchPath, batch)
	writeBatchFixture(t, policyPath, batchPolicy{Origin: "https://horde.example", Account: "fixture", Actor: "operator"})

	transport := denyBatchTransport{t: t}
	args := []string{"run", "--store", stateDir, "--batch", batchPath, "--policy", policyPath}
	var output bytes.Buffer
	if err := run(t.Context(), args, &output, transport); err != nil {
		t.Fatal(err)
	}
	assertBatchReason(t, output.Bytes(), string(store.AdmissionAuthorization))

	batch.Tasks[0].Manifest.Context.Objective = "changed content under the same identity"
	writeBatchFixture(t, batchPath, batch)
	args[0] = "resume"
	output.Reset()
	if err := run(t.Context(), args, &output, transport); err != nil {
		t.Fatal(err)
	}
	assertBatchReason(t, output.Bytes(), "IDENTITY_CONFLICT")

	batch.Tasks[0].Manifest.Task.Revision++
	writeBatchFixture(t, batchPath, batch)
	output.Reset()
	if err := run(t.Context(), args, &output, transport); err != nil {
		t.Fatal(err)
	}
	assertBatchReason(t, output.Bytes(), "STALE_REVISION")
	coordinator, err := store.Open(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	current, err := coordinator.CurrentRevision(manifest.Task.ProjectID, manifest.Task.TaskID)
	if err != nil || current.Manifest.Task != manifest.Task || len(current.Attempts) != 0 {
		t.Fatalf("current revision changed or dispatched: %v", err)
	}
}

func writeBatchFixture(t *testing.T, path string, value any) {
	t.Helper()
	contents, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertBatchReason(t *testing.T, output []byte, want string) {
	t.Helper()
	var results []taskResult
	if err := json.Unmarshal(output, &results); err != nil || len(results) != 1 || results[0].Reason != want {
		t.Fatalf("results = %s, error = %v, want reason %s", output, err, want)
	}
}

type denyBatchTransport struct{ t *testing.T }

func (transport denyBatchTransport) RoundTrip(*http.Request) (*http.Response, error) {
	transport.t.Fatal("unauthorized task reached the transport")
	return nil, nil
}

func TestCoveringModelsFavorsNewWorkersAndBreaksTiesByName(t *testing.T) {
	options := map[string][]string{
		"a": {"1"},
		"b": {"1", "2"},
		"c": {"3"},
		"d": {"3"},
		"e": {"4"},
		"f": {"5"},
		"g": {"6"},
	}
	if got, want := coveringModels(options), []string{"b", "c", "e", "f", "g"}; !slices.Equal(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}
