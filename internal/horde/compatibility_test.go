package horde

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestProfileRequestCompatibility(t *testing.T) {
	approvedAt := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	evidenceBytes := []byte("synthetic evidence")
	evidence := contracts.ArtifactRef{Location: "fixture/acceptance", Digest: sha256.Sum256(evidenceBytes), SizeBytes: uint64(len(evidenceBytes))}
	approved := profiles.Profile{
		Ref:   profiles.Ref{ID: "fixture-profile", Revision: 1},
		Scope: profiles.Scope{Class: "bounded-patch", MaxImpact: "low", Difficulty: "local"},
		Variant: profiles.Variant{
			Model: "qualified-model", Revision: "r1", Quantization: "fixture", Tokenizer: "fixture",
			Template: "fixture", Runtime: "fixture", Configuration: "fixture",
		},
		Limits:     profiles.Limits{MaxContextTokens: 3072, MaxOutputTokens: 384},
		DataPolicy: contracts.DataPolicy{Destinations: []contracts.InferenceDestination{{ServiceID: "fixture-service", WorkerIDs: []string{workerID}}}},
		Evidence:   profiles.Evidence{Artifacts: []contracts.ArtifactRef{evidence}, At: approvedAt, N: 19, K: 19},
		Approval: profiles.Approval{
			ProjectID: "fixture-project", Policy: evidence, ApprovedBy: "fixture-owner", ApprovedAt: approvedAt, ExpiresAt: approvedAt.Add(time.Hour),
		},
	}
	registry, err := profiles.NewRegistry([]profiles.Profile{approved}, nil)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := registry.Active(approved.Ref, approvedAt)
	if err != nil {
		t.Fatal(err)
	}

	var sentBody []byte
	client := testClient(t, "https://instance.invalid", "fixture-account", &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v2/generate/chat/async":
			var readErr error
			sentBody, readErr = io.ReadAll(r.Body)
			if readErr != nil {
				t.Fatal(readErr)
			}
			return &http.Response{StatusCode: http.StatusAccepted, Body: io.NopCloser(strings.NewReader(`{"id":"` + requestID + `","kudos":1}`))}, nil
		case "GET /api/v2/generate/chat/status/" + requestID:
			body := statusJSON(true, false, true, "null", generation(validContent))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
			return nil, nil
		}
	})})

	req := exampleRequest()
	req.Model = profile.Variant.Model
	req.WorkerIDs = profile.DataPolicy.Destinations[0].WorkerIDs
	req.MaxContextLength = int(profile.Limits.MaxContextTokens)
	req.MaxCompletionTokens = int(profile.Limits.MaxOutputTokens)
	prepared := prepare(t, client, req)
	receipt, err := client.Submit(t.Context(), prepared)
	if err != nil {
		t.Fatal(err)
	}
	var wire chatRequest
	if err := json.Unmarshal(sentBody, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Model != req.Model || !slices.Equal(wire.Horde.Only, req.WorkerIDs) ||
		wire.MaxCompletionTokens != req.MaxCompletionTokens || wire.Horde.MaxContextLength != req.MaxContextLength ||
		string(sentBody) != prepared.Body() || receipt.Ref.BodySHA256 != sha256.Sum256(sentBody) {
		t.Fatal("request lost part of the selected profile or its byte correlation")
	}

	status, err := client.Status(t.Context(), prepared, receipt.Ref)
	if err != nil || status.Candidate == nil {
		t.Fatalf("controlled status yielded no candidate: %v", err)
	}
	if status.Candidate.Model != profile.Variant.Model || status.Candidate.WorkerID != req.WorkerIDs[0] {
		t.Fatal("controlled generation did not retain the selected model and worker")
	}
}
