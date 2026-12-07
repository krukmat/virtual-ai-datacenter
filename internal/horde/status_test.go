package horde

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStatusRequiresAnEligibleCompleteGeneration(t *testing.T) {
	good := generation(validContent)
	for _, tt := range []struct {
		name, body string
		want       error
	}{
		{"adjusted while waiting", statusJSON(false, false, true,
			`[{"from":256,"to":128,"reason":"worker_max_length"}]`, ""), ErrContextAdjusted},
		{"adjusted result", statusJSON(true, false, true,
			`[{"from":256,"to":128,"reason":"worker_max_length"}]`, good), ErrContextAdjusted},
		{"faulted", statusJSON(true, true, true, "null", good), ErrFaulted},
		{"no generation", statusJSON(true, false, true, "null", ""), ErrInvalidGeneration},
		{"too many generations", statusJSON(true, false, true, "null", good+","+good), ErrInvalidGeneration},
		{"censored", statusJSON(true, false, true, "null", strings.Replace(good, `"state":"ok"`, `"state":"censored"`, 1)), ErrInvalidGeneration},
		{"truncated", statusJSON(true, false, true, "null", strings.Replace(good, `"finish_reason":"stop"`, `"finish_reason":"length"`, 1)), ErrInvalidGeneration},
		{"worker outside allowlist", statusJSON(true, false, true, "null", strings.Replace(good, workerID, requestID, 1)), ErrCorrelation},
		{"wrong model", statusJSON(true, false, true, "null", strings.Replace(good, "qualified-model", "other-model", 1)), ErrCorrelation},
		{"tool call", statusJSON(true, false, true, "null",
			strings.Replace(good, `"reasoning_content"`, `"tool_calls":[{}],"reasoning_content"`, 1)), ErrInvalidGeneration},
		{"no content", statusJSON(true, false, true, "null",
			`{"state":"ok","finish_reason":"stop","worker_id":"`+workerID+`","model":"qualified-model","text":"legacy","message":{"role":"assistant","content":null}}`), ErrInvalidGeneration},
		{"invalid patch", statusJSON(true, false, true, "null", generation(`{"patch":"fake","files":["ok"]}`)), ErrInvalidProposal},
		{"missing adjustment evidence", `{"done":true,"faulted":false,"is_possible":true,"generations":[]}`, ErrProtocol},
		{"missing done", `{"faulted":false,"is_possible":true,"context_adjustments":null,"generations":[]}`, ErrProtocol},
		{"null generations", `{"done":true,"faulted":false,"is_possible":true,"context_adjustments":null,"generations":null}`, ErrProtocol},
	} {
		t.Run(tt.name, func(t *testing.T) {
			httpClient := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
			})}
			client := testClient(t, "https://instance.invalid", "account", httpClient)
			r := prepare(t, client, exampleRequest())
			status, err := client.Status(t.Context(), r, knownRequest(r))
			if !errors.Is(err, tt.want) || status.Candidate != nil {
				t.Fatalf("status = %+v, error = %v, want %v", status, err, tt.want)
			}
			if tt.want == ErrContextAdjusted && (len(status.ContextAdjustments) != 1 ||
				status.ContextAdjustments[0].Reason != "worker_max_length" || status.ContextAdjustments[0].To != 128) {
				t.Errorf("missing adjustment details: %+v", status)
			}
			if tt.want == ErrFaulted && (!status.Faulted || status.FaultCode != "ChatWorkerFault") {
				t.Errorf("missing fault details: %+v", status)
			}
		})
	}
}
