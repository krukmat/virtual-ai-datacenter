// Package horde implements VDC's producer-side AI Horde chat contract.
package horde

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	PatchResultFormat  = "patch_proposal"
	ObservedProvenance = "horde_reported"
)

const proposalFormat = `{
	"type": "json_schema",
	"json_schema": {
		"name": "` + PatchResultFormat + `",
		"strict": true,
		"schema": {
			"type": "object",
			"properties": {"patch": {"type": "string"}, "files": {"type": "array", "items": {"type": "string"}}},
			"required": ["patch", "files"],
			"additionalProperties": false
		}
	}
}`

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewOperationKey returns a random UUID for a new logical attempt.
func NewOperationKey() string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// Message is a text-only chat message from the authorized snapshot.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request holds the model, workers and limits selected by the caller for one attempt.
type Request struct {
	OperationKey        string
	Model               string
	Messages            []Message
	WorkerIDs           []string
	MaxCompletionTokens int
	MaxContextLength    int
	MaxKudos            int
	MaxPatchBytes       int
}

// Destination identifies the instance and submitting account without its API key.
type Destination struct {
	Instance string
	Account  string
}

// PreparedRequest freezes the bytes and result constraints before a submit or replay.
type PreparedRequest struct {
	destination   Destination
	body          string
	digest        [sha256.Size]byte
	operationKey  string
	model         string
	workerIDs     []string
	maxPatchBytes int
	maxTokens     int
	maxKudos      int
}

// Body returns the exact JSON to persist with the attempt before sending it.
func (r PreparedRequest) Body() string { return r.body }

// Context returns an independent copy of the exact native messages and context limit.
func (r PreparedRequest) Context() ([]Message, int) {
	var wire chatRequest
	if json.Unmarshal([]byte(r.body), &wire) != nil {
		return nil, 0
	}
	return wire.Messages, wire.Horde.MaxContextLength
}

// RestorePrepared restores the exact frozen request for this instance and
// account. A body that cannot be reproduced by Prepare is ineligible for replay.
func (c *Client) RestorePrepared(body string, metadata PreparedMetadata) (PreparedRequest, error) {
	if metadata.Destination != c.destination || !metadata.MatchesBody(body) {
		return PreparedRequest{}, ErrCorrelation
	}
	messages, context := (PreparedRequest{body: body}).Context()
	prepared, err := c.Prepare(Request{
		OperationKey: metadata.OperationKey, Model: metadata.Model, Messages: messages,
		WorkerIDs: metadata.WorkerIDs, MaxCompletionTokens: metadata.MaxCompletionTokens,
		MaxContextLength: context, MaxKudos: metadata.MaxKudos, MaxPatchBytes: metadata.MaxPatchBytes,
	})
	if err != nil || prepared.Body() != body {
		return PreparedRequest{}, ErrCorrelation
	}
	return prepared, nil
}

// PreparedMetadata describes frozen request bytes and local response constraints.
type PreparedMetadata struct {
	Destination         Destination
	BodySHA256          [sha256.Size]byte
	OperationKey        string
	Model               string
	WorkerIDs           []string
	MaxPatchBytes       int
	MaxCompletionTokens int
	MaxKudos            int
}

// Metadata returns an independent copy without transport credentials.
func (r PreparedRequest) Metadata() PreparedMetadata {
	return PreparedMetadata{
		Destination: r.destination, BodySHA256: r.digest, OperationKey: r.operationKey,
		Model: r.model, WorkerIDs: slices.Clone(r.workerIDs), MaxPatchBytes: r.maxPatchBytes,
		MaxCompletionTokens: r.maxTokens, MaxKudos: r.maxKudos,
	}
}

// MatchesBody checks the persisted wire bytes and their corresponding metadata.
func (m PreparedMetadata) MatchesBody(body string) bool {
	if m.Destination.Instance == "" || m.Destination.Account == "" || m.MaxPatchBytes <= 0 ||
		m.MaxCompletionTokens < 16 || m.MaxCompletionTokens > 16384 || m.MaxKudos <= 0 ||
		!uuidPattern.MatchString(m.OperationKey) || m.OperationKey != strings.ToLower(m.OperationKey) ||
		m.BodySHA256 != sha256.Sum256([]byte(body)) {
		return false
	}
	var wire chatRequest
	if err := json.Unmarshal([]byte(body), &wire); err != nil {
		return false
	}
	workers, err := normalizeWorkers(wire.Horde.Only)
	return err == nil && slices.Equal(workers, m.WorkerIDs) && slices.Equal(workers, wire.Horde.Only) &&
		strings.TrimSpace(m.Model) != "" && wire.Model == m.Model && wire.Horde.OperationKey == m.OperationKey &&
		wire.MaxCompletionTokens == m.MaxCompletionTokens && wire.Horde.MaxKudos == m.MaxKudos
}

// RequestReference constructs the correlation for a syntactically valid native UUID.
func (m PreparedMetadata) RequestReference(requestID string) (RequestRef, bool) {
	if !uuidPattern.MatchString(requestID) {
		return RequestRef{}, false
	}
	return RequestRef{
		Destination: m.Destination, OperationKey: m.OperationKey, BodySHA256: m.BodySHA256,
		RequestID: strings.ToLower(requestID),
	}, true
}

type chatRequest struct {
	Model               string          `json:"model"`
	Messages            []Message       `json:"messages"`
	MaxCompletionTokens int             `json:"max_completion_tokens"`
	N                   int             `json:"n"`
	ResponseFormat      json.RawMessage `json:"response_format"`
	Horde               chatOptions     `json:"horde"`
}

type chatOptions struct {
	Only             []string `json:"only"`
	Conformance      string   `json:"conformance"`
	ContextFit       string   `json:"context_fit"`
	MaxContextLength int      `json:"max_context_length"`
	MaxKudos         int      `json:"max_kudos"`
	OperationKey     string   `json:"operation_key"`
}

// Prepare validates the supported request shape locally. It performs no network I/O.
func (c *Client) Prepare(r Request) (PreparedRequest, error) {
	if !uuidPattern.MatchString(r.OperationKey) {
		return PreparedRequest{}, errors.New("invalid Horde operation key")
	}
	if strings.TrimSpace(r.Model) == "" || !utf8.ValidString(r.Model) {
		return PreparedRequest{}, errors.New("invalid Horde model")
	}
	if r.MaxCompletionTokens < 16 || r.MaxCompletionTokens > 16384 ||
		r.MaxContextLength <= 0 || r.MaxKudos <= 0 || r.MaxPatchBytes <= 0 {
		return PreparedRequest{}, errors.New("invalid Horde request limits")
	}
	if err := validateMessages(r.Messages); err != nil {
		return PreparedRequest{}, err
	}

	workers, err := normalizeWorkers(r.WorkerIDs)
	if err != nil {
		return PreparedRequest{}, err
	}
	key := strings.ToLower(r.OperationKey)
	body, err := json.Marshal(chatRequest{
		Model: r.Model, Messages: r.Messages, MaxCompletionTokens: r.MaxCompletionTokens, N: 1,
		ResponseFormat: json.RawMessage(proposalFormat),
		Horde: chatOptions{
			Only: workers, Conformance: "strict", ContextFit: "reject",
			MaxContextLength: r.MaxContextLength, MaxKudos: r.MaxKudos, OperationKey: key,
		},
	})
	if err != nil {
		return PreparedRequest{}, err
	}

	return PreparedRequest{
		destination: c.destination, body: string(body), digest: sha256.Sum256(body),
		operationKey: key, model: r.Model, workerIDs: workers, maxPatchBytes: r.MaxPatchBytes,
		maxTokens: r.MaxCompletionTokens, maxKudos: r.MaxKudos,
	}, nil
}

func validateMessages(messages []Message) error {
	if len(messages) == 0 || len(messages) > 1024 {
		return errors.New("invalid Horde message count")
	}
	total := 0
	for _, message := range messages {
		switch message.Role {
		case "system", "developer", "user", "assistant":
		default:
			return errors.New("unsupported role in text-only Horde request")
		}
		if !utf8.ValidString(message.Content) || len(message.Content) > (1<<20)-total {
			return errors.New("invalid UTF-8 or over-limit text in Horde request")
		}
		total += len(message.Content)
	}
	return nil
}

func normalizeWorkers(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, errors.New("Horde requires a worker allowlist")
	}
	workers := make([]string, 0, len(ids))
	for _, id := range ids {
		if !uuidPattern.MatchString(id) {
			return nil, errors.New("invalid worker UUID in Horde allowlist")
		}
		id = strings.ToLower(id)
		if slices.Contains(workers, id) {
			return nil, errors.New("duplicate worker UUID in Horde allowlist")
		}
		workers = append(workers, id)
	}
	return workers, nil
}
