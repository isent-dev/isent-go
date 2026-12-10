// Package isent is the official Go SDK for the isent email API (https://isent.dev).
//
// Make a client once and reuse it; it is safe for concurrent use:
//
//	client := isent.NewClient(isent.WithAPIKey("is_live_...")) // or set ISENT_API_KEY
//
//	sent, err := client.Emails.Send(ctx, isent.SendEmailParams{
//		From:    "Acme <hello@mail.acme.com>",
//		To:      []string{"amira@example.com"},
//		Subject: isent.String("Welcome to Acme"),
//		HTML:    isent.String("<p>Thanks for signing up.</p>"),
//	})
//
// Every method takes a context.Context first and RequestOption values last (WithIdempotencyKey, WithHeader,
// WithTimeout, WithMaxRetries, WithResponse). Failures are *Error values; branch on their Name. A Client that
// NewClient did not make (var client isent.Client) never panics: every call, on a nested resource such as
// client.Contacts.Topics too, fails with an *Error named missing_api_key.
//
// The client retries safe requests (GETs, and sends with an Idempotency-Key, which emails.send, emails.batch and
// events.send always carry) on 429, 5xx and network errors, honouring retry-after. Lists with pages have an All
// method that returns an iter.Seq2 over every item.
//
// Webhook verification is in the isent.dev/go/webhooks package.
package isent
