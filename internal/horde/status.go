package horde

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

var (
	ErrContextAdjusted   = errors.New("Horde adjusted the qualified request")
	ErrFaulted           = errors.New("Horde request faulted")
	ErrInvalidGeneration = errors.New("Horde returned no usable generation")
)

type ContextAdjustment struct {
	From            int    `json:"from"`
	To              int    `json:"to"`
	Reason          string `json:"reason"`
	DroppedMessages int    `json:"dropped_messages"`
}

// Candidate carries an eligible generation's identity and its untrusted patch.
type Candidate struct {
	WorkerID     string
	Model        string
	NativeState  string
	FinishReason string
	Proposal     contracts.PatchProposal
}

// Status reports native observations. Only Status calls can attach a candidate.
type Status struct {
	Ref                RequestRef
	Done               bool
	Faulted            bool
	IsPossible         bool
	Waiting            int
	Processing         int
	QueuePosition      int
	WaitTimeSeconds    int
	GenerationCount    int
	Kudos              float64
	FaultCode          string
	ContextAdjustments []ContextAdjustment
	Candidate          *Candidate
}

type statusReply struct {
	Done               *bool              `json:"done"`
	Faulted            *bool              `json:"faulted"`
	IsPossible         *bool              `json:"is_possible"`
	Waiting            int                `json:"waiting"`
	Processing         int                `json:"processing"`
	QueuePosition      int                `json:"queue_position"`
	WaitTimeSeconds    int                `json:"wait_time"`
	Kudos              float64            `json:"kudos"`
	FaultCode          string             `json:"fault_rc"`
	ContextAdjustments json.RawMessage    `json:"context_adjustments"`
	Generations        []nativeGeneration `json:"generations"`
}

type nativeGeneration struct {
	State        string          `json:"state"`
	FinishReason string          `json:"finish_reason"`
	WorkerID     string          `json:"worker_id"`
	Model        string          `json:"model"`
	Message      json.RawMessage `json:"message"`
}

// Status reads a known request once. If a valid snapshot reports an adjustment
// or a failed result, Status returns the snapshot alongside the error.
func (c *Client) Status(ctx context.Context, r PreparedRequest, ref RequestRef) (Status, error) {
	if r.body == "" || ref.Destination != r.metadata.Destination ||
		ref.OperationKey != r.metadata.OperationKey || ref.BodySHA256 != r.metadata.BodySHA256 {
		return Status{}, ErrCorrelation
	}
	status, generations, err := c.readStatus(ctx, http.MethodGet, ref)
	if err != nil {
		return Status{}, err
	}
	switch {
	case len(status.ContextAdjustments) != 0:
		return status, ErrContextAdjusted
	case status.Faulted:
		return status, ErrFaulted
	case !status.Done:
		return status, nil
	case len(generations) != 1:
		return status, ErrInvalidGeneration
	}

	candidate, err := generations[0].candidate(r)
	status.Candidate = candidate
	return status, err
}

// Cancel requests cancellation and returns the status snapshot from before it.
func (c *Client) Cancel(ctx context.Context, ref RequestRef) (Status, error) {
	status, _, err := c.readStatus(ctx, http.MethodDelete, ref)
	return status, err
}

func (c *Client) readStatus(ctx context.Context, method string, ref RequestRef) (Status, []nativeGeneration, error) {
	if ref.Destination != c.destination || !uuidPattern.MatchString(ref.RequestID) ||
		!uuidPattern.MatchString(ref.OperationKey) || ref.BodySHA256 == ([32]byte{}) {
		return Status{}, nil, ErrCorrelation
	}

	var reply statusReply
	_, err := c.call(ctx, method, chatPath+"/status/"+ref.RequestID, "", &reply)
	if err != nil {
		return Status{}, nil, err
	}
	var adjustments []ContextAdjustment
	if reply.Done == nil || reply.Faulted == nil || reply.IsPossible == nil || reply.Generations == nil ||
		json.Unmarshal(reply.ContextAdjustments, &adjustments) != nil {
		return Status{}, nil, fmt.Errorf("%w: malformed status snapshot", ErrProtocol)
	}
	return Status{
		Ref: ref, Done: *reply.Done, Faulted: *reply.Faulted, IsPossible: *reply.IsPossible,
		Waiting: reply.Waiting, Processing: reply.Processing, QueuePosition: reply.QueuePosition,
		WaitTimeSeconds: reply.WaitTimeSeconds, Kudos: reply.Kudos, FaultCode: reply.FaultCode,
		ContextAdjustments: adjustments, GenerationCount: len(reply.Generations),
	}, reply.Generations, nil
}

func (g nativeGeneration) candidate(r PreparedRequest) (*Candidate, error) {
	if g.State != "ok" || g.FinishReason != "stop" {
		return nil, ErrInvalidGeneration
	}
	worker := strings.ToLower(g.WorkerID)
	if !r.metadata.Authorizes(worker, g.Model) {
		return nil, ErrCorrelation
	}
	var message struct {
		Role      string            `json:"role"`
		Content   *string           `json:"content"`
		ToolCalls []json.RawMessage `json:"tool_calls"`
	}
	if json.Unmarshal(g.Message, &message) != nil || message.Role != "assistant" ||
		message.Content == nil || len(message.ToolCalls) != 0 {
		return nil, ErrInvalidGeneration
	}
	proposal, err := decodePatchProposal(*message.Content, r.metadata.MaxPatchBytes)
	if err != nil {
		return nil, err
	}
	return &Candidate{WorkerID: worker, Model: g.Model, NativeState: g.State, FinishReason: g.FinishReason, Proposal: proposal}, nil
}
