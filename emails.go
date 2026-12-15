package isent

import (
	"bytes"
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// EmailStatus is an email's delivery state.
type EmailStatus string

// The email statuses.
const (
	EmailStatusQueued          EmailStatus = "queued"
	EmailStatusScheduled       EmailStatus = "scheduled"
	EmailStatusSent            EmailStatus = "sent"
	EmailStatusDelivered       EmailStatus = "delivered"
	EmailStatusDeliveryDelayed EmailStatus = "delivery_delayed"
	EmailStatusOpened          EmailStatus = "opened"
	EmailStatusClicked         EmailStatus = "clicked"
	EmailStatusBounced         EmailStatus = "bounced"
	EmailStatusComplained      EmailStatus = "complained"
	EmailStatusSuppressed      EmailStatus = "suppressed"
	EmailStatusFailed          EmailStatus = "failed"
	EmailStatusCanceled        EmailStatus = "canceled"
)

// EmailEventType is the kind of a delivery event in EmailDetail.Events.
type EmailEventType string

// The delivery event types.
const (
	EmailEventScheduled       EmailEventType = "scheduled"
	EmailEventSent            EmailEventType = "sent"
	EmailEventDelivered       EmailEventType = "delivered"
	EmailEventDeliveryDelayed EmailEventType = "delivery_delayed"
	EmailEventOpened          EmailEventType = "opened"
	EmailEventClicked         EmailEventType = "clicked"
	EmailEventBounced         EmailEventType = "bounced"
	EmailEventComplained      EmailEventType = "complained"
	EmailEventSuppressed      EmailEventType = "suppressed"
	EmailEventFailed          EmailEventType = "failed"
	EmailEventReceived        EmailEventType = "received"
	EmailEventCanceled        EmailEventType = "canceled"
)

// EmailTag is a name and value attached to an email, returned in its events.
type EmailTag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EmailAttachment is an attachment's metadata (the content is not returned).
type EmailAttachment struct {
	Filename string `json:"filename"`
	// ContentType is the MIME type.
	ContentType string `json:"contentType"`
	// Size is in bytes.
	Size int64 `json:"size"`
	// ContentID is the inline Content-ID when supplied on send, otherwise empty.
	ContentID string `json:"content_id,omitempty"`
}

// UnmarshalJSON accepts the size as a number or a numeric string.
func (a *EmailAttachment) UnmarshalJSON(b []byte) error {
	type plain EmailAttachment
	aux := struct {
		*plain
		Size flex.Int `json:"size"`
	}{plain: (*plain)(a)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	a.Size = int64(aux.Size)
	return nil
}

// Email is an email without its content (lists, reschedule and cancel).
type Email struct {
	// Object is always "email".
	Object string `json:"object"`
	// ID starts with em_.
	ID          string            `json:"id"`
	From        string            `json:"from"`
	To          []string          `json:"to"`
	Cc          []string          `json:"cc"`
	Bcc         []string          `json:"bcc"`
	ReplyTo     []string          `json:"reply_to"`
	Subject     string            `json:"subject"`
	Tags        []EmailTag        `json:"tags"`
	Attachments []EmailAttachment `json:"attachments"`
	Status      EmailStatus       `json:"status"`
	// LastEvent is the latest delivery event; the same as Status.
	LastEvent   EmailStatus `json:"last_event"`
	BroadcastID *string     `json:"broadcast_id"`
	TemplateID  *string     `json:"template_id"`
	CreatedAt   time.Time   `json:"created_at"`
	ScheduledAt *time.Time  `json:"scheduled_at"`
	SentAt      *time.Time  `json:"sent_at"`
	// Error says why the email failed or was not sent.
	Error *string `json:"error"`
}

// EmailEvent is one delivery event of an email.
type EmailEvent struct {
	Type       EmailEventType `json:"type"`
	OccurredAt time.Time      `json:"occurred_at"`
	// Data holds the event's details (bounce type and diagnostic, clicked link, user agent ...), with the keys as
	// the mail transport reports them.
	Data map[string]any `json:"data"`
}

// EmailDetail is an email with its content and delivery events.
type EmailDetail struct {
	Email
	HTML *string `json:"html"`
	Text *string `json:"text"`
	// Events are the delivery events, oldest first.
	Events []EmailEvent `json:"events"`
}

// SendEmailResponse is the answer to a send.
type SendEmailResponse struct {
	// ID is the email's id, starting with em_.
	ID string `json:"id"`
}

// SendBatchResponse is the answer to a batch send.
type SendBatchResponse struct {
	// Data holds one id per email, in request order.
	Data []SendEmailResponse `json:"data"`
}

// TemplateRef sends a published template (by id or alias) with its variables.
type TemplateRef struct {
	// ID is the template's id or alias. The published version is used.
	ID string `json:"id"`
	// Variables fill the template; keys are sent as given. Values are strings, numbers, booleans or nil.
	Variables map[string]any `json:"variables,omitzero"`
}

// SendEmailParams is an email to send. To is required. From and Subject are required unless a published Template
// supplies them, and the content needs HTML, Text or a Template.
//
// Subject, HTML and Text are pointers, like the other optional strings of the SDK: nil leaves them out (so a template
// supplies them, or the API reports what is missing), and isent.String("") sends "" (an empty subject, or an empty
// override of a template's value). From and ScheduledAt are left out when empty: an empty sender or time is never
// valid.
//
// To, Cc, Bcc and ReplyTo are always sent as JSON arrays (a nil To as []); nil Cc, Bcc, ReplyTo, Tags, Headers and
// Attachments are left out, and empty, non-nil ones are sent as [] or {}.
type SendEmailParams struct {
	// From is "Name <address@your-domain>". The domain must be verified.
	From string `json:"from,omitempty"`
	// To takes up to 50 addresses, "amira@example.com" or "Amira <amira@example.com>". Like Cc, Bcc and ReplyTo, it
	// is sent as a JSON array, one address included.
	To      []string `json:"to"`
	Cc      []string `json:"cc,omitzero"`
	Bcc     []string `json:"bcc,omitzero"`
	ReplyTo []string `json:"reply_to,omitzero"`
	// Subject is up to 998 characters: isent.String("Welcome").
	Subject *string `json:"subject,omitempty"`
	HTML    *string `json:"html,omitempty"`
	Text    *string `json:"text,omitempty"`
	// Tags are up to 50 name and value pairs, returned in webhook events.
	Tags []EmailTag `json:"tags,omitzero"`
	// Headers are extra MIME headers, sent as given.
	Headers map[string]string `json:"headers,omitzero"`
	// Attachments are up to 3 MB in total. Not allowed in batches.
	Attachments []Attachment `json:"attachments,omitzero"`
	// ScheduledAt is ISO 8601 or natural language such as "in 1 hour", up to 30 days ahead (see ScheduleAt for a
	// time.Time). Not allowed in batches.
	ScheduledAt string `json:"scheduled_at,omitempty"`
	// Template sends a published template.
	Template *TemplateRef `json:"template,omitempty"`
}

// MarshalJSON encodes the email: see SendEmailParams.
func (p SendEmailParams) MarshalJSON() ([]byte, error) {
	type plain SendEmailParams
	if p.To == nil {
		p.To = []string{} // required: an empty list rather than null
	}
	return encodeJSON(plain(p))
}

// BatchEmailParams is one email of Emails.Batch: SendEmailParams without Attachments and ScheduledAt, which the API
// refuses in a batch. The fields are encoded as in SendEmailParams.
type BatchEmailParams struct {
	// From is "Name <address@your-domain>". The domain must be verified.
	From string `json:"from,omitempty"`
	// To takes up to 50 addresses, sent as a JSON array like Cc, Bcc and ReplyTo.
	To      []string `json:"to"`
	Cc      []string `json:"cc,omitzero"`
	Bcc     []string `json:"bcc,omitzero"`
	ReplyTo []string `json:"reply_to,omitzero"`
	// Subject is up to 998 characters: isent.String("Welcome").
	Subject *string `json:"subject,omitempty"`
	HTML    *string `json:"html,omitempty"`
	Text    *string `json:"text,omitempty"`
	// Tags are up to 50 name and value pairs, returned in webhook events.
	Tags []EmailTag `json:"tags,omitzero"`
	// Headers are extra MIME headers, sent as given.
	Headers map[string]string `json:"headers,omitzero"`
	// Template sends a published template.
	Template *TemplateRef `json:"template,omitempty"`
}

// MarshalJSON encodes the email: see BatchEmailParams.
func (p BatchEmailParams) MarshalJSON() ([]byte, error) {
	type plain BatchEmailParams
	if p.To == nil {
		p.To = []string{} // required: an empty list rather than null
	}
	return encodeJSON(plain(p))
}

// encodeJSON encodes v without escaping <, > and & (HTML bodies stay readable).
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// ScheduleAt formats t for ScheduledAt (RFC 3339, UTC, milliseconds).
func ScheduleAt(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// UpdateEmailParams reschedules a scheduled email.
type UpdateEmailParams struct {
	// ScheduledAt is the new time: ISO 8601 or "in 1 hour" (see ScheduleAt).
	ScheduledAt string `json:"scheduled_at"`
}

// ListEmailsParams are the query parameters of Emails.List.
type ListEmailsParams struct {
	// Limit is the number of items per page, 1 to 100; 0 leaves it to the API (20).
	Limit int `json:"limit,omitempty"`
	// After returns the emails after this id: the last id of the previous page.
	After string `json:"after,omitempty"`
}

// EmailsService sends, simulates, lists, reschedules and cancels emails.
type EmailsService struct{ client *Client }

// Send sends one email now, or at ScheduledAt. It is idempotent: the SDK sends a UUID v7 Idempotency-Key (set your
// own with WithIdempotencyKey), so retries never send twice. Attachments with a source (file, reader, URL) are read
// first, within the call's context and timeout.
//
// POST /emails
func (s *EmailsService) Send(ctx context.Context, params SendEmailParams, opts ...RequestOption) (*SendEmailResponse, error) {
	if err := s.encodeAttachments(ctx, &params, opts); err != nil {
		return nil, err
	}
	return call[SendEmailResponse](ctx, s.c(), operation{method: http.MethodPost, path: "/emails", body: params, idempotent: true}, opts)
}

// Batch sends 1 to 100 emails in one request, validated together. A batch takes no attachments and no scheduling
// (BatchEmailParams has neither): send those emails with Send. It is idempotent, like Send.
//
// POST /emails/batch
func (s *EmailsService) Batch(ctx context.Context, emails []BatchEmailParams, opts ...RequestOption) (*SendBatchResponse, error) {
	if emails == nil {
		emails = []BatchEmailParams{}
	}
	return call[SendBatchResponse](ctx, s.c(), operation{method: http.MethodPost, path: "/emails/batch", body: emails, idempotent: true}, opts)
}

func (s *EmailsService) encodeAttachments(ctx context.Context, params *SendEmailParams, opts []RequestOption) error {
	if len(params.Attachments) == 0 {
		return nil
	}
	if c := s.c(); c == nil || c.cfg == nil {
		return errNoClient()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	attachments, err := s.c().resolveAttachments(ctx, params.Attachments, s.c().requestConfig(opts).timeout)
	if err != nil {
		return err
	}
	params.Attachments = attachments
	return nil
}

// List returns one page of sent emails, newest first, without their content.
//
// GET /emails
func (s *EmailsService) List(ctx context.Context, params ListEmailsParams, opts ...RequestOption) (*List[Email], error) {
	return call[List[Email]](ctx, s.c(), operation{method: http.MethodGet, path: "/emails", query: pageQuery(params.Limit, params.After)}, opts)
}

// All iterates over every sent email from params.After on, fetching pages as it goes.
func (s *EmailsService) All(ctx context.Context, params ListEmailsParams, opts ...RequestOption) iter.Seq2[Email, error] {
	return paginate(params.After, func(e Email) string { return e.ID }, func(after string) (*List[Email], error) {
		p := params
		p.After = after
		return s.List(ctx, p, opts...)
	})
}

// Get returns an email with its content and delivery events.
//
// GET /emails/{id}
func (s *EmailsService) Get(ctx context.Context, id string, opts ...RequestOption) (*EmailDetail, error) {
	return call[EmailDetail](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/emails/%s", id)}, opts)
}

// Update reschedules a scheduled email.
//
// PATCH /emails/{id}
func (s *EmailsService) Update(ctx context.Context, id string, params UpdateEmailParams, opts ...RequestOption) (*Email, error) {
	return call[Email](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/emails/%s", id), body: params}, opts)
}

// Cancel cancels a scheduled email.
//
// POST /emails/{id}/cancel
func (s *EmailsService) Cancel(ctx context.Context, id string, opts ...RequestOption) (*Email, error) {
	return call[Email](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/emails/%s/cancel", id)}, opts)
}

// SimulateEmailParams describes a sandbox email. Supply HTML or Text, or both.
type SimulateEmailParams struct {
	From      string            `json:"from"`
	To        []string          `json:"to"`
	Subject   string            `json:"subject"`
	HTML      *string           `json:"html,omitempty"`
	Text      *string           `json:"text,omitempty"`
	Variables map[string]string `json:"variables,omitzero"`
	// Event is EventEmailDelivered, EventEmailBounced, EventEmailComplained or EventEmailReceived.
	Event WebhookEventType `json:"event"`
}

// SandboxEmail contains a rendered preview and a simulated webhook event.
type SandboxEmail struct {
	ID      string              `json:"id"`
	Preview SandboxEmailPreview `json:"preview"`
	Event   SandboxEmailEvent   `json:"event"`
}

// SandboxEmailPreview contains the rendered sandbox message.
type SandboxEmailPreview struct {
	Subject string  `json:"subject"`
	HTML    *string `json:"html"`
	Text    *string `json:"text"`
}

// SandboxEmailEvent describes a simulated webhook event.
type SandboxEmailEvent struct {
	Type      WebhookEventType `json:"type"`
	CreatedAt time.Time        `json:"created_at"`
	Data      map[string]any   `json:"data"`
}

// Simulate renders an email and returns an unsigned webhook fixture without sending or storing the message.
// It requires a test-mode key without a domain restriction. The returned ID is temporary.
//
// POST /sandbox/emails
func (s *EmailsService) Simulate(ctx context.Context, params SimulateEmailParams, opts ...RequestOption) (*SandboxEmail, error) {
	if params.To == nil {
		params.To = []string{}
	}
	return call[SandboxEmail](ctx, s.c(), operation{method: http.MethodPost, path: "/sandbox/emails", body: params}, opts)
}
