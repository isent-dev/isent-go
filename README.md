# isent for Go

The official Go SDK for the [isent](https://isent.dev) email API.

- Standard library only: no third-party dependencies.
- Every API operation, with typed params and models, a `context.Context` first and functional options last.
- Automatic idempotency keys, safe retries and a timeout.
- `iter.Seq2` pagination, attachment helpers, and webhook verification with an `http.Handler` middleware.

Requires Go 1.25 or later.

## Install

```sh
go get isent.dev/go
```

The module is `isent.dev/go` and the package is `isent`. Its source is in [`isent-dev/isent-go`](https://github.com/isent-dev/isent-go); releases are tagged `vX.Y.Z`.

## Quickstart

```go
package main

import (
	"context"
	"fmt"
	"log"

	isent "isent.dev/go"
)

func main() {
	client := isent.NewClient(isent.WithAPIKey("is_live_...")) // or set ISENT_API_KEY and call isent.NewClient()

	sent, err := client.Emails.Send(context.Background(), isent.SendEmailParams{
		From:    "Acme <hello@mail.acme.com>",
		To:      []string{"amira@example.com"},
		Subject: isent.String("Welcome to Acme"),
		HTML:    isent.String("<p>Thanks for signing up.</p>"),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(sent.ID)
}
```

Keep your API key on the server. Test keys (`is_test_...`) work the same way as live keys (`is_live_...`). Make one
client and reuse it: it is safe for concurrent use.

`To`, `Cc`, `Bcc` and `ReplyTo` are `[]string` (up to 50 addresses each, `"amira@example.com"` or
`"Amira <amira@example.com>"`), always sent as JSON arrays: one recipient is `[]string{"amira@example.com"}`.

`Subject`, `HTML` and `Text` are pointers, like the SDK's other optional strings: nil leaves them out (a template
supplies them, or the API says what is missing), and `isent.String("")` sends `""`, also as an empty override of a
template's value. `From` and `ScheduledAt` are left out when empty.

`Emails.Batch` takes `[]isent.BatchEmailParams`: the same fields without `Attachments` and `ScheduledAt`, which the API
refuses in a batch. Send emails with attachments or a schedule one by one with `Emails.Send`.

With an unrestricted test-mode key, call `client.Emails.Simulate(ctx, params)` with
`isent.SimulateEmailParams` to render a preview and return an unsigned webhook fixture. Choose
`isent.EventEmailDelivered`, `isent.EventEmailBounced`, `isent.EventEmailComplained` or `isent.EventEmailReceived`.
The simulation sends and stores no email.

## Configuration

```go
client := isent.NewClient(
	isent.WithAPIKey("is_live_..."),                    // default: the ISENT_API_KEY environment variable
	isent.WithBaseURL("https://api.isent.dev/v1"),      // default: ISENT_BASE_URL, else this URL
	isent.WithTimeout(30*time.Second),                  // per attempt, reading the answer included
	isent.WithMaxRetries(2),                            // retries after the first attempt
	isent.WithHTTPClient(&http.Client{Transport: tr}),  // default: http.DefaultClient
	isent.WithHeader("X-Team", "growth"),               // sent with every request
)
```

Every method takes `context.Context` first and request options last:

| Option | Effect on one call |
|---|---|
| `isent.WithIdempotencyKey(key)` | The `Idempotency-Key` of `Emails.Send`, `Emails.Batch` and `Events.Send` |
| `isent.WithHeader(key, value)` | An extra request header |
| `isent.WithTimeout(d)` | The time per attempt, instead of the client's |
| `isent.WithMaxRetries(n)` | The number of retries, instead of the client's |
| `isent.WithResponse(&resp)` | Stores the HTTP status, headers and request id in `resp` |

Without a key, `NewClient` still returns a client, and every call fails with an `*isent.Error` named
`missing_api_key`. So does every call on a `Client` that `NewClient` did not make, such as `var client isent.Client`,
nested resources included (`client.Contacts.Topics.List`): it never panics.

### Resources

`client.Emails`, `ReceivedEmails` (with `ReceivedEmails.Attachments`), `Domains`, `APIKeys`, `Contacts` (with `Contacts.Topics`),
`Segments` (with `Segments.Contacts`),
`Topics`, `Broadcasts`, `Templates`, `Events`, `Webhooks` (with `Webhooks.Deliveries`) and `Suppressions`. Methods
follow the API reference: `List`, `Create`, `Get`, `Update`, `Delete`, and actions such as `Emails.Cancel`,
`Domains.Verify`, `Templates.Publish`, `Broadcasts.Send` and `Webhooks.RotateSecret`.

The resources are struct values (`isent.EmailsService`, `isent.ContactTopicsService`, ...), not pointers. To hand one
to a function, pass its address, which shares the client: `syncContacts(&client.Contacts)`.

### Optional fields

In the other params, every optional field can be left out, and can also send its empty value whenever the API
accepts it:

- Optional strings and booleans the API accepts as `""` or `false` are pointers: nil leaves them out, and
  `isent.String("")` or `isent.Bool(false)` sends the value (also `isent.Int` and `isent.Ptr`). For example
  `isent.UpdateTemplateParams{HTML: isent.String(""), Text: isent.Value("Hi")}` makes a template text-only.
- Optional lists and maps are left out when nil and sent as `[]` or `{}` when empty but not nil:
  `isent.UpdateTemplateParams{Variables: []isent.TemplateVariable{}}` clears the variables.
- Fields that also take `null` are `isent.Nullable[T]`: `isent.Value(x)` sets them (`isent.Value("")` included),
  `isent.Null[T]()` sends `null`, and the zero value leaves them out.
- Fields that cannot be empty (names with a minimum length, enums, patterned values such as an alias) stay plain
  values, left out when empty.

`zero_values_test.go` checks this against the OpenAPI document for every request field; an email's `From` and
`ScheduledAt`, left out when empty, are its listed exceptions.

```go
client.Contacts.Update(ctx, "amira@example.com", isent.UpdateContactParams{
	FirstName: isent.Value("Amira"),
	LastName:  isent.Null[string](), // clears last_name
})
```

Free-form maps (contact `Properties`, email `Headers`, template `Variables`, segment `Filter`, event `Payload`) are
sent and returned with their keys exactly as they are.

## Errors

Every failure is an `*isent.Error`. Branch on `Name`, not on the message:

```go
_, err := client.Domains.Get(ctx, "dom_123")
var apiErr *isent.Error
if errors.As(err, &apiErr) {
	switch apiErr.Name {
	case isent.ErrorNameNotFound:
		// ...
	case isent.ErrorNameRateLimitExceeded:
		log.Println("retry after", apiErr.Header.Get("Retry-After"))
	default:
		log.Println(apiErr.Name, apiErr.StatusCode, apiErr.Message, apiErr.RequestID)
	}
}
```

| Field | |
|---|---|
| `Name` | The API's error name (`validation_error`, `not_found`, `rate_limit_exceeded`, ...); a name added later is kept as it is |
| `Message` | What went wrong, for people |
| `StatusCode` | The HTTP status; 0 when no answer arrived |
| `RequestID` | The request id (`x-request-id`, else `x-vercel-id`), for support |
| `Header` | The error response's headers |
| `Err` | The cause, for `errors.Is(err, context.Canceled)` and the like |

The SDK sets these names itself:

- `missing_api_key`: the client has no key.
- `network_error`: the request could not be sent, or the connection dropped.
- `timeout`: no complete answer within the timeout, or the context's deadline passed.
- `aborted`: the context was canceled.
- `invalid_attachment`: an attachment could not be read.
- `unknown_error`: the API answered with something that is not the usual JSON. The client never follows a
  redirect (the API key would go along), whatever `WithHTTPClient` says: a 3xx answer is an `unknown_error` with its
  status.
- `validation_error` with `StatusCode` 0: an id is empty, `.` or `..`, which would reach another endpoint once the URL
  is normalised; nothing was sent.

## Retries

The client retries a request only when that is safe: GETs, and the sends that carry an `Idempotency-Key`
(`Emails.Send`, `Emails.Batch`, `Events.Send`). It retries on 429, on 5xx answers other than 501, on network errors
and on attempt timeouts, up to `WithMaxRetries` times (default 2).

Between attempts it waits for `retry-after` (seconds or an HTTP date). A `retry-after` over 60 seconds is not waited
for: the error is returned at once. Without the header it waits a random time below 0.5 s, 1 s, 2 s, ... capped at
8 s (full jitter). A canceled context stops the waiting.

## Idempotency

`Emails.Send`, `Emails.Batch` and `Events.Send` always carry an `Idempotency-Key`: a UUID v7 the SDK generates, the
same on every retry. Pass your own to make a retry from your side (a queue, a later process) return the first answer
instead of sending again:

```go
var resp isent.Response
_, err := client.Emails.Send(ctx, params,
	isent.WithIdempotencyKey("order-42-confirmation"),
	isent.WithResponse(&resp),
)
if err != nil {
	log.Fatal(err)
}
fmt.Println(resp.IdempotentReplayed()) // true when the API answered with the first send's result
```

A blank key counts as none, so a key is always generated. No other operation gets a key.

Set the key per call, with `WithIdempotencyKey` (or a per-call `WithHeader("Idempotency-Key", ...)`). An
`Idempotency-Key` header set on the client with `isent.NewClient(isent.WithHeader(...))` is deliberately ignored, by
every operation: one fixed key would make every later send a replay of the first, so those emails would never go out.
Other operations never send an `Idempotency-Key`, not even one passed to the call.

## Secrets in logs

The client never prints its API key, and `APIKeyCreated` (from `APIKeys.Create`) and `WebhookWithSecret` (from
`Webhooks.Create` and `Webhooks.RotateSecret`) print their `Token` and `SigningSecret` as `[redacted]`: with every
`fmt` verb (`%v`, `%+v`, `%#v`, `%s` ...), `String()`, `GoString()` and `log/slog`. The fields and `encoding/json`
keep the real value, so store it when you get it. A `webhooks.Verifier` never prints its key either.

## Response headers

`isent.WithResponse(&resp)` gives a call's status, headers and request id, also when it fails:

```go
var resp isent.Response
domains, err := client.Domains.List(ctx, isent.WithResponse(&resp))
rl := resp.RateLimit() // ratelimit-limit, -remaining and -reset; -1 when absent
fmt.Println(rl.Remaining, resp.Header.Get("Ratelimit-Reset"))
if err != nil {
	log.Fatal(err)
}
fmt.Println(len(domains.Data), "domains")
```

## Pagination

`List` returns one page. The paginated lists (`Emails`, `ReceivedEmails`, `Contacts`, `Broadcasts`, `Suppressions`,
`Webhooks.Deliveries`) also have `All`, an `iter.Seq2` that fetches the next page (`after` = the last id) while there
are more:

```go
for contact, err := range client.Contacts.All(ctx, isent.ListContactsParams{Limit: 100}) {
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(contact.Email)
}
```

Breaking out of the loop stops fetching. An error is yielded once, and ends the loop.

## Receiving email

`client.ReceivedEmails.List(ctx, isent.ListReceivedEmailsParams{Recipient: "support@example.com"})` returns
one page of inbound messages. Use `Query` to search the sender, subject and plain-text body or `DomainID` to
filter by receiving domain. Retrieve the body and individual files by ID.

```go
message, err := client.ReceivedEmails.Get(ctx, emailID)
if err != nil {
	log.Fatal(err)
}
for _, file := range message.Attachments {
	if !file.Available || file.ID == nil {
		continue
	}
	data, err := client.ReceivedEmails.Attachments.Download(ctx, message.ID, *file.ID)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(data), "bytes")
}
```

`Download` returns a `[]byte`. Pass `isent.WithResponse(&resp)` for response headers. Treat message HTML,
filenames and file contents as untrusted input.

## Attachments

```go
_, err := client.Emails.Send(ctx, isent.SendEmailParams{
	From:    "Acme <billing@mail.acme.com>",
	To:      []string{"amira@example.com"},
	Subject: isent.String("Your invoice"),
	Text:    isent.String("Attached."),
	HTML:    isent.String(`<img src="cid:logo" alt="Acme"><p>Attached.</p>`),
	Attachments: []isent.Attachment{
		isent.AttachmentFromFile("invoices/2026-12.pdf"),         // read from disk when sending
		isent.AttachmentFromURL("https://acme.com/terms.pdf"),    // downloaded when sending
		isent.AttachmentFromReader("report.csv", csvReader),      // any io.Reader
		isent.AttachmentFromBytes("note.txt", []byte("Thanks!")), // bytes
		{Filename: "logo.png", Content: logoBase64, ContentType: "image/png", ContentID: "logo"},
	},
})
if err != nil {
	log.Fatal(err)
}
```

**Upgrading** — The response type `EmailAttachment` now includes `ContentID`. If your tests or application
construct this type positionally, switch to named fields such as
`isent.EmailAttachment{Filename: "report.pdf", ContentType: "application/pdf", Size: 512}`.
Existing keyed literals and attachment helpers continue to work.

To display an attachment inline, set its `ContentID` to a unique ID within the email (1–78 characters,
optionally ending in `@domain`). Use the bare ID without angle brackets or a `cid:` prefix. Include `cid:` in
the HTML reference. You can also assign `ContentID` after calling any attachment helper. Leave it empty for
a regular attachment.

Files, readers and URLs are read when the email is sent, within the call's context and timeout. A URL attachment
takes its filename from the URL and its MIME type from the response, unless you set `Filename` or `ContentType`.
What cannot be read fails the send, before any request, with an `*isent.Error` named `invalid_attachment` (or
`timeout` or `aborted`). A URL must be `http` or `https`; its download follows up to 10 redirects, only to `http`
or `https` and never from `https` to `http`, and stops past 3 MB. Attachments are base64-encoded for you; at most
3 MB in total, and none in batches.

## Webhooks

`isent.dev/go/webhooks` verifies webhook requests (Standard Webhooks: `webhook-id`, `webhook-timestamp` and
`webhook-signature`, HMAC-SHA256 with your endpoint's `whsec_` secret, a 5-minute tolerance, constant-time compare)
and decodes them into typed events.

### With net/http

```go
import "isent.dev/go/webhooks"

verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
if err != nil {
	log.Fatal(err)
}

mux := http.NewServeMux()
mux.Handle("POST /webhooks/isent", verifier.Handler(func(w http.ResponseWriter, r *http.Request, event webhooks.Event) {
	switch e := event.(type) {
	case *webhooks.EmailDeliveredEvent:
		log.Printf("delivered %s to %v", e.Data.EmailID, e.Data.To)
	case *webhooks.EmailBouncedEvent:
		log.Printf("bounced: %v (%s)", e.Data.To, e.Data.Event.Diagnostic)
	case *webhooks.ContactUpdatedEvent:
		log.Printf("contact %s changed", e.Data.Email)
	case *webhooks.UnknownEvent:
		// A type this SDK version does not know yet; e.Data is the raw JSON.
	}
	// Writing nothing answers 200 OK.
}))
```

`Handler` reads the body (up to 5 MiB; see `webhooks.WithMaxBodyBytes`), verifies it, and answers `400 Bad Request`
with the reason before your function runs when the request does not verify (`405` for a method other than POST).

### As middleware

`verifier.Middleware` is a `func(http.Handler) http.Handler`, so it fits chi, gorilla/mux, echo
(`echo.WrapMiddleware`) and any router that takes standard middleware. The next handler gets the event from the
context, and the body is readable again:

```go
r := chi.NewRouter()
r.With(verifier.Middleware).Post("/webhooks/isent", func(w http.ResponseWriter, r *http.Request) {
	event, _ := webhooks.EventFromContext(r.Context())
	log.Println(event.EventType(), event.EventTime())
})
```

With gin, wrap the handler: `router.POST("/webhooks/isent", gin.WrapH(verifier.Handler(handle)))`.

### By hand

Pass the raw body, exactly as received (do not decode and re-encode it):

```go
body, _ := io.ReadAll(r.Body)
event, err := verifier.Verify(body, r.Header) // or webhooks.Verify(body, r.Header, secret)
var verr *webhooks.VerificationError
if errors.As(err, &verr) {
	// verr.Reason: missing_headers, invalid_timestamp, timestamp_too_old, timestamp_too_new,
	// invalid_secret, invalid_signature or invalid_payload
	http.Error(w, "invalid signature", http.StatusBadRequest)
	return
}
log.Println("verified", event.EventType())
```

Every event has `EventType()` and `EventTime()`; the concrete types carry `Type`, `CreatedAt` and a typed `Data`.
`webhooks.ParseEvent` decodes an event without checking a signature.

### Testing your handler

`webhooks.SignedHeader` (and `webhooks.Sign`) sign a payload the way isent does:

```go
payload := []byte(`{"type":"email.delivered","created_at":"2026-12-03T00:00:00.000Z","data":{...}}`)
req := httptest.NewRequest(http.MethodPost, "/webhooks/isent", bytes.NewReader(payload))
req.Header, _ = webhooks.SignedHeader("msg_test", time.Now(), payload, secret)
```

## Development

From the repository root:

```sh
gofmt -l .
go vet ./...
staticcheck ./...
golangci-lint run
go test -race -cover ./...
```

The contract scenarios in `tests/contract` run against a Prism mock of the OpenAPI document:

```sh
./tests/contract/prism/node_modules/.bin/prism mock -h 127.0.0.1 -p 4010 openapi/isent.openapi.json &
ISENT_CONTRACT_URL=http://127.0.0.1:4010 go test -run TestContract -v .
```

`spec_test.go` fails when the OpenAPI document gains an operation, a schema or a property the SDK does not have.

## License

MIT
