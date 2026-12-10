// Package webhooks verifies isent webhook requests (Standard Webhooks) and decodes their events.
//
//	verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
//	event, err := verifier.Verify(body, r.Header)
//
// Verify checks the webhook-id, webhook-timestamp and webhook-signature headers: an HMAC-SHA256 of
// "<id>.<timestamp>.<body>" keyed with the secret, compared in constant time, with a timestamp at most five minutes
// from now. Middleware does the same for an http.Handler.
package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// DefaultTolerance is how far the webhook-timestamp may be from now, either way.
const DefaultTolerance = 5 * time.Minute

// Reason says why a webhook did not verify.
type Reason string

// The reasons.
const (
	// ReasonMissingHeaders: webhook-id, webhook-timestamp or webhook-signature is missing.
	ReasonMissingHeaders Reason = "missing_headers"
	// ReasonInvalidTimestamp: webhook-timestamp is not Unix seconds.
	ReasonInvalidTimestamp Reason = "invalid_timestamp"
	// ReasonTimestampTooOld: the timestamp is older than the tolerance.
	ReasonTimestampTooOld Reason = "timestamp_too_old"
	// ReasonTimestampTooNew: the timestamp is further in the future than the tolerance.
	ReasonTimestampTooNew Reason = "timestamp_too_new"
	// ReasonInvalidSecret: the secret is not a whsec_ secret.
	ReasonInvalidSecret Reason = "invalid_secret"
	// ReasonInvalidSignature: no v1 signature matches the payload.
	ReasonInvalidSignature Reason = "invalid_signature"
	// ReasonInvalidPayload: the payload is not a JSON event.
	ReasonInvalidPayload Reason = "invalid_payload"
)

// VerificationError is the error of a webhook that did not verify. Get it with errors.As and branch on Reason.
type VerificationError struct {
	Reason  Reason
	Message string
	// Err is the underlying cause, when there is one.
	Err error
}

// Error implements the error interface.
func (e *VerificationError) Error() string {
	return fmt.Sprintf("webhooks: %s: %s", e.Reason, e.Message)
}

// Unwrap returns the cause.
func (e *VerificationError) Unwrap() error { return e.Err }

func fail(reason Reason, format string, args ...any) *VerificationError {
	return &VerificationError{Reason: reason, Message: fmt.Sprintf(format, args...)}
}

// Option configures a Verifier.
type Option func(*Verifier)

// WithTolerance sets how far the webhook-timestamp may be from now, either way (default 5 minutes).
func WithTolerance(d time.Duration) Option {
	return func(v *Verifier) {
		if d >= 0 {
			v.tolerance = d
		}
	}
}

// WithClock sets the clock the timestamp is checked against (default time.Now), for tests.
func WithClock(now func() time.Time) Option {
	return func(v *Verifier) {
		if now != nil {
			v.now = now
		}
	}
}

// WithMaxBodyBytes sets the largest body Middleware and Handler read (default 5 MiB).
func WithMaxBodyBytes(n int64) Option {
	return func(v *Verifier) { v.maxBody = n }
}

// Verifier verifies webhook requests signed with one secret. It is safe for concurrent use. Make one with
// NewVerifier: a zero-value Verifier has no secret, and every request fails with ReasonInvalidSecret.
type Verifier struct {
	key       []byte
	tolerance time.Duration
	now       func() time.Time
	maxBody   int64
}

// Format prints the verifier without its key, for every verb (%v, %+v, %#v, %s ...).
func (v Verifier) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "webhooks.Verifier{Key: [redacted], Tolerance: %s}", v.tolerance)
}

// String returns the verifier without its key.
func (v Verifier) String() string { return fmt.Sprint(v) }

// GoString returns the verifier without its key.
func (v Verifier) GoString() string { return fmt.Sprintf("%#v", v) }

// NewVerifier returns a Verifier for an endpoint's signing secret (whsec_...). It fails with ReasonInvalidSecret when
// the part after whsec_ is not base64.
func NewVerifier(secret string, opts ...Option) (*Verifier, error) {
	key, err := secretKey(secret)
	if err != nil {
		return nil, err
	}
	v := &Verifier{key: key, tolerance: DefaultTolerance, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(v)
		}
	}
	return v, nil
}

func secretKey(secret string) ([]byte, error) {
	raw := strings.TrimPrefix(strings.TrimSpace(secret), "whsec_")
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) == 0 {
		return nil, &VerificationError{
			Reason:  ReasonInvalidSecret,
			Message: "The signing secret is not a whsec_ secret (base64 after the prefix).",
			Err:     err,
		}
	}
	return key, nil
}

// Verify verifies a webhook request and returns its event. payload is the raw request body, exactly as received: do
// not decode and re-encode it. It returns a *VerificationError when the headers are missing, the timestamp is outside
// the tolerance, no v1 signature matches, or the payload is not an event.
func (v *Verifier) Verify(payload []byte, header http.Header) (Event, error) {
	if v == nil || len(v.key) == 0 {
		// A zero-value Verifier has no key: an empty HMAC key would accept signatures anyone can make.
		return nil, fail(ReasonInvalidSecret, "The Verifier has no signing secret: make it with webhooks.NewVerifier(secret).")
	}
	ids := values(header, "Webhook-Id")
	timestamps := values(header, "Webhook-Timestamp")
	signature := strings.Join(values(header, "Webhook-Signature"), " ")
	if len(ids) == 0 || len(timestamps) == 0 || strings.TrimSpace(signature) == "" {
		return nil, fail(ReasonMissingHeaders, "webhook-id, webhook-timestamp and webhook-signature are required.")
	}
	if len(ids) > 1 {
		return nil, fail(ReasonInvalidSignature, "webhook-id must not appear more than once.")
	}
	if len(timestamps) > 1 {
		return nil, fail(ReasonInvalidTimestamp, "webhook-timestamp must not appear more than once.")
	}
	id := ids[0]
	timestamp := timestamps[0]
	if id == "" || timestamp == "" {
		return nil, fail(ReasonMissingHeaders, "webhook-id, webhook-timestamp and webhook-signature are required.")
	}
	if strings.IndexFunc(id, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) >= 0 {
		return nil, fail(ReasonInvalidSignature, "webhook-id must not appear more than once.")
	}
	seconds, err := parseTimestamp(timestamp)
	if err != nil {
		return nil, fail(ReasonInvalidTimestamp, "webhook-timestamp is not Unix seconds.")
	}
	now := v.now
	if now == nil {
		now = time.Now
	}
	age := now().Unix() - seconds
	tolerance := int64(v.tolerance / time.Second)
	if age > tolerance {
		return nil, fail(ReasonTimestampTooOld, "The webhook is %d s old; the tolerance is %d s.", age, tolerance)
	}
	if -age > tolerance {
		return nil, fail(ReasonTimestampTooNew, "The webhook is %d s in the future; the tolerance is %d s.", -age, tolerance)
	}

	expected := sign(v.key, id, timestamp, payload)
	matched := false
	for _, entry := range splitSignatureEntries(signature) {
		version, value, ok := strings.Cut(entry, ",")
		if !ok || version != "v1" || value == "" {
			continue
		}
		candidate, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			continue
		}
		if hmac.Equal(candidate, expected) {
			matched = true
		}
	}
	if !matched {
		return nil, fail(ReasonInvalidSignature, "No v1 signature in webhook-signature matches the payload.")
	}

	event, err := ParseEvent(payload)
	if err != nil {
		return nil, &VerificationError{Reason: ReasonInvalidPayload, Message: "The payload is not an event: " + err.Error(), Err: err}
	}
	return event, nil
}

// Verify verifies a webhook request with secret and returns its event; see Verifier.Verify. Make a Verifier with
// NewVerifier to check many requests with one secret.
func Verify(payload []byte, header http.Header, secret string, opts ...Option) (Event, error) {
	v, err := NewVerifier(secret, opts...)
	if err != nil {
		return nil, err
	}
	return v.Verify(payload, header)
}

func hasNextSignatureScheme(rest string) bool {
	trimmed := strings.TrimLeft(rest, " \t")
	n := 0
	for n < len(trimmed) {
		b := trimmed[n]
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') {
			n++
		} else {
			break
		}
	}
	return n > 0 && n < len(trimmed) && trimmed[n] == ','
}

func splitSignatureEntries(signature string) []string {
	var entries []string
	i := 0
	for i < len(signature) {
		for i < len(signature) && (signature[i] == ' ' || signature[i] == '\t' || signature[i] == '\r' || signature[i] == '\n' || signature[i] == ',') {
			i++
		}
		if i >= len(signature) {
			break
		}
		start := i
		sawSchemeComma := false
		for i < len(signature) {
			b := signature[i]
			if b == ' ' || b == '\t' || b == '\r' || b == '\n' {
				break
			}
			if b == ',' {
				if !sawSchemeComma {
					sawSchemeComma = true
					i++
					continue
				}
				if hasNextSignatureScheme(signature[i+1:]) {
					break
				}
			}
			i++
		}
		if i > start {
			entries = append(entries, signature[start:i])
		}
		if i < len(signature) && signature[i] == ',' {
			i++
		}
	}
	return entries
}

// Sign returns the webhook-signature value (v1,<base64>) for a payload: for your tests, or to sign events you forward.
func Sign(id string, timestamp time.Time, payload []byte, secret string) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	return "v1," + base64.StdEncoding.EncodeToString(sign(key, id, strconv.FormatInt(timestamp.Unix(), 10), payload)), nil
}

// SignedHeader returns the three webhook headers for a payload, signed with secret: for tests of your handler.
func SignedHeader(id string, timestamp time.Time, payload []byte, secret string) (http.Header, error) {
	signature, err := Sign(id, timestamp, payload, secret)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("Webhook-Id", id)
	h.Set("Webhook-Timestamp", strconv.FormatInt(timestamp.Unix(), 10))
	h.Set("Webhook-Signature", signature)
	return h, nil
}

func sign(key []byte, id, timestamp string, payload []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id))
	mac.Write([]byte{'.'})
	mac.Write([]byte(timestamp))
	mac.Write([]byte{'.'})
	mac.Write(payload)
	return mac.Sum(nil)
}

// values returns all values for a header across every case variant in h, including hand-built non-canonical maps.
func values(h http.Header, name string) []string {
	var out []string
	for key, v := range h {
		if strings.EqualFold(key, name) {
			out = append(out, v...)
		}
	}
	return out
}

// parseTimestamp reads Unix seconds: digits only.
func parseTimestamp(s string) (int64, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, strconv.ErrSyntax
		}
	}
	return strconv.ParseInt(s, 10, 64)
}
