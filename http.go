package isent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Backoff: full jitter over 0.5 s, 1 s, 2 s ... capped at 8 s. A retry-after over 60 s is not waited for.
const (
	backoffBase     = 500 * time.Millisecond
	backoffCap      = 8 * time.Second
	maxRetryAfter   = 60 * time.Second
	idempotencyName = "Idempotency-Key"
)

type requestConfig struct {
	idempotencyKey string
	headers        http.Header
	timeout        time.Duration
	maxRetries     *int
	response       *Response
}

func (c *Client) requestConfig(opts []RequestOption) requestConfig {
	rc := requestConfig{headers: http.Header{}}
	for _, opt := range opts {
		if opt != nil {
			opt.applyRequest(&rc)
		}
	}
	if rc.timeout <= 0 {
		rc.timeout = c.cfg.timeout
	}
	return rc
}

// operation is one API call, as a resource method describes it.
type operation struct {
	method string
	path   string // already escaped
	query  url.Values
	body   any // nil: no body
	// idempotent operations (emails.send, emails.batch, events.send) carry an Idempotency-Key.
	idempotent bool
}

// pathf builds a path from a format whose %s verbs are filled with escaped segments.
func pathf(format string, segments ...string) string {
	args := make([]any, len(segments))
	for i, s := range segments {
		args[i] = escapeSegment(s)
	}
	return fmt.Sprintf(format, args...)
}

// escapeSegment percent-encodes a path segment like JavaScript's encodeURIComponent, but keeps @ and + readable
// (contacts and suppressions by email address).
func escapeSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case 'a' <= ch && ch <= 'z', 'A' <= ch && ch <= 'Z', '0' <= ch && ch <= '9':
			b.WriteByte(ch)
		case strings.IndexByte("-_.!~*'()@+", ch) >= 0:
			b.WriteByte(ch)
		default:
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

func nonBlank(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// do sends an operation, retrying when safe, and decodes a successful answer into out (when out is not nil).
func (c *Client) do(ctx context.Context, op operation, out any, rc requestConfig) error {
	if rc.response != nil {
		*rc.response = Response{}
	}
	if c.cfg.apiKey == "" {
		return &Error{
			Name:    ErrorNameMissingAPIKey,
			Message: "Missing API key. Pass isent.WithAPIKey(...) to isent.NewClient or set the ISENT_API_KEY environment variable.",
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// "." and ".." would reach another endpoint once the URL is normalised ("/emails/.." is "/").
	for _, segment := range strings.Split(op.path, "/")[1:] {
		if segment == "" || segment == "." || segment == ".." {
			return &Error{
				Name:    ErrorNameValidationError,
				Message: fmt.Sprintf("An id in the path %q is empty, \".\" or \"..\": nothing was sent.", op.path),
			}
		}
	}

	var body []byte
	if op.body != nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(op.body); err != nil {
			return &Error{Name: ErrorNameUnknownError, Message: "The request body cannot be encoded as JSON: " + err.Error(), Err: err}
		}
		body = bytes.TrimRight(buf.Bytes(), "\n")
	}

	header := http.Header{}
	if _, binary := out.(*[]byte); binary {
		header.Set("Accept", "application/octet-stream")
	} else {
		header.Set("Accept", "application/json")
	}
	header.Set("User-Agent", "isent-go/"+Version)
	for k, v := range c.cfg.headers {
		header[k] = append([]string(nil), v...)
	}
	for k, v := range rc.headers {
		header[k] = append([]string(nil), v...)
	}
	header.Set("Authorization", "Bearer "+c.cfg.apiKey)
	if body != nil {
		header.Set("Content-Type", "application/json")
	}
	// A blank key counts as none: one is generated, so a retried send always carries a key. The SDK sets the header
	// itself, so a caller's copy is not sent twice. Only the call's own key or header counts: an Idempotency-Key set on
	// the client is overwritten, because one key for every send would make each later send a replay of the first. No
	// other operation gets a key, from the client or the call.
	header.Del(idempotencyName)
	idempotencyKey := ""
	if op.idempotent {
		idempotencyKey = nonBlank(rc.idempotencyKey)
		if idempotencyKey == "" {
			idempotencyKey = nonBlank(rc.headers.Get(idempotencyName))
		}
		if idempotencyKey == "" {
			idempotencyKey = newUUIDv7()
		}
		header.Set(idempotencyName, idempotencyKey)
	}

	target := c.cfg.baseURL + op.path
	if len(op.query) > 0 {
		target += "?" + op.query.Encode()
	}

	retryable := op.method == http.MethodGet || idempotencyKey != ""
	maxRetries := c.cfg.maxRetries
	if rc.maxRetries != nil {
		maxRetries = *rc.maxRetries
	}
	if !retryable {
		maxRetries = 0
	}

	for attempt := 0; ; attempt++ {
		res := c.attempt(ctx, op.method, target, header, body, rc.timeout)
		if rc.response != nil && res.status != 0 {
			*rc.response = Response{StatusCode: res.status, Header: res.header, RequestID: requestID(res.header)}
		}
		var delay time.Duration
		retry := false
		if attempt < maxRetries {
			delay, retry = c.retryDelay(res, attempt)
		}
		if !retry {
			if res.err != nil {
				return res.err
			}
			return decode(res, out)
		}
		if err := c.sleep(ctx, delay); err != nil {
			return contextError(ctx, err)
		}
	}
}

// attemptResult is one HTTP exchange: a response (status != 0), or a failure before one (err set, status 0).
type attemptResult struct {
	status    int
	header    http.Header
	body      []byte
	err       *Error
	retryable bool // a failure that may succeed on retry (network error, attempt timeout)
}

func (c *Client) attempt(ctx context.Context, method, target string, header http.Header, body []byte, timeout time.Duration) attemptResult {
	if err := ctx.Err(); err != nil {
		return attemptResult{err: contextError(ctx, err)}
	}
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(actx, method, target, reader)
	if err != nil {
		return attemptResult{err: &Error{Name: ErrorNameNetworkError, Message: "The request could not be built: " + err.Error(), Err: err}}
	}
	req.Header = header.Clone()

	resp, err := c.cfg.httpClient.Do(req)
	if err != nil {
		return failure(ctx, actx, timeout, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return failure(ctx, actx, timeout, err)
	}
	result := attemptResult{status: resp.StatusCode, header: resp.Header, body: data}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		result.err = apiError(resp, data)
	}
	return result
}

// failure classifies an error before a complete response: the caller's context, the attempt's timeout, or the network.
func failure(ctx, actx context.Context, timeout time.Duration, err error) attemptResult {
	if ctx.Err() != nil {
		return attemptResult{err: contextError(ctx, err)}
	}
	if errors.Is(actx.Err(), context.DeadlineExceeded) {
		return attemptResult{retryable: true, err: &Error{
			Name:    ErrorNameTimeout,
			Message: fmt.Sprintf("No answer within %s.", timeout),
			Err:     err,
		}}
	}
	return attemptResult{retryable: true, err: &Error{
		Name:    ErrorNameNetworkError,
		Message: "The request failed: " + err.Error(),
		Err:     err,
	}}
}

// contextError reports the caller's context ending: aborted when canceled, timeout when its deadline passed.
func contextError(ctx context.Context, cause error) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Name: ErrorNameTimeout, Message: "The context's deadline passed.", Err: errors.Join(ctx.Err(), cause)}
	}
	if ctx.Err() != nil && !errors.Is(cause, ctx.Err()) {
		cause = errors.Join(ctx.Err(), cause)
	}
	return &Error{Name: ErrorNameAborted, Message: "The request was aborted.", Err: cause}
}

// retryDelay says whether to retry after an attempt and how long to wait: network failures and attempt timeouts,
// and 429 or 5xx answers (not 501), honouring retry-after unless it is over 60 s.
func (c *Client) retryDelay(res attemptResult, attempt int) (time.Duration, bool) {
	if res.status == 0 {
		if res.retryable {
			return c.backoff(attempt), true
		}
		return 0, false
	}
	transient := res.status == http.StatusTooManyRequests || (res.status >= 500 && res.status != http.StatusNotImplemented)
	if res.err == nil || !transient {
		return 0, false
	}
	if wait, ok := parseRetryAfter(res.header.Get("Retry-After"), time.Now()); ok {
		if wait > maxRetryAfter {
			return 0, false
		}
		return wait, true
	}
	return c.backoff(attempt), true
}

// backoff is full jitter: a random wait below min(8 s, 0.5 s * 2^attempt).
func (c *Client) backoff(attempt int) time.Duration {
	ceiling := backoffCap
	if attempt < 5 {
		ceiling = min(backoffCap, backoffBase<<attempt)
	}
	return time.Duration(c.jitter(int64(ceiling)))
}

// httpDateLayouts are the three HTTP-date forms of RFC 9110 (IMF-fixdate, RFC 850, asctime), all in GMT. The layouts
// spell GMT out rather than parse it as a zone name, so a date is read as UTC whatever the local time zone.
var httpDateLayouts = []string{
	"Mon, 02 Jan 2006 15:04:05 GMT",
	"Monday, 02-Jan-06 15:04:05 GMT",
	"Mon Jan _2 15:04:05 2006",
}

// parseRetryAfter reads retry-after as seconds (a decimal number) or an HTTP date. Anything else, such as NaN, Inf or
// a hexadecimal number, is not a retry-after: the caller falls back to its backoff.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	decimal := strings.IndexFunc(value, func(r rune) bool { return !strings.ContainsRune("0123456789.+-eE", r) }) < 0
	if seconds, err := strconv.ParseFloat(value, 64); decimal && err == nil {
		if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return 0, false
		}
		if seconds < 0 {
			return 0, true
		}
		if seconds > float64(time.Hour*24*365/time.Second) {
			return time.Hour * 24 * 365, true
		}
		return time.Duration(seconds * float64(time.Second)), true
	}
	for _, layout := range httpDateLayouts {
		if date, err := time.Parse(layout, value); err == nil {
			return max(0, date.Sub(now)), true
		}
	}
	return 0, false
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// apiError builds the error of a non-2xx answer: the body's name and message, the HTTP status as status code.
func apiError(resp *http.Response, body []byte) *Error {
	var shaped struct {
		Name    *string `json:"name"`
		Message *string `json:"message"`
	}
	e := &Error{StatusCode: resp.StatusCode, Header: resp.Header, RequestID: requestID(resp.Header)}
	// statusCode is the HTTP status: the body's copy of it is not trusted (mocks and proxies get it wrong).
	if json.Unmarshal(body, &shaped) == nil && shaped.Name != nil && shaped.Message != nil {
		e.Name = ErrorName(*shaped.Name)
		e.Message = *shaped.Message
		return e
	}
	e.Name = ErrorNameUnknownError
	text := strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)))
	if text != "" {
		text = " " + text
	}
	e.Message = fmt.Sprintf("The API answered %d%s without an error body.", resp.StatusCode, text)
	return e
}

// decode parses a successful answer into out.
func decode(res attemptResult, out any) error {
	// Attachment downloads may contain arbitrary bytes, including whitespace and invalid UTF-8.
	if data, ok := out.(*[]byte); ok {
		*data = res.body
		return nil
	}
	if out == nil || len(bytes.TrimSpace(res.body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(res.body, out); err != nil {
		var syntax *json.SyntaxError
		message := "The API answered with a body that is not JSON."
		if !errors.As(err, &syntax) {
			message = "The API answered with JSON the SDK cannot read: " + err.Error()
		}
		return &Error{
			Name:       ErrorNameUnknownError,
			Message:    message,
			StatusCode: res.status,
			RequestID:  requestID(res.header),
			Header:     res.header,
			Err:        err,
		}
	}
	return nil
}

// call runs an operation and returns its decoded answer.
func call[T any](ctx context.Context, c *Client, op operation, opts []RequestOption) (*T, error) {
	if c == nil || c.cfg == nil {
		return nil, errNoClient()
	}
	out := new(T)
	if err := c.do(ctx, op, out, c.requestConfig(opts)); err != nil {
		return nil, err
	}
	return out, nil
}
