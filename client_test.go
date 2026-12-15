package isent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	isent "isent.dev/go"
)

var ctx = context.Background()

func TestPartialEventAcceptance(t *testing.T) {
	var event isent.EventAccepted
	data := `{"object":"event","event":"order.paid","contact_id":"con_1","limit_reached":true,
		"runs":[{"object":"automation_run","id":"run_1","automation_id":"au_1","status":"running"}]}`
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		t.Fatal(err)
	}
	if event.LimitReached == nil || !*event.LimitReached || len(event.Runs) != 1 || event.Runs[0].ID != "run_1" {
		t.Fatalf("unexpected partial event: %+v", event)
	}
}

func TestMissingAPIKey(t *testing.T) {
	t.Setenv("ISENT_API_KEY", "")
	s := newStub(t)
	for _, c := range []*isent.Client{
		isent.NewClient(isent.WithBaseURL(s.URL)),
		isent.NewClient(isent.WithBaseURL(s.URL), isent.WithAPIKey("  ")),
	} {
		_, err := c.Domains.List(ctx)
		var apiErr *isent.Error
		if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameMissingAPIKey || apiErr.StatusCode != 0 {
			t.Fatalf("want missing_api_key, got %v", err)
		}
		if !strings.Contains(apiErr.Message, "ISENT_API_KEY") {
			t.Errorf("message %q should say how to set the key", apiErr.Message)
		}
	}
	if len(s.all()) != 0 {
		t.Error("no request may be sent without a key")
	}
}

func TestEnvironment(t *testing.T) {
	s := newStub(t)
	t.Setenv("ISENT_API_KEY", "is_test_env")
	t.Setenv("ISENT_BASE_URL", s.URL+"/v1/")
	if _, err := isent.NewClient().Domains.List(ctx); err != nil {
		t.Fatal(err)
	}
	got := s.last(t)
	if got.Header.Get("Authorization") != "Bearer is_test_env" || got.Path != "/v1/domains" {
		t.Errorf("auth %q, path %q", got.Header.Get("Authorization"), got.Path)
	}

	// Options win over the environment.
	if _, err := isent.NewClient(isent.WithAPIKey("is_test_opt"), isent.WithBaseURL(s.URL)).Domains.List(ctx); err != nil {
		t.Fatal(err)
	}
	got = s.last(t)
	if got.Header.Get("Authorization") != "Bearer is_test_opt" || got.Path != "/domains" {
		t.Errorf("auth %q, path %q", got.Header.Get("Authorization"), got.Path)
	}
}

func TestDefaultBaseURL(t *testing.T) {
	t.Setenv("ISENT_BASE_URL", "")
	var host string
	c := isent.NewClient(isent.WithAPIKey("k"), isent.WithMaxRetries(0), isent.WithHTTPClient(&http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			host = r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
			return nil, errors.New("offline")
		}),
	}))
	_, _ = c.Domains.List(ctx)
	if host != "https://api.isent.dev/v1/domains" {
		t.Errorf("default URL %q", host)
	}
	if isent.DefaultBaseURL != "https://api.isent.dev/v1" {
		t.Errorf("DefaultBaseURL %q", isent.DefaultBaseURL)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRequestHeaders(t *testing.T) {
	s := newStub(t)
	c := s.client(isent.WithHeader("X-Team", "growth"), isent.WithHeader("Accept-Language", "en"))
	_, err := c.Domains.List(ctx, isent.WithHeader("X-Team", "ops"), isent.WithHeader("X-Trace", "1"),
		isent.WithHeader("Authorization", "Bearer stolen"))
	if err != nil {
		t.Fatal(err)
	}
	h := s.last(t).Header
	want := map[string]string{
		"Authorization":   "Bearer is_test_key",
		"User-Agent":      "isent-go/" + isent.Version,
		"Accept":          "application/json",
		"X-Team":          "ops",
		"X-Trace":         "1",
		"Accept-Language": "en",
	}
	for k, v := range want {
		if got := h.Values(k); len(got) != 1 || got[0] != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if regexp.MustCompile(`^\d+\.\d+\.\d+$`).FindString(isent.Version) == "" {
		t.Errorf("Version %q is not semver", isent.Version)
	}
}

func TestIdempotencyKeys(t *testing.T) {
	uuid7 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	send := isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: isent.String("S"), Text: isent.String("T")}
	batch := isent.BatchEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: isent.String("S"), Text: isent.String("T")}
	cases := []struct {
		name string
		opts []isent.RequestOption
		want string // "" means a generated UUID v7
	}{
		{"generated", nil, ""},
		{"caller's key", []isent.RequestOption{isent.WithIdempotencyKey("order-42")}, "order-42"},
		{"blank key", []isent.RequestOption{isent.WithIdempotencyKey("   ")}, ""},
		{"empty key", []isent.RequestOption{isent.WithIdempotencyKey("")}, ""},
		{"as a header", []isent.RequestOption{isent.WithHeader("idempotency-key", "hdr-1")}, "hdr-1"},
		{"blank header", []isent.RequestOption{isent.WithHeader("Idempotency-Key", " ")}, ""},
		{"option wins over header", []isent.RequestOption{isent.WithHeader("Idempotency-Key", "hdr"), isent.WithIdempotencyKey("opt")}, "opt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, run := range []func(c *isent.Client) error{
				func(c *isent.Client) error { _, err := c.Emails.Send(ctx, send, tc.opts...); return err },
				func(c *isent.Client) error {
					_, err := c.Emails.Batch(ctx, []isent.BatchEmailParams{batch}, tc.opts...)
					return err
				},
				func(c *isent.Client) error {
					_, err := c.Events.Send(ctx, isent.SendEventParams{Event: "a.b"}, tc.opts...)
					return err
				},
			} {
				s := newStub(t)
				if err := run(s.client()); err != nil {
					t.Fatal(err)
				}
				got := s.last(t).Header.Values("Idempotency-Key")
				if len(got) != 1 {
					t.Fatalf("Idempotency-Key %q, want exactly one", got)
				}
				if tc.want == "" && !uuid7.MatchString(got[0]) || tc.want != "" && got[0] != tc.want {
					t.Errorf("Idempotency-Key %q, want %q", got[0], tc.want)
				}
			}
		})
	}

	// Two sends get two keys.
	s := newStub(t)
	c := s.client()
	_, _ = c.Emails.Send(ctx, send)
	_, _ = c.Emails.Send(ctx, send)
	if all := s.all(); all[0].Header.Get("Idempotency-Key") == all[1].Header.Get("Idempotency-Key") {
		t.Error("each send needs its own key")
	}

	// Other operations never get one from the SDK.
	s = newStub(t)
	if _, err := s.client().Contacts.Create(ctx, isent.CreateContactParams{Email: "a@x.dev"}, isent.WithIdempotencyKey("k")); err != nil {
		t.Fatal(err)
	}
	if got := s.last(t).Header.Values("Idempotency-Key"); len(got) != 0 {
		t.Errorf("contacts.create sent Idempotency-Key %q", got)
	}
}

// A client-wide Idempotency-Key would make every later send a replay of the first, so the three idempotent
// operations ignore one set on the client; a per-call key or header is used.
func TestClientLevelIdempotencyKeyIsIgnored(t *testing.T) {
	send := isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: isent.String("S"), Text: isent.String("T")}
	batch := isent.BatchEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: isent.String("S"), Text: isent.String("T")}
	ops := map[string]func(c *isent.Client, opts ...isent.RequestOption) error{
		"emails.send": func(c *isent.Client, opts ...isent.RequestOption) error {
			_, err := c.Emails.Send(ctx, send, opts...)
			return err
		},
		"emails.batch": func(c *isent.Client, opts ...isent.RequestOption) error {
			_, err := c.Emails.Batch(ctx, []isent.BatchEmailParams{batch}, opts...)
			return err
		},
		"events.send": func(c *isent.Client, opts ...isent.RequestOption) error {
			_, err := c.Events.Send(ctx, isent.SendEventParams{Event: "a.b"}, opts...)
			return err
		},
	}
	for name, run := range ops {
		t.Run(name, func(t *testing.T) {
			s := newStub(t)
			c := s.client(isent.WithHeader("Idempotency-Key", "client-wide"))
			for range 2 {
				if err := run(c); err != nil {
					t.Fatal(err)
				}
			}
			for i, r := range s.all() {
				if got := r.Header.Values("Idempotency-Key"); len(got) != 1 || got[0] == "client-wide" {
					t.Errorf("send %d: Idempotency-Key %q, want a generated key", i, got)
				}
			}
			if a := s.all(); a[0].Header.Get("Idempotency-Key") == a[1].Header.Get("Idempotency-Key") {
				t.Error("each send needs its own key")
			}

			// A blank per-call key counts as none: a key is generated, never the client's.
			for _, blank := range []isent.RequestOption{isent.WithIdempotencyKey(" "), isent.WithHeader("Idempotency-Key", "")} {
				if err := run(c, blank); err != nil {
					t.Fatal(err)
				}
				got := s.last(t).Header.Values("Idempotency-Key")
				if len(got) != 1 || got[0] == "client-wide" || strings.TrimSpace(got[0]) == "" {
					t.Errorf("blank per-call key: Idempotency-Key %q, want a generated key", got)
				}
			}

			if err := run(c, isent.WithHeader("Idempotency-Key", "per-call-header")); err != nil {
				t.Fatal(err)
			}
			if got := s.last(t).Header.Values("Idempotency-Key"); len(got) != 1 || got[0] != "per-call-header" {
				t.Errorf("Idempotency-Key %q, want the per-call header", got)
			}
			if err := run(c, isent.WithIdempotencyKey("per-call-option")); err != nil {
				t.Fatal(err)
			}
			if got := s.last(t).Header.Values("Idempotency-Key"); len(got) != 1 || got[0] != "per-call-option" {
				t.Errorf("Idempotency-Key %q, want the per-call option", got)
			}
		})
	}

	// No other operation gets a key: neither the client's header nor a per-call one is sent.
	s := newStub(t)
	c := s.client(isent.WithHeader("Idempotency-Key", "client-wide"))
	for name, run := range map[string]func() error{
		"contacts.create": func() error {
			_, err := c.Contacts.Create(ctx, isent.CreateContactParams{Email: "a@x.dev"})
			return err
		},
		"contacts.create with a header": func() error {
			_, err := c.Contacts.Create(ctx, isent.CreateContactParams{Email: "a@x.dev"}, isent.WithHeader("Idempotency-Key", "per-call"))
			return err
		},
		"domains.list": func() error { _, err := c.Domains.List(ctx); return err },
	} {
		if err := run(); err != nil {
			t.Fatal(err)
		}
		if got := s.last(t).Header.Values("Idempotency-Key"); len(got) != 0 {
			t.Errorf("%s sent Idempotency-Key %q", name, got)
		}
	}
}

func TestAPIErrors(t *testing.T) {
	s := newStub(t, reply{
		Status: 404,
		Header: map[string]string{"X-Request-Id": "req_1", "Ratelimit-Remaining": "9"},
		Body:   `{"statusCode":"0","name":"not_found","message":"No such domain."}`,
	})
	_, err := s.client().Domains.Get(ctx, "dom_x")
	var apiErr *isent.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *isent.Error, got %T", err)
	}
	if apiErr.Name != isent.ErrorNameNotFound || apiErr.Message != "No such domain." || apiErr.StatusCode != 404 ||
		apiErr.RequestID != "req_1" || apiErr.Header.Get("Ratelimit-Remaining") != "9" {
		t.Errorf("unexpected error %+v", apiErr)
	}
	if err.Error() != "isent: not_found (404): No such domain." {
		t.Errorf("Error() = %q", err.Error())
	}

	// An unknown name is kept; the request id falls back to x-vercel-id.
	s = newStub(t, reply{Status: 422, Header: map[string]string{"X-Vercel-Id": "iad1::abc"}, Body: `{"name":"brand_new_rule","message":"New."}`})
	_, err = s.client().Domains.Get(ctx, "dom_x")
	if !errors.As(err, &apiErr) || apiErr.Name != "brand_new_rule" || apiErr.RequestID != "iad1::abc" || apiErr.StatusCode != 422 {
		t.Errorf("unexpected error %+v", err)
	}

	// Not the usual body.
	for _, body := range []string{"<html>Bad gateway</html>", "", `{"error":"x"}`, `{"name":"x"}`} {
		s = newStub(t, reply{Status: 418, Body: body, Header: map[string]string{"Content-Type": "text/html"}})
		_, err = s.client().Domains.List(ctx)
		if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameUnknownError || apiErr.StatusCode != 418 ||
			!strings.Contains(apiErr.Message, "418") {
			t.Errorf("body %q: unexpected error %+v", body, err)
		}
	}
}

func TestUnreadableSuccess(t *testing.T) {
	for body, message := range map[string]string{
		"not json":         "not JSON",
		`{"data":"nope"}`:  "cannot read",
		`{"created_at":1}`: "cannot read",
	} {
		s := newStub(t, reply{Status: 200, Body: body, Header: map[string]string{"X-Request-Id": "req_9"}})
		c := s.client()
		var err error
		if strings.Contains(body, "created_at") {
			_, err = c.Domains.Get(ctx, "d")
		} else {
			_, err = c.Domains.List(ctx)
		}
		var apiErr *isent.Error
		if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameUnknownError || apiErr.StatusCode != 200 ||
			apiErr.RequestID != "req_9" || !strings.Contains(apiErr.Message, message) || apiErr.Unwrap() == nil {
			t.Errorf("%s: unexpected error %+v", body, err)
		}
	}

	// An empty success body is fine.
	s := newStub(t, reply{Status: 204, Body: ""})
	if _, err := s.client().Domains.List(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestWithResponse(t *testing.T) {
	s := newStub(t, reply{
		Status: 200,
		Header: map[string]string{
			"Idempotent-Replayed": "true", "Ratelimit-Limit": "10", "Ratelimit-Remaining": "7", "Ratelimit-Reset": "3",
			"X-Request-Id": "req_2",
		},
		Body: `{"id":"em_1"}`,
	})
	var resp isent.Response
	sent, err := s.client().Emails.Send(ctx, isent.SendEmailParams{To: []string{"a@x.dev"}}, isent.WithResponse(&resp))
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != "em_1" || resp.StatusCode != 200 || !resp.IdempotentReplayed() || resp.RequestID != "req_2" {
		t.Errorf("unexpected %+v %+v", sent, resp)
	}
	if rl := resp.RateLimit(); rl != (isent.RateLimit{Limit: 10, Remaining: 7, Reset: 3}) {
		t.Errorf("rate limit %+v", rl)
	}

	// On an error too; absent headers read as -1.
	s = newStub(t, reply{Status: 409, Body: `{"name":"conflict","message":"No."}`})
	_, err = s.client().Broadcasts.Cancel(ctx, "bc_1", isent.WithResponse(&resp))
	if err == nil || resp.StatusCode != 409 || resp.IdempotentReplayed() {
		t.Errorf("unexpected %v %+v", err, resp)
	}
	if rl := resp.RateLimit(); rl != (isent.RateLimit{Limit: -1, Remaining: -1, Reset: -1}) {
		t.Errorf("rate limit %+v", rl)
	}
}

func TestDecodesModels(t *testing.T) {
	s := newStub(t, reply{Body: `{"object":"email","id":"em_1","from":"a@x.dev","to":["b@x.dev"],"cc":[],"bcc":[],
		"reply_to":["r@x.dev"],"subject":"Hi","tags":[{"name":"k","value":"v"}],
		"attachments":[{"filename":"a.pdf","contentType":"application/pdf","size":"2048"}],"status":"delivered",
		"last_event":"delivered","broadcast_id":null,"template_id":"tmpl_1","created_at":"2026-12-01T10:00:00.000Z",
		"scheduled_at":null,"sent_at":"2026-12-01T10:00:01.5Z","error":null,"html":"<p>Hi</p>","text":null,
		"events":[{"type":"delivered","occurred_at":"2026-12-01T10:00:02Z","data":{"smtpResponse":"250 OK"}}]}`})
	e, err := s.client().Emails.Get(ctx, "em_1")
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "em_1" || e.Status != isent.EmailStatusDelivered || e.Attachments[0].Size != 2048 || e.ReplyTo[0] != "r@x.dev" ||
		e.BroadcastID != nil || *e.TemplateID != "tmpl_1" || *e.HTML != "<p>Hi</p>" || e.Text != nil ||
		e.Events[0].Type != isent.EmailEventDelivered || e.Events[0].Data["smtpResponse"] != "250 OK" ||
		e.SentAt.Nanosecond() != 500_000_000 || !e.CreatedAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("unexpected %+v", e)
	}

	s = newStub(t, reply{Body: `{"object":"segment","id":"seg_1","name":"VIP","filter":null,"contacts_count":"12","created_at":"2026-12-01T10:00:00Z"}`})
	seg, err := s.client().Segments.Get(ctx, "seg_1")
	if err != nil || seg.ContactsCount != 12 || seg.Filter != nil {
		t.Errorf("unexpected %+v %v", seg, err)
	}

	s = newStub(t, reply{Body: `{"object":"broadcast","id":"bc_1","recipient_count":"3","status":"sent","created_at":"2026-12-01T10:00:00Z"}`})
	bc, err := s.client().Broadcasts.Get(ctx, "bc_1")
	if err != nil || *bc.RecipientCount != 3 || bc.Status != isent.BroadcastSent {
		t.Errorf("unexpected %+v %v", bc, err)
	}

	s = newStub(t, reply{Body: `{"object":"template","id":"t","published_version":null,"preview_text":"Hello","editor":"html",
		"variables":[{"key":"k","type":"url","required":true},{"key":"d","type":"date"}],"created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-01T10:00:00Z"}`})
	tmpl, err := s.client().Templates.Get(ctx, "t")
	if err != nil || tmpl.PublishedVersion != nil || tmpl.Variables[0].Type != isent.VariableURL || !*tmpl.Variables[0].Required ||
		tmpl.Variables[1].Type != isent.VariableDate || tmpl.Variables[1].Required != nil || *tmpl.PreviewText != "Hello" ||
		tmpl.Editor != isent.TemplateEditorHTML {
		t.Errorf("unexpected %+v %v", tmpl, err)
	}

	s = newStub(t, reply{Body: `{"object":"api_key","id":"key_1","name":"CI","token_prefix":"is_test_ab","permission":"full_access",
		"domain_id":null,"last_used_at":null,"created_at":"2026-12-01T10:00:00Z","expires_at":"2026-12-31T10:00:00Z",
		"parent_key_id":"key_0","token":"is_test_abc"}`})
	key, err := s.client().APIKeys.Create(ctx, isent.CreateAPIKeyParams{Name: "CI"})
	if err != nil || !key.ExpiresAt.Equal(time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)) || *key.ParentKeyID != "key_0" {
		t.Errorf("unexpected %+v %v", key, err)
	}
	s = newStub(t, reply{Body: `{"object":"list","data":[{"object":"api_key","id":"key_1","created_at":"2026-12-01T10:00:00Z",
		"expires_at":null,"parent_key_id":null}],"has_more":false}`})
	keys, err := s.client().APIKeys.List(ctx)
	if err != nil || keys.Data[0].ExpiresAt != nil || keys.Data[0].ParentKeyID != nil {
		t.Errorf("unexpected %+v %v", keys, err)
	}

	s = newStub(t, reply{Body: `{"object":"webhook_delivery","id":"whd_1","attempt":"2","response_status":500,"duration_ms":null,
		"event_type":"email.sent","status":"retrying","created_at":"2026-12-01T10:00:00Z","payload":{"type":"email.sent","data":{"email_id":"em_1"}}}`})
	d, err := s.client().Webhooks.Deliveries.Replay(ctx, "wh_1", "whd_1")
	if err != nil || d.Attempt != 2 || *d.ResponseStatus != 500 || d.DurationMS != nil || d.EventType != isent.EventEmailSent ||
		d.Payload["data"].(map[string]any)["email_id"] != "em_1" {
		t.Errorf("unexpected %+v %v", d, err)
	}

	s = newStub(t, reply{Body: `{"object":"segment","id":"seg_1","added":"2","contacts_count":5}`})
	added, err := s.client().Segments.Contacts.Add(ctx, "seg_1", isent.AddSegmentContactsParams{Emails: []string{"a@x.dev"}})
	if err != nil || added.Added != 2 || added.ContactsCount != 5 {
		t.Errorf("unexpected %+v %v", added, err)
	}

	s = newStub(t, reply{Body: `{"object":"segment","id":"seg_1","contacts_count":"4"}`})
	removed, err := s.client().Segments.Contacts.Remove(ctx, "seg_1", "ct_1")
	if err != nil || removed.ContactsCount != 4 {
		t.Errorf("unexpected %+v %v", removed, err)
	}

	s = newStub(t, reply{Body: `{"object":"domain","id":"dom_1","created_at":"2026-12-01T10:00:00Z",
		"records":[{"record":"dkim","type":"MX","priority":"10","status":"verified","required":true},{"record":"spf","type":"TXT","priority":null}]}`})
	dom, err := s.client().Domains.Get(ctx, "dom_1")
	if err != nil || *dom.Records[0].Priority != 10 || dom.Records[1].Priority != nil {
		t.Errorf("unexpected %+v %v", dom, err)
	}

	// A bad integer is reported, not silently zero.
	s = newStub(t, reply{Body: `{"object":"segment","id":"seg_1","contacts_count":"many"}`})
	if _, err := s.client().Segments.Get(ctx, "seg_1"); err == nil {
		t.Error("want an error for a non-numeric count")
	}
}

func TestErrorWrapsCause(t *testing.T) {
	cause := errors.New("boom")
	err := &isent.Error{Name: isent.ErrorNameNetworkError, Message: "The request failed: boom", Err: cause}
	if !errors.Is(err, cause) {
		t.Error("errors.Is must reach the cause")
	}
	if err.Error() != "isent: network_error: The request failed: boom" {
		t.Errorf("Error() = %q", err.Error())
	}
}

func TestNilContextAndNilOptions(t *testing.T) {
	s := newStub(t)
	c := isent.NewClient(isent.WithAPIKey("k"), isent.WithBaseURL(s.URL), nil)
	var noContext context.Context // a nil context is tolerated
	if _, err := c.Domains.List(noContext, nil); err != nil {
		t.Fatal(err)
	}
	if isent.NewClient(isent.WithHTTPClient(nil), isent.WithTimeout(-1)) == nil {
		t.Fatal("NewClient returned nil")
	}
}

func TestValues(t *testing.T) {
	type body struct {
		A isent.Nullable[string]         `json:"a,omitzero"`
		B isent.Nullable[string]         `json:"b,omitzero"`
		C isent.Nullable[int]            `json:"c,omitzero"`
		D isent.Nullable[map[string]any] `json:"d,omitzero"`
	}
	out, _ := json.Marshal(body{A: isent.Value("x"), B: isent.Null[string](), D: isent.Value(map[string]any{"k": 1})})
	if string(out) != `{"a":"x","b":null,"d":{"k":1}}` {
		t.Errorf("marshal %s", out)
	}
	var back body
	if err := json.Unmarshal([]byte(`{"a":"y","b":null,"c":3}`), &back); err != nil {
		t.Fatal(err)
	}
	if v, ok := back.A.Get(); !ok || v != "y" || !back.B.IsNull() || back.A.IsNull() || !back.D.IsZero() {
		t.Errorf("unmarshal %+v", back)
	}
	if v, ok := back.C.Get(); !ok || v != 3 {
		t.Errorf("C = %v %v", v, ok)
	}
	if err := json.Unmarshal([]byte(`{"c":"x"}`), &back); err == nil {
		t.Error("want an error")
	}
	if *isent.String("s") != "s" || !*isent.Bool(true) || *isent.Int(3) != 3 || *isent.Ptr(2.5) != 2.5 {
		t.Error("pointer helpers")
	}
	if got := isent.ScheduleAt(time.Date(2030, 1, 1, 9, 0, 0, 0, time.FixedZone("x", 3600))); got != "2030-01-01T08:00:00.000Z" {
		t.Errorf("ScheduleAt = %s", got)
	}
}

func TestSendEmailParamsJSON(t *testing.T) {
	for _, in := range []string{
		`{"to":["a@x.dev"],"cc":["c@x.dev"],"bcc":["b@x.dev"],"reply_to":["r@x.dev","s@x.dev"],"subject":"S","text":"T"}`,
		`{"to":["a@x.dev"],"from":"f@x.dev","subject":"S","html":"<p>&</p>","attachments":[{"filename":"a.txt","content":"YQ==","content_type":"text/plain"}]}`,
		`{"to":[],"template":{"id":"welcome","variables":{"firstName":"A","n":1,"b":false,"z":null}}}`,
	} {
		var p isent.SendEmailParams
		if err := json.Unmarshal([]byte(in), &p); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		out, _ := json.Marshal(p)
		if !jsonEqual(t, out, in) {
			t.Errorf("round trip\n got: %s\nwant: %s", out, in)
		}
	}
	var p isent.SendEmailParams
	for _, bad := range []string{`{"to":1}`, `{"to":[1]}`, `{"cc":{}}`, `{"subject":1}`} {
		if err := json.Unmarshal([]byte(bad), &p); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

// A Client that NewClient did not make fails every call with a clear error instead of a nil dereference, and prints.
func TestZeroValueClient(t *testing.T) {
	var zero isent.Client
	if got := fmt.Sprint(zero) + fmt.Sprintf("%#v %+v", zero, &zero); strings.Contains(got, "PANIC") {
		t.Errorf("printing panicked: %s", got)
	}
	slog.New(slog.NewTextHandler(io.Discard, nil)).Info("client", "c", zero)
	params := isent.SendEmailParams{To: []string{"a@x.dev"}, Attachments: []isent.Attachment{isent.AttachmentFromBytes("a.txt", []byte("a"))}}
	for name, run := range map[string]func() error{
		"emails.send":     func() error { _, err := zero.Emails.Send(ctx, params); return err },
		"emails.batch":    func() error { _, err := zero.Emails.Batch(ctx, nil); return err },
		"domains.list":    func() error { _, err := zero.Domains.List(ctx); return err },
		"topics by hand":  func() error { _, err := (&isent.ContactTopicsService{}).List(ctx, "ct_1"); return err },
		"service by hand": func() error { _, err := (&isent.TemplatesService{}).List(ctx); return err },
		"emails.all": func() error {
			for _, err := range zero.Emails.All(ctx, isent.ListEmailsParams{}) {
				return err
			}
			return nil
		},
	} {
		var apiErr *isent.Error
		if err := run(); !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameMissingAPIKey || !strings.Contains(apiErr.Message, "NewClient") {
			t.Errorf("%s: want missing_api_key naming NewClient, got %v", name, err)
		}
	}
}

// Every method reachable from a zero-value Client, on every resource and nested resource (Contacts.Topics, ...), fails
// with missing_api_key naming NewClient and never panics. The walk is by reflection, so a new resource is covered
// as soon as it is a field; one reached through a nil pointer fails here.
func TestZeroValueClientEveryMethod(t *testing.T) {
	var zero isent.Client
	called := map[string]bool{}
	var walk func(path string, v reflect.Value)
	walk = func(path string, v reflect.Value) {
		// v is a resource: an addressable struct, or a pointer to one (maybe nil).
		recv := v
		if v.Kind() == reflect.Struct {
			recv = v.Addr()
		}
		for i := range recv.NumMethod() {
			name := path + "." + recv.Type().Method(i).Name
			called[name] = true
			if err := callWithZeroArgs(t, name, recv.Method(i)); !isNoClient(err) {
				t.Errorf("%s: want missing_api_key naming NewClient, got %v", name, err)
			}
		}
		elem := recv.Type().Elem()
		for i := range elem.NumField() {
			f := elem.Field(i)
			if !f.IsExported() {
				continue
			}
			name := path + "." + f.Name
			switch {
			case recv.IsNil():
				t.Errorf("%s: reached through a nil pointer, so using it panics", name)
			case f.Type.Kind() == reflect.Struct:
				walk(name, recv.Elem().Field(i))
			case f.Type.Kind() == reflect.Pointer && f.Type.Elem().Kind() == reflect.Struct:
				walk(name, recv.Elem().Field(i))
			default:
				t.Errorf("%s: a field of kind %s, not a resource", name, f.Type.Kind())
			}
		}
	}
	root := reflect.ValueOf(&zero).Elem()
	for i := range root.NumField() {
		if f := root.Type().Field(i); f.IsExported() {
			walk(f.Name, root.Field(i))
		}
	}
	for _, name := range []string{"Emails.Send", "Emails.All", "Contacts.Topics.List", "Segments.Contacts.Add", "Webhooks.Deliveries.Replay", "Suppressions.Delete"} {
		if !called[name] {
			t.Errorf("%s was not called: the walk missed it", name)
		}
	}
	// The operations with real arguments, too.
	for _, oc := range operationCases {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked: %v", oc.op, r)
				}
			}()
			if err := oc.run(ctx, &zero); !isNoClient(err) {
				t.Errorf("%s: want missing_api_key naming NewClient, got %v", oc.op, err)
			}
		}()
	}
}

// isNoClient says err is the error of a call on a Client that NewClient did not make.
func isNoClient(err error) bool {
	var apiErr *isent.Error
	return errors.As(err, &apiErr) && apiErr.Name == isent.ErrorNameMissingAPIKey && strings.Contains(apiErr.Message, "NewClient")
}

// callWithZeroArgs calls a method with a context and the zero value of every other argument, and returns its error:
// the last result, or the first error an iter.Seq2 yields. A panic is a test failure.
func callWithZeroArgs(t *testing.T, name string, m reflect.Value) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panicked: %v", name, r)
		}
	}()
	mt := m.Type()
	contextType := reflect.TypeFor[context.Context]()
	errorType := reflect.TypeFor[error]()
	var args []reflect.Value
	for i := range mt.NumIn() {
		if mt.IsVariadic() && i == mt.NumIn()-1 {
			break
		}
		if in := mt.In(i); in == contextType {
			args = append(args, reflect.ValueOf(ctx))
		} else {
			args = append(args, reflect.Zero(in))
		}
	}
	out := m.Call(args)
	if n := len(out); n > 0 && mt.Out(n-1) == errorType {
		err, _ = out[n-1].Interface().(error)
		return err
	}
	// An All iterator: func(yield func(T, error) bool).
	if len(out) == 1 && mt.Out(0).Kind() == reflect.Func && mt.Out(0).NumIn() == 1 {
		yieldType := mt.Out(0).In(0)
		if yieldType.Kind() == reflect.Func && yieldType.NumIn() == 2 && yieldType.In(1) == errorType {
			yield := reflect.MakeFunc(yieldType, func(in []reflect.Value) []reflect.Value {
				err, _ = in[1].Interface().(error)
				return []reflect.Value{reflect.ValueOf(false)}
			})
			out[0].Call([]reflect.Value{yield})
			return err
		}
	}
	t.Errorf("%s: a method that returns neither an error nor an iterator: %s", name, mt)
	return nil
}

func TestSimulateEmail(t *testing.T) {
	s := newStub(t, reply{Body: `{
		"id":"em_test_1","preview":{"subject":"Hello","text":"Hi Amira","html":null},
		"event":{"type":"email.delivered","created_at":"2026-01-01T00:00:00Z","data":{"email_id":"em_test_1"}}
	}`})
	result, err := s.client().Emails.Simulate(ctx, isent.SimulateEmailParams{
		From: "sender@example.org", To: []string{"to@example.org"}, Subject: "Hello",
		Text: isent.String("Hi Amira"), Event: isent.EventEmailDelivered,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "em_test_1" || result.Preview.Text == nil || *result.Preview.Text != "Hi Amira" ||
		result.Preview.HTML != nil || result.Event.Type != isent.EventEmailDelivered ||
		result.Event.CreatedAt.IsZero() || result.Event.Data["email_id"] != result.ID {
		t.Fatalf("unexpected simulation: %+v", result)
	}
}
