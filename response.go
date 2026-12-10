package isent

import (
	"net/http"
	"strconv"
	"strings"
)

// Response describes the HTTP response of a call. Pass WithResponse(&resp) to a method to get it, for the rate limit
// headers or the idempotent-replayed flag; it describes the last attempt, also when the call fails.
type Response struct {
	// StatusCode is the HTTP status; 0 when no response arrived.
	StatusCode int
	// Header holds the response headers.
	Header http.Header
	// RequestID is the platform request id (x-request-id, else x-vercel-id), when there is one.
	RequestID string
}

// IdempotentReplayed reports whether the API answered a send with the stored response of an earlier request with the
// same Idempotency-Key (the idempotent-replayed header), instead of sending again.
func (r *Response) IdempotentReplayed() bool {
	return strings.EqualFold(r.Header.Get("Idempotent-Replayed"), "true")
}

// RateLimit is the rate limit state from the ratelimit-* headers. A field is -1 when its header is absent.
type RateLimit struct {
	// Limit is the number of requests allowed in the window.
	Limit int
	// Remaining is the number of requests left in the window.
	Remaining int
	// Reset is the number of seconds until the window resets.
	Reset int
}

// RateLimit reads the ratelimit-limit, ratelimit-remaining and ratelimit-reset headers.
func (r *Response) RateLimit() RateLimit {
	return RateLimit{
		Limit:     headerInt(r.Header, "Ratelimit-Limit"),
		Remaining: headerInt(r.Header, "Ratelimit-Remaining"),
		Reset:     headerInt(r.Header, "Ratelimit-Reset"),
	}
}

func headerInt(h http.Header, name string) int {
	n, err := strconv.Atoi(strings.TrimSpace(h.Get(name)))
	if err != nil {
		return -1
	}
	return n
}
