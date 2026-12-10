package webhooks

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
)

// DefaultMaxBodyBytes is the largest request body Middleware and Handler read.
const DefaultMaxBodyBytes = 5 << 20

type contextKey struct{}

// EventFromContext returns the event Middleware verified for this request.
func EventFromContext(ctx context.Context) (Event, bool) {
	event, ok := ctx.Value(contextKey{}).(Event)
	return event, ok
}

// Middleware verifies every request before next sees it. A request that does not verify gets 400 Bad Request (405
// for a method other than POST, 413 for a body over the limit) and never reaches next; a verified one reaches next
// with its event in the context (EventFromContext) and its body readable again.
//
//	verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
//	mux.Handle("POST /webhooks/isent", verifier.Middleware(handler))
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event, body, ok := v.verifyRequest(w, r)
		if !ok {
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), contextKey{}, event))
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// HandlerFunc handles a verified webhook event.
type HandlerFunc func(w http.ResponseWriter, r *http.Request, event Event)

// Handler returns an http.Handler that verifies each request like Middleware and calls fn with its event. When fn
// writes nothing, the answer is 200 OK.
//
//	mux.Handle("POST /webhooks/isent", verifier.Handler(func(w http.ResponseWriter, r *http.Request, event webhooks.Event) {
//		switch e := event.(type) {
//		case *webhooks.EmailBouncedEvent:
//			log.Printf("bounced: %v", e.Data.To)
//		}
//	}))
func (v *Verifier) Handler(fn HandlerFunc) http.Handler {
	return v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event, _ := EventFromContext(r.Context())
		fn(w, r, event)
	}))
}

func (v *Verifier) verifyRequest(w http.ResponseWriter, r *http.Request) (Event, []byte, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "webhooks are POST requests", http.StatusMethodNotAllowed)
		return nil, nil, false
	}
	limit := int64(DefaultMaxBodyBytes)
	if v != nil && v.maxBody > 0 {
		limit = v.maxBody
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "the webhook body is too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "the webhook body could not be read", http.StatusBadRequest)
		}
		return nil, nil, false
	}
	event, err := v.Verify(body, r.Header)
	if err != nil {
		var verr *VerificationError
		reason := "invalid webhook"
		if errors.As(err, &verr) {
			reason = string(verr.Reason)
		}
		http.Error(w, reason, http.StatusBadRequest)
		return nil, nil, false
	}
	if ids := values(r.Header, "Webhook-Id"); len(ids) == 1 {
		for k := range r.Header {
			if strings.EqualFold(k, "Webhook-Id") {
				delete(r.Header, k)
			}
		}
		r.Header.Set("Webhook-Id", ids[0])
	}
	if ts := values(r.Header, "Webhook-Timestamp"); len(ts) == 1 {
		for k := range r.Header {
			if strings.EqualFold(k, "Webhook-Timestamp") {
				delete(r.Header, k)
			}
		}
		r.Header.Set("Webhook-Timestamp", ts[0])
	}
	return event, body, true
}
