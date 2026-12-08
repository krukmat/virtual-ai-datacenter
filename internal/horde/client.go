package horde

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	chatPath         = "/api/v2/generate/chat"
	clientAgent      = "virtual-ai-datacenter:0:github.com/krukmat/virtual-ai-datacenter"
	maxResponseBytes = 16 << 20
)

var (
	ErrCorrelation = errors.New("Horde request correlation mismatch")
	ErrProtocol    = errors.New("invalid Horde API response")
)

// Client targets one Horde instance and account.
type Client struct {
	destination Destination
	apiKey      string
	http        *http.Client
}

// Destination returns the instance and account used to prepare requests.
func (c *Client) Destination() Destination {
	return c.destination
}

// NewClient accepts the instance origin and the stable account ID associated with
// the key. HTTPS is required except for literal loopback IPs used for local tests.
// It uses a 30-second timeout when no HTTP client is supplied.
func NewClient(origin, accountID, apiKey string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return nil, errors.New("Horde instance must be an HTTP(S) origin")
	}
	if u.Scheme == "http" && !net.ParseIP(u.Hostname()).IsLoopback() {
		return nil, errors.New("Horde requires HTTPS outside loopback IP addresses")
	}
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(apiKey) == "" ||
		strings.ContainsAny(apiKey, "\r\n") {
		return nil, errors.New("Horde requires an account ID and API key")
	}

	client := http.Client{Timeout: 30 * time.Second}
	if httpClient != nil {
		client = *httpClient
	}
	// A redirect could forward the snapshot or credentials outside the selected instance.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		destination: Destination{Instance: u.Scheme + "://" + u.Host, Account: accountID},
		apiKey:      apiKey, http: &client,
	}, nil
}

// RequestRef binds the native ID to one exact submitted request and account.
type RequestRef struct {
	Destination  Destination
	OperationKey string
	BodySHA256   [sha256.Size]byte
	RequestID    string
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Receipt records a new acceptance (202) or a replay (200).
type Receipt struct {
	Ref      RequestRef
	Kudos    float64
	Replayed bool
	Message  string
	Warnings []Warning
}

// Submit sends the exact prepared bytes once. The caller owns replay timing and retention.
func (c *Client) Submit(ctx context.Context, r PreparedRequest) (Receipt, error) {
	if r.body == "" || r.metadata.Destination != c.destination {
		return Receipt{}, ErrCorrelation
	}
	var reply struct {
		ID       string    `json:"id"`
		Kudos    *float64  `json:"kudos"`
		Message  string    `json:"message"`
		Warnings []Warning `json:"warnings"`
	}
	code, err := c.call(ctx, http.MethodPost, chatPath+"/async", r.body, &reply)
	if err != nil {
		return Receipt{}, err
	}
	if !uuidPattern.MatchString(reply.ID) || reply.Kudos == nil || *reply.Kudos < 0 {
		return Receipt{}, fmt.Errorf("%w: malformed submit receipt", ErrProtocol)
	}
	return Receipt{
		Ref: RequestRef{Destination: r.metadata.Destination, OperationKey: r.metadata.OperationKey, BodySHA256: r.metadata.BodySHA256,
			RequestID: strings.ToLower(reply.ID)},
		Kudos: *reply.Kudos, Replayed: code == http.StatusOK, Message: reply.Message, Warnings: reply.Warnings,
	}, nil
}

// TransportError reports a failed exchange without including request data in its text.
type TransportError struct {
	Method string
	cause  error
}

func (e *TransportError) Error() string { return "Horde " + e.Method + " transport failed" }
func (e *TransportError) Unwrap() error { return e.cause }

func (c *Client) call(ctx context.Context, method, path, body string, out any) (int, error) {
	var payload io.Reader
	if body != "" {
		payload = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.destination.Instance+path, payload)
	if err != nil {
		return 0, &TransportError{Method: method, cause: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Client-Agent", clientAgent)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("apikey", c.apiKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, &TransportError{Method: method, cause: err}
	}
	defer resp.Body.Close()

	code := resp.StatusCode
	success := code == http.StatusOK || (method == http.MethodPost && code == http.StatusAccepted)
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if !success {
		return code, readAPIError(method, resp, data)
	}
	if err != nil {
		return code, &TransportError{Method: method, cause: err}
	}
	if len(data) > maxResponseBytes || !validJSONUnicode(data) || json.Unmarshal(data, out) != nil {
		return code, fmt.Errorf("%w: malformed or over-limit %s response", ErrProtocol, method)
	}
	return code, nil
}
