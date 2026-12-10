package isent

import (
	"fmt"
	"log/slog"
	"strings"
)

// redacted stands in for a secret in every string form.
const redacted = "[redacted]"

// Secrets never appear in string forms: the client's API key, a new API key's Token and a webhook's SigningSecret
// print as [redacted] with every fmt verb (%v, %+v, %#v, %s, %q, %d ...), in Println and in log/slog output. The
// fields themselves and encoding/json keep the real value.

// apiKeyCreatedShown is APIKeyCreated as it prints: the same fields, without the token.
type apiKeyCreatedShown struct {
	APIKey
	Token string `json:"token"`
}

func (k APIKeyCreated) shown() apiKeyCreatedShown {
	return apiKeyCreatedShown{APIKey: k.APIKey, Token: redacted}
}

// Format prints the key with its Token redacted, for every verb.
func (k APIKeyCreated) Format(f fmt.State, verb rune) {
	formatShown(f, verb, k.shown(), "isent.apiKeyCreatedShown", "isent.APIKeyCreated")
}

// String returns the key with its Token redacted.
func (k APIKeyCreated) String() string { return fmt.Sprint(k) }

// GoString returns the key as Go syntax, with its Token redacted.
func (k APIKeyCreated) GoString() string { return fmt.Sprintf("%#v", k) }

// LogValue logs the key with its Token redacted (log/slog).
func (k APIKeyCreated) LogValue() slog.Value { return slog.AnyValue(k.shown()) }

// webhookWithSecretShown is WebhookWithSecret as it prints: the same fields, without the secret.
type webhookWithSecretShown struct {
	Webhook
	SigningSecret string `json:"signing_secret"`
}

func (w WebhookWithSecret) shown() webhookWithSecretShown {
	return webhookWithSecretShown{Webhook: w.Webhook, SigningSecret: redacted}
}

// Format prints the endpoint with its SigningSecret redacted, for every verb.
func (w WebhookWithSecret) Format(f fmt.State, verb rune) {
	formatShown(f, verb, w.shown(), "isent.webhookWithSecretShown", "isent.WebhookWithSecret")
}

// String returns the endpoint with its SigningSecret redacted.
func (w WebhookWithSecret) String() string { return fmt.Sprint(w) }

// GoString returns the endpoint as Go syntax, with its SigningSecret redacted.
func (w WebhookWithSecret) GoString() string { return fmt.Sprintf("%#v", w) }

// LogValue logs the endpoint with its SigningSecret redacted (log/slog).
func (w WebhookWithSecret) LogValue() slog.Value { return slog.AnyValue(w.shown()) }

// formatShown prints the redacted copy with the caller's verb and flags; %#v names the public type.
func formatShown(f fmt.State, verb rune, shown any, from, to string) {
	out := fmt.Sprintf(fmt.FormatString(f, verb), shown)
	if verb == 'v' && f.Flag('#') {
		out = strings.Replace(out, from, to, 1)
	}
	_, _ = f.Write([]byte(out))
}

// Format prints the client without its API key or headers, for every verb.
func (c Client) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		_, _ = fmt.Fprintf(f, "&isent.Client{BaseURL:%q, APIKey:%q}", c.baseURL(), redacted)
		return
	}
	_, _ = fmt.Fprintf(f, "isent.Client{BaseURL: %s, APIKey: %s}", c.baseURL(), redacted)
}

// baseURL is the client's base URL; empty for a zero-value Client.
func (c Client) baseURL() string {
	if c.cfg == nil {
		return ""
	}
	return c.cfg.baseURL
}

// String returns the client's base URL, without its API key.
func (c Client) String() string { return fmt.Sprint(c) }

// GoString returns the client as Go syntax, without its API key.
func (c Client) GoString() string { return fmt.Sprintf("%#v", c) }

// LogValue logs the client without its API key (log/slog).
func (c Client) LogValue() slog.Value {
	return slog.GroupValue(slog.String("base_url", c.baseURL()), slog.String("api_key", redacted))
}
