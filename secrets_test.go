package isent_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	isent "isent.dev/go"
)

// stringForms prints v every way a secret could leak: fmt verbs, Println, and both slog handlers.
func stringForms(v any) []string {
	var forms []string
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x", "%T %v"} {
		forms = append(forms, fmt.Sprintf(format, v))
	}
	forms = append(forms, fmt.Sprint(v), fmt.Sprintln(v), fmt.Sprintf("%v", []any{v}), fmt.Sprintf("%+v", map[string]any{"v": v}))
	for _, newHandler := range []func(*bytes.Buffer) slog.Handler{
		func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
		func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
	} {
		var b bytes.Buffer
		slog.New(newHandler(&b)).Info("created", "value", v)
		forms = append(forms, b.String())
	}
	return forms
}

func assertRedacted(t *testing.T, v any, secret string) {
	t.Helper()
	for _, shown := range stringForms(v) {
		if strings.Contains(shown, secret) {
			t.Errorf("a string form shows the secret: %s", shown)
		}
	}
	if s := fmt.Sprintf("%+v", v); !strings.Contains(s, "[redacted]") {
		t.Errorf("%%+v = %s, want [redacted]", s)
	}
}

func TestAPIKeyCreatedRedactsTheToken(t *testing.T) {
	wire := `{"object":"api_key","id":"key_1","name":"CI","token_prefix":"is_live_SECR","permission":"full_access",` +
		`"domain_id":null,"last_used_at":null,"created_at":"2026-01-01T00:00:00Z","token":"is_live_SECRET123"}`
	var key isent.APIKeyCreated
	if err := json.Unmarshal([]byte(wire), &key); err != nil {
		t.Fatal(err)
	}
	if key.Token != "is_live_SECRET123" {
		t.Fatalf("Token = %q", key.Token)
	}
	for _, v := range []any{key, &key} {
		assertRedacted(t, v, "SECRET123")
	}
	if s := fmt.Sprintf("%+v", key); !strings.Contains(s, "key_1") || !strings.Contains(s, "Token:[redacted]") {
		t.Errorf("%%+v = %s", s)
	}
	if s := fmt.Sprintf("%#v", key); !strings.HasPrefix(s, "isent.APIKeyCreated{") {
		t.Errorf("%%#v = %s", s)
	}
	if key.String() != fmt.Sprint(key) || key.GoString() != fmt.Sprintf("%#v", key) {
		t.Error("String and GoString differ from fmt")
	}
	out, err := json.Marshal(key)
	if err != nil || !strings.Contains(string(out), `"token":"is_live_SECRET123"`) {
		t.Errorf("json.Marshal = %s, %v; want the real token", out, err)
	}
}

func TestWebhookWithSecretRedactsTheSigningSecret(t *testing.T) {
	wire := `{"object":"webhook","id":"wh_1","url":"https://example.com/hook","description":null,` +
		`"events":["email.sent"],"status":"enabled","failing_since":null,"created_at":"2026-01-01T00:00:00Z",` +
		`"signing_secret":"whsec_TOPSECRET"}`
	var hook isent.WebhookWithSecret
	if err := json.Unmarshal([]byte(wire), &hook); err != nil {
		t.Fatal(err)
	}
	if hook.SigningSecret != "whsec_TOPSECRET" {
		t.Fatalf("SigningSecret = %q", hook.SigningSecret)
	}
	for _, v := range []any{hook, &hook} {
		assertRedacted(t, v, "TOPSECRET")
	}
	if s := fmt.Sprintf("%#v", hook); !strings.HasPrefix(s, "isent.WebhookWithSecret{") || !strings.Contains(s, "wh_1") {
		t.Errorf("%%#v = %s", s)
	}
	if hook.String() != fmt.Sprint(hook) || hook.GoString() != fmt.Sprintf("%#v", hook) {
		t.Error("String and GoString differ from fmt")
	}
	out, err := json.Marshal(hook)
	if err != nil || !strings.Contains(string(out), `"signing_secret":"whsec_TOPSECRET"`) {
		t.Errorf("json.Marshal = %s, %v; want the real secret", out, err)
	}
}

func TestClientNeverPrintsItsAPIKey(t *testing.T) {
	c := isent.NewClient(isent.WithAPIKey("is_live_CLIENTKEY"), isent.WithHeader("X-Team", "a"))
	for _, v := range []any{c, *c, c.Emails, &c.Emails, c.Webhooks, c.Webhooks.Deliveries, &c.Contacts.Topics} {
		for _, shown := range stringForms(v) {
			if strings.Contains(shown, "CLIENTKEY") {
				t.Errorf("a string form shows the API key: %s", shown)
			}
		}
	}
	if s := c.String(); !strings.Contains(s, isent.DefaultBaseURL) || !strings.Contains(s, "[redacted]") {
		t.Errorf("String() = %s", s)
	}
	if s := c.GoString(); !strings.HasPrefix(s, "&isent.Client{") {
		t.Errorf("GoString() = %s", s)
	}
}
