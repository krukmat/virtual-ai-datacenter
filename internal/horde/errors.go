package horde

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
)

// ErrorKind describes a native or HTTP refusal. Replay decisions also depend on
// the operation, attempt expiry and whether the original send was uncertain.
type ErrorKind string

const (
	OperationConflict ErrorKind = "operation_conflict"
	RequestNotFound   ErrorKind = "request_not_found"
	UnknownModel      ErrorKind = "unknown_model"
	NoEligibleWorker  ErrorKind = "no_eligible_worker"
	CostRefused       ErrorKind = "cost_refused"
	Unauthorized      ErrorKind = "unauthorized"
	RateLimited       ErrorKind = "rate_limited"
	Unavailable       ErrorKind = "unavailable"
	Rejected          ErrorKind = "rejected"
)

// APIError carries the native return code and Retry-After header when present.
// The native message can contain submitted data and is intentionally omitted.
type APIError struct {
	Method     string
	StatusCode int
	Code       string
	RetryAfter string
	Kind       ErrorKind
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Horde %s failed: HTTP %d (%s)", e.Method, e.StatusCode, e.Kind)
}

var returnCodePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,80}$`)

func readAPIError(method string, resp *http.Response, data []byte) *APIError {
	var reply struct {
		Code string `json:"rc"`
	}
	if len(data) > maxResponseBytes || json.Unmarshal(data, &reply) != nil || !returnCodePattern.MatchString(reply.Code) {
		reply.Code = ""
	}
	return &APIError{
		Method: method, StatusCode: resp.StatusCode, Code: reply.Code,
		RetryAfter: resp.Header.Get("Retry-After"), Kind: classifyError(method, resp.StatusCode, reply.Code),
	}
}

func classifyError(method string, status int, code string) ErrorKind {
	switch {
	case status == http.StatusBadRequest && code == "OperationKeyConflict":
		return OperationConflict
	case status == http.StatusNotFound && method != http.MethodPost:
		return RequestNotFound
	case status == http.StatusNotFound && code == "UnknownChatModel":
		return UnknownModel
	case status == http.StatusForbidden && code == "NoEligibleWorker":
		return NoEligibleWorker
	case (status == http.StatusBadRequest && code == "ChatKudosCapExceeded") ||
		(status == http.StatusForbidden && code == "KudosUpfront"):
		return CostRefused
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return Unauthorized
	case status == http.StatusTooManyRequests:
		return RateLimited
	case status == http.StatusRequestTimeout || status >= 500:
		return Unavailable
	default:
		return Rejected
	}
}
