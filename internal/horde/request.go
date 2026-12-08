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
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	PatchResultFormat  = "patch_proposal"
	ObservedProvenance = "horde_reported"
)

const JSONSchemaNonStrict = "json_schema_non_strict"

func proposalFormat(strict bool) json.RawMessage {
	return json.RawMessage(`{"type":"json_schema","json_schema":{"name":"` + PatchResultFormat +
		`","strict":` + strconv.FormatBool(strict) + `,"schema":{"type":"object",` +
		`"properties":{"patch":{"type":"string"},"files":{"type":"array","items":{"type":"string"}}},` +
		`"required":["patch","files"],"additionalProperties":false}}}`)
}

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

// WorkerModel identifies a declared and authorized combination within an attempt.
type WorkerModel struct {
	WorkerID string
	Model    string
}

// Request holds the alternatives, workers and limits authorized for one attempt.
type Request struct {
	OperationKey        string
	Model               string
	Models              []string
	WorkerModels        []WorkerModel
	Messages            []Message
	WorkerIDs           []string
	MaxCompletionTokens int
	MaxContextLength    int
	MaxKudos            int
	MaxPatchBytes       int
}

// MaxModelKudos returns the conservative quote for a list of alternatives.
// Each model needs a positive quote for the same request limits.
func MaxModelKudos(models []string, quotes map[string]int) (int, bool) {
	maximum := 0
	for _, model := range models {
		quote := quotes[model]
		if quote <= 0 {
			return 0, false
		}
		maximum = max(maximum, quote)
	}
	return maximum, maximum > 0
}

// Destination identifies the instance and submitting account without its API key.
type Destination struct {
	Instance string
	Account  string
}

// PreparedRequest freezes the bytes and result constraints before a submit or replay.
type PreparedRequest struct {
	body     string
	metadata PreparedMetadata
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
		Models: metadata.Models, WorkerModels: metadata.WorkerModels,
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
	Models              []string      `json:",omitempty"`
	WorkerModels        []WorkerModel `json:",omitempty"`
	ResponseMode        string        `json:",omitempty"`
	WorkerIDs           []string
	MaxPatchBytes       int
	MaxCompletionTokens int
	MaxKudos            int
}

// Metadata returns an independent copy without transport credentials.
func (r PreparedRequest) Metadata() PreparedMetadata {
	metadata := r.metadata
	metadata.WorkerIDs = slices.Clone(metadata.WorkerIDs)
	metadata.Models = slices.Clone(metadata.Models)
	metadata.WorkerModels = slices.Clone(metadata.WorkerModels)
	return metadata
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
		validSelection(m.Model, m.Models, workers, m.WorkerModels) &&
		m.ResponseMode == responseMode(m.Models) && string(wire.ResponseFormat) == string(proposalFormat(m.ResponseMode == "")) &&
		wire.Model == m.Model && slices.Equal(wire.Models, m.Models) && wire.Horde.OperationKey == m.OperationKey &&
		wire.Horde.Conformance == "strict" && wire.Horde.ContextFit == "reject" && wire.Horde.MaxContextLength > 0 && wire.N == 1 &&
		wire.MaxCompletionTokens == m.MaxCompletionTokens && wire.Horde.MaxKudos == m.MaxKudos
}

// Authorizes checks a reported pair against this attempt's frozen perimeter.
func (m PreparedMetadata) Authorizes(worker, model string) bool {
	if len(m.Models) == 0 {
		return model == m.Model && slices.Contains(m.WorkerIDs, worker)
	}
	return slices.Contains(m.WorkerModels, WorkerModel{WorkerID: worker, Model: model})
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
	Model               string          `json:"model,omitempty"`
	Models              []string        `json:"models,omitempty"`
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
	models := slices.Clone(r.Models)
	pairs := slices.Clone(r.WorkerModels)
	slices.Sort(models)
	if !validSelection(r.Model, models, workers, pairs) {
		return PreparedRequest{}, errors.New("invalid Horde model selection or worker/model pairs")
	}
	mode := responseMode(models)
	key := strings.ToLower(r.OperationKey)
	body, err := json.Marshal(chatRequest{
		Model: r.Model, Models: models, Messages: r.Messages, MaxCompletionTokens: r.MaxCompletionTokens, N: 1,
		ResponseFormat: proposalFormat(mode == ""),
		Horde: chatOptions{
			Only: workers, Conformance: "strict", ContextFit: "reject",
			MaxContextLength: r.MaxContextLength, MaxKudos: r.MaxKudos, OperationKey: key,
		},
	})
	if err != nil {
		return PreparedRequest{}, err
	}

	return PreparedRequest{body: string(body), metadata: PreparedMetadata{
		Destination: c.destination, BodySHA256: sha256.Sum256(body), OperationKey: key,
		Model: r.Model, Models: models, WorkerModels: pairs, ResponseMode: mode, WorkerIDs: workers,
		MaxPatchBytes: r.MaxPatchBytes, MaxCompletionTokens: r.MaxCompletionTokens, MaxKudos: r.MaxKudos,
	}}, nil
}

func responseMode(models []string) string {
	if len(models) != 0 {
		return JSONSchemaNonStrict
	}
	return ""
}

func validSelection(model string, models, workers []string, pairs []WorkerModel) bool {
	if len(models) == 0 {
		return strings.TrimSpace(model) != "" && utf8.ValidString(model) && len(pairs) == 0
	}
	if model != "" || len(models) > 5 || !slices.IsSorted(models) {
		return false
	}
	for i, name := range models {
		if name == "" || name != strings.TrimSpace(name) || !utf8.ValidString(name) || (i > 0 && name == models[i-1]) {
			return false
		}
	}
	coveredWorkers := make(map[string]bool, len(workers))
	coveredModels := make(map[string]bool, len(models))
	seen := make(map[WorkerModel]bool, len(pairs))
	for _, pair := range pairs {
		if !slices.Contains(workers, pair.WorkerID) || !slices.Contains(models, pair.Model) || seen[pair] {
			return false
		}
		seen[pair] = true
		coveredWorkers[pair.WorkerID] = true
		coveredModels[pair.Model] = true
	}
	return len(coveredWorkers) == len(workers) && len(coveredModels) == len(models)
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
