package horde

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const (
	operationKey = "9118ac42-1418-4ed1-8fd5-dfe6873cb184"
	requestID    = "acae97d4-35b6-4f69-be91-b74cdab8269e"
	workerID     = "e4012768-b73c-4321-9af0-314b378a53d0"
	otherWorker  = "679d8f16-25c9-4309-a1bf-fc60d74d195c"
	validPatch   = "--- a/pkg/file.go\n+++ b/pkg/file.go\n@@ -1 +1 @@\n-old\n+new\n"
	validContent = `{"patch":"--- a/pkg/file.go\n+++ b/pkg/file.go\n@@ -1 +1 @@\n-old\n+new\n","files":["pkg/file.go"]}`
)

func exampleRequest() Request {
	return Request{
		OperationKey: strings.ToUpper(operationKey), Model: "qualified-model",
		Messages:            []Message{{Role: "user", Content: "Authorized synthetic snapshot"}},
		WorkerIDs:           []string{strings.ToUpper(workerID), otherWorker},
		MaxCompletionTokens: 256, MaxContextLength: 2048, MaxKudos: 10, MaxPatchBytes: 1024,
	}
}

func testClient(t *testing.T, origin, account string, httpClient *http.Client) *Client {
	t.Helper()
	client, err := NewClient(origin, account, "fixture-key", httpClient)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestNewClientTransportPolicy(t *testing.T) {
	for _, tt := range []struct {
		origin string
		allow  bool
	}{
		{"https://instance.invalid", true},
		{"http://127.0.0.1:8080", true},
		{"http://127.0.0.2", true},
		{"http://[::1]:8080", true},
		{"http://[::ffff:127.0.0.1]", true},
		{"http://instance.invalid", false},
		{"http://localhost", false},
		{"http://127.0.0.1.instance.invalid", false},
		{"http://192.168.1.1", false},
		{"http://[2001:db8::1]", false},
		{"http://0.0.0.0", false},
		{"http://[::]", false},
	} {
		t.Run(tt.origin, func(t *testing.T) {
			client, err := NewClient(tt.origin, "account", "fixture-key", forbiddenHTTP(t))
			if tt.allow && (client == nil || err != nil) {
				t.Fatalf("valid origin rejected: %v", err)
			}
			if !tt.allow && (client != nil || err == nil) {
				t.Fatal("invalid origin accepted")
			}
		})
	}
}

func prepare(t *testing.T, client *Client, request Request) PreparedRequest {
	t.Helper()
	prepared, err := client.Prepare(request)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

func knownRequest(r PreparedRequest) RequestRef {
	return RequestRef{
		Destination: r.destination, OperationKey: r.operationKey, BodySHA256: r.digest, RequestID: requestID,
	}
}

func generation(content string) string {
	message, _ := json.Marshal(content)
	return fmt.Sprintf(`{"state":"ok","finish_reason":"stop","worker_id":%q,"model":"qualified-model",
		"text":"ignored","message":{"role":"assistant","content":%s,"reasoning_content":"ignored"}}`, workerID, message)
}

func statusJSON(done, faulted, possible bool, adjustments, generations string) string {
	waiting, waitTime := 1, 6
	if done {
		waiting, waitTime = 0, 0
	}
	faultCode := "null"
	if faulted {
		faultCode = `"ChatWorkerFault"`
	}
	return fmt.Sprintf(`{"done":%t,"faulted":%t,"is_possible":%t,"waiting":%d,"processing":0,
		"queue_position":%d,"wait_time":%d,"kudos":2.5,"context_adjustments":%s,"generations":[%s],
		"fault_rc":%s,"extra_native_field":true}`, done, faulted, possible, waiting, waiting, waitTime, adjustments, generations, faultCode)
}

func TestNativeChatLifecycle(t *testing.T) {
	request := exampleRequest()
	bodyClient := testClient(t, "https://instance.invalid", "account", forbiddenHTTP(t))
	expectedBody := prepare(t, bodyClient, request).Body()
	assertNativeBody(t, expectedBody)
	var mu sync.Mutex
	posts := 0
	gets := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Client-Agent") != clientAgent || r.Header.Get("Accept") != "application/json" {
			t.Error("missing producer headers")
		}
		switch r.Method {
		case http.MethodPost:
			posts++
			if r.URL.Path != "/api/v2/generate/chat/async" || r.Header.Get("apikey") != "fixture-key" ||
				r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected submit route or headers: %s", r.URL.Path)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != expectedBody {
				t.Error("submit did not send the exact prepared bytes")
			}
			if posts == 1 {
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprintf(w, `{"id":%q,"kudos":3.5,"message":"availability warning","warnings":[{"code":"Notice","message":"fixture"}]}`, requestID)
				return
			}
			fmt.Fprintf(w, `{"id":%q,"kudos":4}`, requestID)
		case http.MethodGet, http.MethodDelete:
			if r.URL.Path != "/api/v2/generate/chat/status/"+requestID || r.Header.Get("apikey") != "" {
				t.Errorf("unexpected status/cancel route or headers: %s", r.URL.Path)
			}
			if r.Method == http.MethodDelete {
				// Even a successful generation in this pre-cancellation snapshot is ineligible.
				fmt.Fprint(w, statusJSON(true, false, true, "null", generation(validContent)))
				return
			}
			gets++
			if gets == 1 {
				fmt.Fprint(w, statusJSON(false, false, false, "null", ""))
				return
			}
			fmt.Fprint(w, statusJSON(true, false, true, "null", generation(validContent)))
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer server.Close()

	client := testClient(t, server.URL+"/", "account", server.Client())
	r := prepare(t, client, request)
	request.Messages[0].Content = "changed after preparation"
	request.WorkerIDs[0] = NewOperationKey()

	first, err := client.Submit(t.Context(), r)
	if err != nil || first.Replayed || first.Kudos != 3.5 || first.Message != "availability warning" ||
		len(first.Warnings) != 1 || first.Warnings[0].Code != "Notice" ||
		first.Ref != knownRequest(r) || first.Ref.BodySHA256 != sha256.Sum256([]byte(expectedBody)) {
		t.Fatalf("new receipt = %+v, %v", first, err)
	}
	replay, err := client.Submit(t.Context(), r)
	if err != nil || !replay.Replayed || replay.Ref != first.Ref || replay.Kudos != 4 {
		t.Fatalf("replayed receipt = %+v, %v", replay, err)
	}

	waiting, err := client.Status(t.Context(), r, replay.Ref)
	if err != nil || waiting.Done || waiting.IsPossible || waiting.Waiting != 1 ||
		waiting.WaitTimeSeconds != 6 || waiting.Candidate != nil || waiting.Ref != first.Ref {
		t.Fatalf("waiting snapshot = %+v, %v", waiting, err)
	}
	done, err := client.Status(t.Context(), r, first.Ref)
	if err != nil || !done.Done || done.Candidate == nil || done.Candidate.WorkerID != workerID ||
		done.Candidate.Model != "qualified-model" || done.Candidate.Proposal.Patch != validPatch ||
		!reflect.DeepEqual(done.Candidate.Proposal.Files, []string{"pkg/file.go"}) {
		t.Fatalf("completed snapshot = %+v, %v", done, err)
	}
	beforeCancel, err := client.Cancel(t.Context(), first.Ref)
	if err != nil || !beforeCancel.Done || beforeCancel.GenerationCount != 1 || beforeCancel.Candidate != nil {
		t.Fatalf("pre-cancel snapshot = %+v, %v", beforeCancel, err)
	}
}

func assertNativeBody(t *testing.T, body string) {
	t.Helper()
	const want = `{"model":"qualified-model","messages":[{"role":"user","content":"Authorized synthetic snapshot"}],
		"max_completion_tokens":256,"n":1,"horde":{"only":["` + workerID + `","` + otherWorker + `"],
		"conformance":"strict","context_fit":"reject","max_context_length":2048,"max_kudos":10,
		"operation_key":"` + operationKey + `"},"response_format":{"type":"json_schema","json_schema":{
		"name":"patch_proposal","strict":true,"schema":{"type":"object","properties":{"patch":{"type":"string"},
		"files":{"type":"array","items":{"type":"string"}}},"required":["patch","files"],"additionalProperties":false}}}}`
	var actual, expected map[string]any
	if json.Unmarshal([]byte(body), &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil ||
		!reflect.DeepEqual(actual, expected) {
		t.Errorf("unexpected native body: %s", body)
	}
}

func TestSubmitRecoversAfterUncertainResponse(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sent = append(sent, string(body))
		if len(sent) == 1 {
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, "{")
			return
		}
		fmt.Fprintf(w, `{"id":%q,"kudos":4}`, requestID)
	}))
	defer server.Close()
	client := testClient(t, server.URL, "account", server.Client())
	r := prepare(t, client, exampleRequest())
	if _, err := client.Submit(t.Context(), r); !errors.Is(err, ErrProtocol) {
		t.Fatalf("uncertain submit: %v", err)
	}
	recovered, err := client.Submit(t.Context(), r)
	mu.Lock()
	defer mu.Unlock()
	if err != nil || !recovered.Replayed || recovered.Ref != knownRequest(r) ||
		!reflect.DeepEqual(sent, []string{r.Body(), r.Body()}) {
		t.Fatalf("explicit replay failed: %+v, %v", recovered, err)
	}
}

func TestRejectMismatchedCorrelationBeforeHTTP(t *testing.T) {
	client := testClient(t, "https://instance.invalid", "account", forbiddenHTTP(t))
	otherAccount := testClient(t, "https://instance.invalid", "other", forbiddenHTTP(t))
	otherInstance := testClient(t, "https://other.invalid", "account", forbiddenHTTP(t))
	r := prepare(t, client, exampleRequest())
	for _, other := range []*Client{otherAccount, otherInstance} {
		if _, err := other.Submit(t.Context(), r); !errors.Is(err, ErrCorrelation) {
			t.Errorf("wrong destination on submit: %v", err)
		}
		if _, err := other.Cancel(t.Context(), knownRequest(r)); !errors.Is(err, ErrCorrelation) {
			t.Errorf("wrong destination on cancel: %v", err)
		}
	}
	for name, update := range map[string]func(*RequestRef){
		"id is a path": func(ref *RequestRef) { ref.RequestID = "../not-an-id" },
		"operation":    func(ref *RequestRef) { ref.OperationKey = NewOperationKey() },
		"body digest":  func(ref *RequestRef) { ref.BodySHA256[0] ^= 1 },
	} {
		t.Run(name, func(t *testing.T) {
			ref := knownRequest(r)
			update(&ref)
			if _, err := client.Status(t.Context(), r, ref); !errors.Is(err, ErrCorrelation) {
				t.Errorf("wrong correlation on status: %v", err)
			}
		})
	}
}

func TestPrepareRejectsUnsupportedRequests(t *testing.T) {
	client := testClient(t, "https://instance.invalid", "account", forbiddenHTTP(t))
	for name, update := range map[string]func(*Request){
		"key":               func(r *Request) { r.OperationKey = "" },
		"model":             func(r *Request) { r.Model = "" },
		"no workers":        func(r *Request) { r.WorkerIDs = nil },
		"duplicate workers": func(r *Request) { r.WorkerIDs = []string{workerID, strings.ToUpper(workerID)} },
		"worker not UUID":   func(r *Request) { r.WorkerIDs = []string{"worker"} },
		"too few tokens":    func(r *Request) { r.MaxCompletionTokens = 15 },
		"too many tokens":   func(r *Request) { r.MaxCompletionTokens = 16385 },
		"context limit":     func(r *Request) { r.MaxContextLength = 0 },
		"kudos cap":         func(r *Request) { r.MaxKudos = 0 },
		"patch limit":       func(r *Request) { r.MaxPatchBytes = 0 },
		"message count":     func(r *Request) { r.Messages = nil },
		"tool message":      func(r *Request) { r.Messages[0].Role = "tool" },
		"text bytes":        func(r *Request) { r.Messages[0].Content = strings.Repeat("x", (1<<20)+1) },
		"text UTF-8":        func(r *Request) { r.Messages[0].Content = "\xff" },
	} {
		t.Run(name, func(t *testing.T) {
			r := exampleRequest()
			update(&r)
			if _, err := client.Prepare(r); err == nil {
				t.Error("accepted invalid request")
			}
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func forbiddenHTTP(t *testing.T) *http.Client {
	t.Helper()
	return &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected HTTP call")
		return nil, errors.New("HTTP disabled")
	})}
}

func TestHTTPFailuresExposeStatusAndReturnCode(t *testing.T) {
	for _, tt := range []struct {
		name, method, code string
		status             int
		kind               ErrorKind
	}{
		{"operation conflict", "POST", "OperationKeyConflict", 400, OperationConflict},
		{"context limit", "POST", "PromptExceedsContext", 400, Rejected},
		{"kudos cap", "POST", "ChatKudosCapExceeded", 400, CostRefused},
		{"invalid key", "POST", "InvalidAPIKey", 401, Unauthorized},
		{"capacity", "POST", "NoEligibleWorker", 403, NoEligibleWorker},
		{"unknown model", "POST", "UnknownChatModel", 404, UnknownModel},
		{"status expired", "GET", "RequestNotFound", 404, RequestNotFound},
		{"cancel expired", "DELETE", "RequestNotFound", 404, RequestNotFound},
		{"rate limit", "GET", "TooManyPrompts", 429, RateLimited},
		{"admission closed", "POST", "ChatAdmissionDisabled", 503, Unavailable},
		{"gateway without JSON", "POST", "", 502, Unavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			httpClient := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != tt.method {
					t.Errorf("method = %s, want %s", req.Method, tt.method)
				}
				body := "proxy returned HTML"
				if tt.code != "" {
					body = fmt.Sprintf(`{"rc":%q,"message":"private snapshot data"}`, tt.code)
				}
				return &http.Response{StatusCode: tt.status, Header: http.Header{"Retry-After": {"11"}},
					Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			client := testClient(t, "https://instance.invalid", "account", httpClient)
			r := prepare(t, client, exampleRequest())
			var err error
			switch tt.method {
			case "POST":
				_, err = client.Submit(t.Context(), r)
			case "GET":
				_, err = client.Status(t.Context(), r, knownRequest(r))
			case "DELETE":
				_, err = client.Cancel(t.Context(), knownRequest(r))
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Method != tt.method || apiErr.StatusCode != tt.status ||
				apiErr.Code != tt.code || apiErr.Kind != tt.kind || apiErr.RetryAfter != "11" ||
				strings.Contains(err.Error(), "private snapshot data") {
				t.Errorf("error = %+v, want HTTP %d (%s / %s)", apiErr, tt.status, tt.kind, tt.code)
			}
		})
	}
}

func TestCancelledContextAndRedirect(t *testing.T) {
	httpClient := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	})}
	client := testClient(t, "https://instance.invalid", "account", httpClient)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.Submit(ctx, prepare(t, client, exampleRequest()))
	var transportErr *TransportError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &transportErr) {
		t.Errorf("transport error = %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/generate/chat/async" {
			t.Error("unexpected redirect")
			return
		}
		http.Redirect(w, r, "/outside-contract", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client = testClient(t, server.URL, "account", server.Client())
	_, err = client.Submit(t.Context(), prepare(t, client, exampleRequest()))
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTemporaryRedirect {
		t.Errorf("redirect = %v", err)
	}
}
