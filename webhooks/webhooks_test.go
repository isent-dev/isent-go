package webhooks_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	isent "isent.dev/go"
	"isent.dev/go/webhooks"
)

type vectorFile struct {
	Secret    string   `json:"secret"`
	Tolerance int      `json:"tolerance"`
	Cases     []vector `json:"cases"`
}

type vector struct {
	Name    string            `json:"name"`
	Payload string            `json:"payload"`
	Headers map[string]string `json:"headers"`
	Now     int64             `json:"now"`
	Expect  string            `json:"expect"`
}

func loadVectors(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("../tests/contract/webhook-vectors.json")
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("shared webhook vectors are excluded from the published Go module")
		}
		t.Fatalf("reading the shared vectors: %v", err)
	}
	var v vectorFile
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Cases) == 0 {
		t.Fatal("no vectors")
	}
	return v
}

func header(m map[string]string) http.Header {
	h := http.Header{}
	for k, v := range m {
		h.Set(k, v)
	}
	return h
}

func clock(unix int64) webhooks.Option {
	return webhooks.WithClock(func() time.Time { return time.Unix(unix, 0) })
}

// reference signs with crypto/hmac directly, independent of the package.
func reference(secret, id, timestamp, payload string) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "." + payload))
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestSharedVectors(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.Cases {
		t.Run(c.Name, func(t *testing.T) {
			event, err := webhooks.Verify([]byte(c.Payload), header(c.Headers), v.Secret,
				clock(c.Now), webhooks.WithTolerance(time.Duration(v.Tolerance)*time.Second))
			if c.Expect == "valid" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				var head struct {
					Type string `json:"type"`
				}
				_ = json.Unmarshal([]byte(c.Payload), &head)
				if string(event.EventType()) != head.Type {
					t.Errorf("type %s, want %s", event.EventType(), head.Type)
				}
				return
			}
			var verr *webhooks.VerificationError
			if !errors.As(err, &verr) {
				t.Fatalf("want a *VerificationError (%s), got %v", c.Expect, err)
			}
			if string(verr.Reason) != c.Expect {
				t.Errorf("reason %s, want %s", verr.Reason, c.Expect)
			}
		})
	}
}

func TestSignMatchesReference(t *testing.T) {
	v := loadVectors(t)
	payload := []byte(v.Cases[0].Payload)
	ts := time.Unix(1764720000, 0)
	got, err := webhooks.Sign("msg_1", ts, payload, v.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if want := reference(v.Secret, "msg_1", "1764720000", string(payload)); got != want {
		t.Errorf("Sign = %s, want %s", got, want)
	}
	// The first valid vector's signature, from the shared file.
	if got, _ := webhooks.Sign(v.Cases[0].Headers["webhook-id"], ts, payload, v.Secret); got != v.Cases[0].Headers["webhook-signature"] {
		t.Errorf("Sign = %s, want the vector's %s", got, v.Cases[0].Headers["webhook-signature"])
	}
}

const secret = "whsec_c2VjcmV0LWZvci10ZXN0cw=="

func signed(t *testing.T, payload string, at time.Time) http.Header {
	t.Helper()
	h, err := webhooks.SignedHeader("msg_test", at, []byte(payload), secret)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

const contactPayload = `{"type":"contact.updated","created_at":"2027-01-15T08:00:00.000Z","data":{"object":"contact","id":"ct_1",
"email":"a@x.dev","first_name":"Amira","last_name":null,"unsubscribed":false,"properties":{"plan_tier":"pro","signupSource":"ads"},
"created_at":"2027-01-01T00:00:00.000Z","updated_at":"2027-01-15T08:00:00.000Z"}}`

func TestVerifyDecodesTypedEvent(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	event, err := webhooks.Verify([]byte(contactPayload), signed(t, contactPayload, now), secret, webhooks.WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := event.(*webhooks.ContactUpdatedEvent)
	if !ok {
		t.Fatalf("got %T", event)
	}
	if e.Type != isent.EventContactUpdated || e.Data.ID != "ct_1" || e.Data.LastName != nil || *e.Data.FirstName != "Amira" {
		t.Errorf("unexpected event %+v", e)
	}
	if e.Data.Properties["signupSource"] != "ads" || e.Data.Properties["plan_tier"] != "pro" {
		t.Errorf("properties keys must be kept: %v", e.Data.Properties)
	}
	if !e.EventTime().Equal(time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("EventTime %v", e.EventTime())
	}
}

func TestVerifyEmailEvents(t *testing.T) {
	now := time.Now()
	payload := `{"type":"email.bounced","created_at":"2026-12-03T00:00:00.000Z","data":{"email_id":"em_1","from":"a@x.dev",
"to":["b@x.dev"],"subject":"Hi","tags":[{"name":"k","value":"v"}],"broadcast_id":null,"created_at":"2026-12-02T23:59:58.000Z",
"event":{"bounceType":"Permanent","bounceSubType":"NoEmail","recipients":["b@x.dev"],"diagnostic":"550 5.1.1 user unknown"}}}`
	event, err := webhooks.Verify([]byte(payload), signed(t, payload, now), secret)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := event.(*webhooks.EmailBouncedEvent)
	if !ok {
		t.Fatalf("got %T", event)
	}
	if e.Data.EmailID != "em_1" || e.Data.Event.BounceType != "Permanent" || e.Data.Event.Diagnostic == "" ||
		e.Data.Tags[0].Name != "k" || e.Data.BroadcastID != nil {
		t.Errorf("unexpected event %+v", e.Data)
	}

	received := `{"type":"email.received","created_at":"2026-12-03T00:00:00.000Z","data":{"email_id":"em_2","inbox_id":null,
"thread_id":"th_1","from":"z@x.dev","to":["s@acme.com"],"cc":[],"subject":"Hi","message_id":"<a@b>",
"attachments":[{"filename":"a.pdf","content_type":"application/pdf","size":"1024"}],"created_at":"2026-12-03T00:00:00.000Z"}}`
	event, err = webhooks.Verify([]byte(received), signed(t, received, now), secret)
	if err != nil {
		t.Fatal(err)
	}
	r := event.(*webhooks.EmailReceivedEvent)
	if r.Data.Attachments[0].Size != 1024 || *r.Data.ThreadID != "th_1" || r.Data.InboxID != nil {
		t.Errorf("unexpected event %+v", r.Data)
	}
}

func TestEveryEventType(t *testing.T) {
	for _, typ := range isent.WebhookEventTypes {
		event, err := webhooks.ParseEvent([]byte(`{"type":"` + string(typ) + `","created_at":"2026-01-01T00:00:00Z","data":{}}`))
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if event.EventType() != typ {
			t.Errorf("%s: EventType %s", typ, event.EventType())
		}
		if _, unknown := event.(*webhooks.UnknownEvent); unknown {
			t.Errorf("%s decodes as an unknown event", typ)
		}
	}
	event, err := webhooks.ParseEvent([]byte(`{"type":"email.teleported","created_at":"2026-01-01T00:00:00Z","data":{"x":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := event.(*webhooks.UnknownEvent)
	if !ok || u.Type != "email.teleported" || string(u.Data) != `{"x":1}` {
		t.Errorf("unknown event: %T %+v", event, event)
	}
}

func TestVerifyFailures(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := webhooks.WithClock(func() time.Time { return now })
	good := signed(t, contactPayload, now)

	cases := []struct {
		name    string
		payload string
		header  func() http.Header
		secret  string
		reason  webhooks.Reason
	}{
		{"no id", contactPayload, func() http.Header { h := good.Clone(); h.Del("Webhook-Id"); return h }, secret, webhooks.ReasonMissingHeaders},
		{"no timestamp", contactPayload, func() http.Header { h := good.Clone(); h.Del("Webhook-Timestamp"); return h }, secret, webhooks.ReasonMissingHeaders},
		{"blank signature", contactPayload, func() http.Header { h := good.Clone(); h.Set("Webhook-Signature", " "); return h }, secret, webhooks.ReasonMissingHeaders},
		{"timestamp not digits", contactPayload, func() http.Header { h := good.Clone(); h.Set("Webhook-Timestamp", "-5"); return h }, secret, webhooks.ReasonInvalidTimestamp},
		{"timestamp in ms", contactPayload, func() http.Header { h := good.Clone(); h.Set("Webhook-Timestamp", "1800000000000"); return h }, secret, webhooks.ReasonTimestampTooNew},
		{"bad secret", contactPayload, func() http.Header { return good }, "whsec_!!!", webhooks.ReasonInvalidSecret},
		{"empty secret", contactPayload, func() http.Header { return good }, "", webhooks.ReasonInvalidSecret},
		{"garbage signature", contactPayload, func() http.Header { h := good.Clone(); h.Set("Webhook-Signature", "v1,@@@ v1, nonsense"); return h }, secret, webhooks.ReasonInvalidSignature},
		{"not JSON", "nope", func() http.Header { return signed(t, "nope", now) }, secret, webhooks.ReasonInvalidPayload},
		{"no type", `{"data":{}}`, func() http.Header { return signed(t, `{"data":{}}`, now) }, secret, webhooks.ReasonInvalidPayload},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := webhooks.Verify([]byte(c.payload), c.header(), c.secret, at)
			var verr *webhooks.VerificationError
			if !errors.As(err, &verr) || verr.Reason != c.reason {
				t.Fatalf("want %s, got %v", c.reason, err)
			}
			if !strings.Contains(err.Error(), string(c.reason)) {
				t.Errorf("message %q", err.Error())
			}
		})
	}
}

func TestSignatureInSeveralHeaderValues(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	h := signed(t, contactPayload, now)
	sig := h.Get("Webhook-Signature")
	h.Del("Webhook-Signature")
	h.Add("Webhook-Signature", "v1,AAAA")
	h.Add("Webhook-Signature", sig)
	if _, err := webhooks.Verify([]byte(contactPayload), h, secret, webhooks.WithClock(func() time.Time { return now })); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsDuplicateIdAndTimestampHeaders(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := webhooks.WithClock(func() time.Time { return now })
	base := signed(t, contactPayload, now)

	dupID := base.Clone()
	fullID := dupID.Get("Webhook-Id")
	dupID.Del("Webhook-Id")
	dupID.Add("Webhook-Id", fullID[:4])
	dupID.Add("Webhook-Id", fullID[4:])
	var verr *webhooks.VerificationError
	if _, err := webhooks.Verify([]byte(contactPayload), dupID, secret, at); !errors.As(err, &verr) || verr.Reason != webhooks.ReasonInvalidSignature {
		t.Fatalf("duplicate Webhook-Id: want invalid_signature, got %v", err)
	}

	mixedCaseID := http.Header{
		"Webhook-Id":        {fullID[:4]},
		"webhook-id":        {fullID[4:]},
		"Webhook-Timestamp": {base.Get("Webhook-Timestamp")},
		"Webhook-Signature": {base.Get("Webhook-Signature")},
	}
	if _, err := webhooks.Verify([]byte(contactPayload), mixedCaseID, secret, at); !errors.As(err, &verr) || verr.Reason != webhooks.ReasonInvalidSignature {
		t.Fatalf("mixed-case duplicate Webhook-Id: want invalid_signature, got %v", err)
	}

	dupTS := base.Clone()
	ts := dupTS.Get("Webhook-Timestamp")
	dupTS.Del("Webhook-Timestamp")
	dupTS.Add("Webhook-Timestamp", ts[:5])
	dupTS.Add("Webhook-Timestamp", ts[5:])
	if _, err := webhooks.Verify([]byte(contactPayload), dupTS, secret, at); !errors.As(err, &verr) || verr.Reason != webhooks.ReasonInvalidTimestamp {
		t.Fatalf("duplicate Webhook-Timestamp: want invalid_timestamp, got %v", err)
	}

	coalescedID := base.Clone()
	coalescedID.Set("Webhook-Id", "msg_1, msg_2")
	if _, err := webhooks.Verify([]byte(contactPayload), coalescedID, secret, at); !errors.As(err, &verr) || verr.Reason != webhooks.ReasonInvalidSignature {
		t.Fatalf("coalesced Webhook-Id: want invalid_signature, got %v", err)
	}

	coalescedSig := base.Clone()
	coalescedSig.Set("Webhook-Signature", "v1,AAAA, "+base.Get("Webhook-Signature"))
	if _, err := webhooks.Verify([]byte(contactPayload), coalescedSig, secret, at); err != nil {
		t.Fatalf("coalesced Webhook-Signature rotation: unexpected error %v", err)
	}
}

func TestLowercaseHeaderMap(t *testing.T) {
	v := loadVectors(t)
	c := v.Cases[0]
	h := http.Header{}
	for k, val := range c.Headers {
		h[k] = []string{val} // not canonicalized, as a hand-built map would be
	}
	if _, err := webhooks.Verify([]byte(c.Payload), h, v.Secret, clock(c.Now)); err != nil {
		t.Fatal(err)
	}
}

func TestToleranceOption(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	h := signed(t, contactPayload, now.Add(-time.Hour))
	v, err := webhooks.NewVerifier(secret, webhooks.WithClock(func() time.Time { return now }), webhooks.WithTolerance(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify([]byte(contactPayload), h); err != nil {
		t.Fatal(err)
	}
}

func TestSignRejectsBadSecret(t *testing.T) {
	if _, err := webhooks.Sign("id", time.Now(), nil, "whsec_%%"); err == nil {
		t.Fatal("want an error")
	}
	if _, err := webhooks.SignedHeader("id", time.Now(), nil, "whsec_%%"); err == nil {
		t.Fatal("want an error")
	}
}

func TestMiddleware(t *testing.T) {
	v, err := webhooks.NewVerifier(secret)
	if err != nil {
		t.Fatal(err)
	}
	var seen webhooks.Event
	var body []byte
	handler := v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = webhooks.EventFromContext(r.Context())
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodPost, "/hooks", strings.NewReader(contactPayload))
	req.Header = signed(t, contactPayload, time.Now())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if _, ok := seen.(*webhooks.ContactUpdatedEvent); !ok {
		t.Errorf("event %T", seen)
	}
	if string(body) != contactPayload {
		t.Errorf("the body must stay readable")
	}

	seen = nil
	req = httptest.NewRequest(http.MethodPost, "/hooks", strings.NewReader(contactPayload))
	req.Header = signed(t, `{"other":1}`, time.Now())
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || seen != nil || !strings.Contains(rec.Body.String(), "invalid_signature") {
		t.Errorf("tampered: status %d, body %q, reached next: %v", rec.Code, rec.Body, seen != nil)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hooks", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: status %d", rec.Code)
	}
}

func TestMiddlewareBodyLimit(t *testing.T) {
	v, _ := webhooks.NewVerifier(secret, webhooks.WithMaxBodyBytes(10))
	handler := v.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("next must not run") }))
	req := httptest.NewRequest(http.MethodPost, "/hooks", bytes.NewReader(make([]byte, 11)))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status %d", rec.Code)
	}
}

func TestHandler(t *testing.T) {
	v, _ := webhooks.NewVerifier(secret)
	var got webhooks.Event
	handler := v.Handler(func(_ http.ResponseWriter, _ *http.Request, event webhooks.Event) { got = event })
	req := httptest.NewRequest(http.MethodPost, "/hooks", strings.NewReader(contactPayload))
	req.Header = signed(t, contactPayload, time.Now())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || got == nil {
		t.Errorf("status %d, event %v", rec.Code, got)
	}
}

func TestEventFromContextWithoutMiddleware(t *testing.T) {
	if _, ok := webhooks.EventFromContext(httptest.NewRequest(http.MethodPost, "/", nil).Context()); ok {
		t.Error("want no event")
	}
}

func TestVerifierNeverPrintsItsKey(t *testing.T) {
	// The base64 of "verifier-key-bytes", so both the secret and its decoded bytes are checked.
	secret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("verifier-key-bytes"))
	v, err := webhooks.NewVerifier(secret)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%x", "%d"} {
		for _, value := range []any{v, *v} {
			shown := fmt.Sprintf(format, value)
			if strings.Contains(shown, "verifier-key") || strings.Contains(shown, "7665726966696572") ||
				strings.Contains(shown, secret[6:]) || strings.Contains(shown, "118 101 114") {
				t.Errorf("%s shows the key: %s", format, shown)
			}
		}
	}
	if !strings.Contains(v.String(), "[redacted]") || !strings.Contains(v.GoString(), "[redacted]") {
		t.Errorf("String() = %s, GoString() = %s", v.String(), v.GoString())
	}
}

// A Verifier not made with NewVerifier has no key: it refuses every request (an empty HMAC key would accept a
// signature anyone can make) instead of panicking.
func TestZeroValueVerifier(t *testing.T) {
	body := []byte(`{"type":"email.sent","created_at":"2026-01-01T00:00:00Z","data":{}}`)
	now := time.Now()
	mac := hmac.New(sha256.New, nil)
	_, _ = fmt.Fprintf(mac, "msg_1.%d.%s", now.Unix(), body)
	h := http.Header{}
	h.Set("Webhook-Id", "msg_1")
	h.Set("Webhook-Timestamp", fmt.Sprint(now.Unix()))
	h.Set("Webhook-Signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))

	for name, v := range map[string]*webhooks.Verifier{"zero value": {}, "nil": nil} {
		_, err := v.Verify(body, h)
		var verr *webhooks.VerificationError
		if !errors.As(err, &verr) || verr.Reason != webhooks.ReasonInvalidSecret {
			t.Errorf("%s: want invalid_secret, got %v", name, err)
		}
		rec := httptest.NewRecorder()
		v.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Errorf("%s: the handler ran", name)
		})).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
	if got := fmt.Sprint(webhooks.Verifier{}); !strings.Contains(got, "redacted") {
		t.Errorf("printed %q", got)
	}
}
