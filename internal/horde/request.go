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

const proposalFormat = `{
	"type": "json_schema",
	"json_schema": {
		"name": "patch_proposal",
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
}

// Body returns the exact JSON to persist with the attempt before sending it.
func (r PreparedRequest) Body() string { return r.body }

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
