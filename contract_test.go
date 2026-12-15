package isent_test

// The shared contract scenarios (tests/contract/scenarios.json), run against a Prism mock of the OpenAPI document:
//
//	./tests/contract/prism/node_modules/.bin/prism mock -h 127.0.0.1 -p 4010 openapi/isent.openapi.json &
//	ISENT_CONTRACT_URL=http://127.0.0.1:4010 go test -run TestContract ./...
//
// Without ISENT_CONTRACT_URL the test is skipped.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	isent "isent.dev/go"
)

type scenario struct {
	Name      string            `json:"name"`
	Operation string            `json:"operation"`
	Path      map[string]string `json:"path"`
	Query     json.RawMessage   `json:"query"`
	Body      json.RawMessage   `json:"body"`
	Keep      []string          `json:"keep"`
	Options   struct {
		IdempotencyKey string            `json:"idempotency_key"`
		MaxRetries     int               `json:"max_retries"`
		Headers        map[string]string `json:"headers"`
	} `json:"options"`
	Paginate *struct {
		Pages int `json:"pages"`
	} `json:"paginate"`
	Expect struct {
		Status   int      `json:"status"`
		DataKeys []string `json:"data_keys"`
		Error    *struct {
			Name       string `json:"name"`
			StatusCode *int   `json:"status_code"`
		} `json:"error"`
		Rejected        bool              `json:"rejected"`
		Attempts        int               `json:"attempts"`
		RequestHeaders  map[string]string `json:"request_headers"`
		RequestBody     json.RawMessage   `json:"request_body"`
		ResponseHeaders map[string]string `json:"response_headers"`
	} `json:"expect"`
}

// exchange is one HTTP request and its response status, as sent over the wire.
type exchange struct {
	method string
	url    *url.URL
	header http.Header
	body   []byte
	status int
}

type recorder struct {
	mu        sync.Mutex
	exchanges []exchange
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	r.mu.Lock()
	r.exchanges = append(r.exchanges, exchange{req.Method, req.URL, req.Header.Clone(), body, status})
	r.mu.Unlock()
	return resp, err
}

func (r *recorder) list() []exchange {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.exchanges)
}

// call runs one operation: path parameters in spec order, then the body or query (wire JSON decoded into the
// SDK's params type), then the options.
type call func(ctx context.Context, path []string, input json.RawMessage, opts []isent.RequestOption) (any, error)

// walk runs an operation's All iterator, returning the ids seen, until stop says so.
type walk func(ctx context.Context, path []string, input json.RawMessage, opts []isent.RequestOption, stop func() bool) ([]string, error)

func decodeInput[P any](input json.RawMessage) (P, error) {
	var p P
	if len(input) == 0 {
		input = json.RawMessage("{}")
	}
	switch any(p).(type) {
	case isent.SendEmailParams, []isent.BatchEmailParams, isent.SimulateEmailParams:
		input = wrapRecipients(input)
	}
	err := json.Unmarshal(input, &p)
	return p, err
}

// wrapRecipients turns a recipient given as a string in a scenario into a one-element list: the Go SDK takes
// recipients as []string and always sends an array, which the contract accepts.
func wrapRecipients(input json.RawMessage) json.RawMessage {
	wrap := func(email map[string]any) {
		for _, k := range []string{"to", "cc", "bcc", "reply_to"} {
			if s, ok := email[k].(string); ok {
				email[k] = []string{s}
			}
		}
	}
	var v any
	if json.Unmarshal(input, &v) != nil {
		return input
	}
	switch v := v.(type) {
	case map[string]any:
		wrap(v)
	case []any:
		for _, e := range v {
			if m, ok := e.(map[string]any); ok {
				wrap(m)
			}
		}
	}
	out, err := json.Marshal(v)
	if err != nil {
		return input
	}
	return out
}

func noArgs[R any](f func(context.Context, ...isent.RequestOption) (*R, error)) call {
	return func(ctx context.Context, _ []string, _ json.RawMessage, opts []isent.RequestOption) (any, error) {
		return f(ctx, opts...)
	}
}

func withInput[P, R any](f func(context.Context, P, ...isent.RequestOption) (*R, error)) call {
	return func(ctx context.Context, _ []string, in json.RawMessage, opts []isent.RequestOption) (any, error) {
		p, err := decodeInput[P](in)
		if err != nil {
			return nil, err
		}
		return f(ctx, p, opts...)
	}
}

func withID[R any](f func(context.Context, string, ...isent.RequestOption) (*R, error)) call {
	return func(ctx context.Context, path []string, _ json.RawMessage, opts []isent.RequestOption) (any, error) {
		return f(ctx, path[0], opts...)
	}
}

func withIDs[R any](f func(context.Context, string, string, ...isent.RequestOption) (R, error)) call {
	return func(ctx context.Context, path []string, _ json.RawMessage, opts []isent.RequestOption) (any, error) {
		return f(ctx, path[0], path[1], opts...)
	}
}

func withIDInput[P, R any](f func(context.Context, string, P, ...isent.RequestOption) (*R, error)) call {
	return func(ctx context.Context, path []string, in json.RawMessage, opts []isent.RequestOption) (any, error) {
		p, err := decodeInput[P](in)
		if err != nil {
			return nil, err
		}
		return f(ctx, path[0], p, opts...)
	}
}

func collect[T any](seq iter.Seq2[T, error], id func(T) string, stop func() bool) ([]string, error) {
	var ids []string
	for item, err := range seq {
		if err != nil {
			return ids, err
		}
		ids = append(ids, id(item))
		if stop() {
			break
		}
	}
	return ids, nil
}

func pages[P, T any](f func(context.Context, P, ...isent.RequestOption) iter.Seq2[T, error], id func(T) string) walk {
	return func(ctx context.Context, _ []string, in json.RawMessage, opts []isent.RequestOption, stop func() bool) ([]string, error) {
		p, err := decodeInput[P](in)
		if err != nil {
			return nil, err
		}
		return collect(f(ctx, p, opts...), id, stop)
	}
}

func pagesWithID[P, T any](f func(context.Context, string, P, ...isent.RequestOption) iter.Seq2[T, error], id func(T) string) walk {
	return func(ctx context.Context, path []string, in json.RawMessage, opts []isent.RequestOption, stop func() bool) ([]string, error) {
		p, err := decodeInput[P](in)
		if err != nil {
			return nil, err
		}
		return collect(f(ctx, path[0], p, opts...), id, stop)
	}
}

// calls maps every operationId to its SDK method.
func calls(c *isent.Client) map[string]call {
	return map[string]call{
		"emails.send":     withInput(c.Emails.Send),
		"emails.simulate": withInput(c.Emails.Simulate),
		"emails.batch":    withInput(c.Emails.Batch),
		"emails.list":     withInput(c.Emails.List),
		"emails.get":      withID(c.Emails.Get),
		"emails.update":   withIDInput(c.Emails.Update),
		"emails.cancel":   withID(c.Emails.Cancel),

		"receivedEmails.list":                 withInput(c.ReceivedEmails.List),
		"receivedEmails.get":                  withID(c.ReceivedEmails.Get),
		"receivedEmails.attachments.download": withIDs(c.ReceivedEmails.Attachments.Download),

		"domains.list":               noArgs(c.Domains.List),
		"domains.create":             withInput(c.Domains.Create),
		"domains.get":                withID(c.Domains.Get),
		"domains.update":             withIDInput(c.Domains.Update),
		"domains.delete":             withID(c.Domains.Delete),
		"domains.verify":             withID(c.Domains.Verify),
		"apiKeys.list":               noArgs(c.APIKeys.List),
		"apiKeys.create":             withInput(c.APIKeys.Create),
		"apiKeys.delete":             withID(c.APIKeys.Delete),
		"contacts.list":              withInput(c.Contacts.List),
		"contacts.create":            withInput(c.Contacts.Create),
		"contacts.get":               withID(c.Contacts.Get),
		"contacts.update":            withIDInput(c.Contacts.Update),
		"contacts.delete":            withID(c.Contacts.Delete),
		"contacts.topics.list":       withID(c.Contacts.Topics.List),
		"contacts.topics.update":     withIDInput(c.Contacts.Topics.Update),
		"segments.list":              noArgs(c.Segments.List),
		"segments.create":            withInput(c.Segments.Create),
		"segments.get":               withID(c.Segments.Get),
		"segments.update":            withIDInput(c.Segments.Update),
		"segments.delete":            withID(c.Segments.Delete),
		"segments.contacts.add":      withIDInput(c.Segments.Contacts.Add),
		"segments.contacts.remove":   withIDs(c.Segments.Contacts.Remove),
		"topics.list":                noArgs(c.Topics.List),
		"topics.create":              withInput(c.Topics.Create),
		"topics.get":                 withID(c.Topics.Get),
		"topics.update":              withIDInput(c.Topics.Update),
		"topics.delete":              withID(c.Topics.Delete),
		"broadcasts.list":            withInput(c.Broadcasts.List),
		"broadcasts.create":          withInput(c.Broadcasts.Create),
		"broadcasts.get":             withID(c.Broadcasts.Get),
		"broadcasts.update":          withIDInput(c.Broadcasts.Update),
		"broadcasts.delete":          withID(c.Broadcasts.Delete),
		"broadcasts.send":            withIDInput(c.Broadcasts.Send),
		"broadcasts.cancel":          withID(c.Broadcasts.Cancel),
		"templates.list":             noArgs(c.Templates.List),
		"templates.create":           withInput(c.Templates.Create),
		"templates.get":              withID(c.Templates.Get),
		"templates.update":           withIDInput(c.Templates.Update),
		"templates.delete":           withID(c.Templates.Delete),
		"templates.publish":          withID(c.Templates.Publish),
		"events.send":                withInput(c.Events.Send),
		"webhooks.list":              noArgs(c.Webhooks.List),
		"webhooks.create":            withInput(c.Webhooks.Create),
		"webhooks.get":               withID(c.Webhooks.Get),
		"webhooks.update":            withIDInput(c.Webhooks.Update),
		"webhooks.delete":            withID(c.Webhooks.Delete),
		"webhooks.rotateSecret":      withID(c.Webhooks.RotateSecret),
		"webhooks.deliveries.list":   withIDInput(c.Webhooks.Deliveries.List),
		"webhooks.deliveries.replay": withIDs(c.Webhooks.Deliveries.Replay),
		"webhooks.test":              withIDInput(c.Webhooks.Test),
		"suppressions.list":          withInput(c.Suppressions.List),
		"suppressions.create":        withInput(c.Suppressions.Create),
		"suppressions.delete":        withID(c.Suppressions.Delete),
	}
}

// walks maps every paginated operationId to its All iterator.
func walks(c *isent.Client) map[string]walk {
	return map[string]walk{
		"emails.list":              pages(c.Emails.All, func(e isent.Email) string { return e.ID }),
		"receivedEmails.list":      pages(c.ReceivedEmails.All, func(e isent.ReceivedEmail) string { return e.ID }),
		"contacts.list":            pages(c.Contacts.All, func(e isent.Contact) string { return e.ID }),
		"broadcasts.list":          pages(c.Broadcasts.All, func(e isent.Broadcast) string { return e.ID }),
		"suppressions.list":        pages(c.Suppressions.All, func(e isent.Suppression) string { return e.ID }),
		"webhooks.deliveries.list": pagesWithID(c.Webhooks.Deliveries.All, func(e isent.WebhookDelivery) string { return e.ID }),
	}
}

type specOperation struct {
	method     string
	path       string
	params     []string // path parameters, in path order
	pagination bool
}

func loadSpec(t *testing.T) (map[string]specOperation, []string) {
	t.Helper()
	raw, err := os.ReadFile("openapi/isent.openapi.json")
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("openapi/isent.openapi.json is excluded from the published Go module")
		}
		t.Fatalf("reading the spec: %v", err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Pagination  any    `json:"x-isent-pagination"`
		} `json:"paths"`
		Components struct {
			Schemas struct {
				APIError struct {
					Properties struct {
						Name struct {
							Enum []string `json:"enum"`
						} `json:"name"`
					} `json:"properties"`
				} `json:"ApiError"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parsing the spec: %v", err)
	}
	placeholder := regexp.MustCompile(`\{([^}]+)\}`)
	ops := map[string]specOperation{}
	for path, item := range spec.Paths {
		for method, op := range item {
			if op.OperationID == "" {
				continue
			}
			var params []string
			for _, m := range placeholder.FindAllStringSubmatch(path, -1) {
				params = append(params, m[1])
			}
			ops[op.OperationID] = specOperation{strings.ToUpper(method), path, params, op.Pagination != nil}
		}
	}
	return ops, spec.Components.Schemas.APIError.Properties.Name.Enum
}

func TestContract(t *testing.T) {
	base := os.Getenv("ISENT_CONTRACT_URL")
	if base == "" {
		t.Skip("set ISENT_CONTRACT_URL to a Prism mock of the spec to run the contract scenarios")
	}
	raw, err := os.ReadFile("tests/contract/scenarios.json")
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("tests/contract/scenarios.json is excluded from the published Go module")
		}
		t.Fatal(err)
	}
	var file struct {
		Scenarios []scenario `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	ops, apiErrorNames := loadSpec(t)
	if len(file.Scenarios) == 0 {
		t.Fatal("no scenarios")
	}

	for _, sc := range file.Scenarios {
		t.Run(sc.Name, func(t *testing.T) {
			runScenario(t, base, sc, ops, apiErrorNames)
		})
	}
}

func runScenario(t *testing.T, base string, sc scenario, ops map[string]specOperation, apiErrorNames []string) {
	spec, ok := ops[sc.Operation]
	if !ok {
		t.Fatalf("unknown operation %s", sc.Operation)
	}
	rec := &recorder{}
	client := isent.NewClient(
		isent.WithAPIKey("is_test_contract"),
		isent.WithBaseURL(base),
		isent.WithHTTPClient(&http.Client{Transport: rec}),
		isent.WithMaxRetries(sc.Options.MaxRetries),
	)
	var path []string
	for _, name := range spec.params {
		value, ok := sc.Path[name]
		if !ok {
			t.Fatalf("missing path parameter %s", name)
		}
		path = append(path, value)
	}
	input := sc.Body
	if input == nil {
		input = sc.Query
	}
	var resp isent.Response
	opts := []isent.RequestOption{isent.WithResponse(&resp)}
	if sc.Options.IdempotencyKey != "" {
		opts = append(opts, isent.WithIdempotencyKey(sc.Options.IdempotencyKey))
	}
	for k, v := range sc.Options.Headers {
		opts = append(opts, isent.WithHeader(k, v))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	want := sc.Expect

	if sc.Paginate != nil {
		w, ok := walks(client)[sc.Operation]
		if !ok {
			t.Fatalf("no All iterator for %s", sc.Operation)
		}
		ids, err := w(ctx, path, input, opts, func() bool { return len(rec.list()) >= sc.Paginate.Pages })
		if err != nil {
			t.Fatalf("pagination failed: %v", err)
		}
		exchanges := rec.list()
		attempts := want.Attempts
		if attempts == 0 {
			attempts = sc.Paginate.Pages
		}
		if len(exchanges) != attempts {
			t.Fatalf("got %d requests, want %d", len(exchanges), attempts)
		}
		var limit struct {
			Limit json.Number `json:"limit"`
		}
		_ = json.Unmarshal(sc.Query, &limit)
		for i, ex := range exchanges {
			if ex.status != want.Status {
				t.Errorf("request %d: status %d, want %d", i, ex.status, want.Status)
			}
			if i > 0 {
				if got := ex.url.Query().Get("after"); len(ids) == 0 || got != ids[len(ids)-1] {
					t.Errorf("request %d: after=%q, want the last id of the previous page", i, got)
				}
			}
			if got := ex.url.Query().Get("limit"); got != limit.Limit.String() {
				t.Errorf("request %d: limit=%q, want %q", i, got, limit.Limit)
			}
		}
		return
	}

	c, ok := calls(client)[sc.Operation]
	if !ok {
		t.Fatalf("no SDK method for %s", sc.Operation)
	}
	result, err := c(ctx, path, input, opts)
	exchanges := rec.list()
	if want.Rejected {
		// Refused before sending: an *isent.Error named validation_error, with no status code.
		var refused *isent.Error
		if !errors.As(err, &refused) || refused.Name != isent.ErrorNameValidationError || refused.StatusCode != 0 {
			t.Fatalf("want a validation_error without a status, got %v", err)
		}
		if len(exchanges) != want.Attempts {
			t.Fatalf("got %d requests, want %d", len(exchanges), want.Attempts)
		}
		return
	}
	if len(exchanges) == 0 {
		t.Fatalf("no request was sent (err: %v)", err)
	}
	final := exchanges[len(exchanges)-1]
	if final.status != want.Status {
		t.Errorf("status %d, want %d", final.status, want.Status)
	}
	attempts := want.Attempts
	if attempts == 0 {
		attempts = 1
	}
	if len(exchanges) != attempts {
		t.Errorf("got %d requests, want %d", len(exchanges), attempts)
	}

	var apiErr *isent.Error
	if want.Error != nil {
		if !errors.As(err, &apiErr) {
			t.Fatalf("want an *isent.Error, got %v", err)
		}
		if want.Error.Name == "$api_error" {
			if !slices.Contains(apiErrorNames, string(apiErr.Name)) {
				t.Errorf("error name %q is not in the spec's ApiError enum", apiErr.Name)
			}
		} else if string(apiErr.Name) != want.Error.Name {
			t.Errorf("error name %q, want %q", apiErr.Name, want.Error.Name)
		}
		if want.Error.StatusCode != nil && apiErr.StatusCode != *want.Error.StatusCode {
			t.Errorf("status code %d, want %d", apiErr.StatusCode, *want.Error.StatusCode)
		}
	} else if err != nil {
		t.Fatalf("unexpected error: %v", err)
	} else if sc.Operation == "receivedEmails.attachments.download" {
		if _, ok := result.([]byte); !ok || len(want.DataKeys) != 0 {
			t.Fatalf("expected raw attachment bytes without object keys, got %T and %v", result, want.DataKeys)
		}
	} else {
		keys := map[string]json.RawMessage{}
		encoded, _ := json.Marshal(result)
		if err := json.Unmarshal(encoded, &keys); err != nil {
			t.Fatalf("result is not an object: %s", encoded)
		}
		for _, key := range want.DataKeys {
			if _, ok := keys[key]; !ok {
				t.Errorf("result has no %q: %s", key, encoded)
			}
		}
	}

	checkHeaders(t, "request header", want.RequestHeaders, final.header)
	if want.RequestBody != nil {
		var got, expected any
		if err := json.Unmarshal(final.body, &got); err != nil {
			t.Fatalf("request body is not JSON: %s", final.body)
		}
		_ = json.Unmarshal(want.RequestBody, &expected)
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("request body\n got: %s\nwant: %s", final.body, want.RequestBody)
		}
	}
	if want.ResponseHeaders != nil {
		checkHeaders(t, "response header", want.ResponseHeaders, resp.Header)
		if apiErr != nil {
			checkHeaders(t, "error header", want.ResponseHeaders, apiErr.Header)
		}
	}
	if len(exchanges) > 1 {
		keys := map[string]bool{}
		for _, ex := range exchanges {
			keys[ex.header.Get("Idempotency-Key")] = true
		}
		if len(keys) != 1 {
			t.Errorf("retries must reuse the Idempotency-Key, got %d keys", len(keys))
		}
	}
	for _, ex := range exchanges {
		if n := len(ex.header.Values("Idempotency-Key")); n > 1 {
			t.Errorf("Idempotency-Key sent %d times", n)
		}
	}
}

func checkHeaders(t *testing.T, what string, want map[string]string, got http.Header) {
	t.Helper()
	for key, value := range want {
		values := got.Values(key)
		switch value {
		case "$present":
			if len(values) == 0 {
				t.Errorf("%s %s is missing", what, key)
			}
		case "$absent":
			if len(values) > 0 {
				t.Errorf("%s %s is present: %q", what, key, values)
			}
		default:
			if fmt.Sprint(values) != fmt.Sprint([]string{value}) {
				t.Errorf("%s %s = %q, want %q", what, key, values, value)
			}
		}
	}
}
