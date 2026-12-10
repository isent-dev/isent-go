package isent

import (
	"fmt"
	"net/http"
)

// ErrorName is a stable error code: one of the API's names (the ApiError enum in the OpenAPI document) or one the
// SDK sets for failures that never got an API answer. Branch on it, not on the message. A name the API adds later
// is kept as it is.
type ErrorName string

// The names the API answers with.
const (
	ErrorNameValidationError              ErrorName = "validation_error"
	ErrorNameMissingAPIKey                ErrorName = "missing_api_key"
	ErrorNameInvalidAPIKey                ErrorName = "invalid_api_key"
	ErrorNameRestrictedAPIKey             ErrorName = "restricted_api_key"
	ErrorNameForbidden                    ErrorName = "forbidden"
	ErrorNameNotFound                     ErrorName = "not_found"
	ErrorNameConflict                     ErrorName = "conflict"
	ErrorNameRateLimitExceeded            ErrorName = "rate_limit_exceeded"
	ErrorNameDailyQuotaExceeded           ErrorName = "daily_quota_exceeded"
	ErrorNameMonthlyQuotaExceeded         ErrorName = "monthly_quota_exceeded"
	ErrorNamePlanLimitReached             ErrorName = "plan_limit_reached"
	ErrorNameSendingRestricted            ErrorName = "sending_restricted"
	ErrorNameDailyLimitReached            ErrorName = "daily_limit_reached"
	ErrorNameEmailNotVerified             ErrorName = "email_not_verified"
	ErrorNameSendingPaused                ErrorName = "sending_paused"
	ErrorNameInvalidFromAddress           ErrorName = "invalid_from_address"
	ErrorNameInvalidAttachment            ErrorName = "invalid_attachment"
	ErrorNameInvalidScheduledAt           ErrorName = "invalid_scheduled_at"
	ErrorNameInvalidIdempotencyKey        ErrorName = "invalid_idempotency_key"
	ErrorNameInvalidIdempotentRequest     ErrorName = "invalid_idempotent_request"
	ErrorNameConcurrentIdempotentRequests ErrorName = "concurrent_idempotent_requests"
	ErrorNameInvalidSignature             ErrorName = "invalid_signature"
	ErrorNameNotImplemented               ErrorName = "not_implemented"
	ErrorNameInternalServerError          ErrorName = "internal_server_error"
)

// The names the SDK sets itself. ErrorNameMissingAPIKey and ErrorNameInvalidAttachment are also set by the SDK, before
// any request: for a client without a key, and for an attachment it cannot read.
const (
	// ErrorNameNetworkError: the request could not be sent or the connection dropped.
	ErrorNameNetworkError ErrorName = "network_error"
	// ErrorNameTimeout: no complete answer within the timeout (WithTimeout), or the context's deadline passed.
	ErrorNameTimeout ErrorName = "timeout"
	// ErrorNameAborted: the context was canceled.
	ErrorNameAborted ErrorName = "aborted"
	// ErrorNameUnknownError: the API answered with something that is not the usual JSON.
	ErrorNameUnknownError ErrorName = "unknown_error"
)

// Error is every failure the SDK returns, from the API or from the client. Get it with errors.As:
//
//	var apiErr *isent.Error
//	if errors.As(err, &apiErr) && apiErr.Name == isent.ErrorNameRateLimitExceeded { ... }
type Error struct {
	// Name is the stable error code.
	Name ErrorName
	// Message says what went wrong, for people.
	Message string
	// StatusCode is the HTTP status; 0 when no response arrived.
	StatusCode int
	// RequestID is the platform request id (x-request-id, else x-vercel-id), when there is one.
	RequestID string
	// Header holds the error response's headers (retry-after, ratelimit-*); nil when no response arrived.
	Header http.Header
	// Err is the underlying cause (a network or context error), when there is one.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("isent: %s (%d): %s", e.Name, e.StatusCode, e.Message)
	}
	return fmt.Sprintf("isent: %s: %s", e.Name, e.Message)
}

// Unwrap returns the cause, so errors.Is(err, context.Canceled) and the like work.
func (e *Error) Unwrap() error { return e.Err }

func requestID(h http.Header) string {
	if id := h.Get("X-Request-Id"); id != "" {
		return id
	}
	return h.Get("X-Vercel-Id")
}
