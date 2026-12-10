package isent

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// WebhookEventType is the type of a webhook event.
type WebhookEventType string

// The webhook event types.
const (
	EventEmailSent            WebhookEventType = "email.sent"
	EventEmailDelivered       WebhookEventType = "email.delivered"
	EventEmailDeliveryDelayed WebhookEventType = "email.delivery_delayed"
	EventEmailBounced         WebhookEventType = "email.bounced"
	EventEmailComplained      WebhookEventType = "email.complained"
	EventEmailOpened          WebhookEventType = "email.opened"
	EventEmailClicked         WebhookEventType = "email.clicked"
	EventEmailSuppressed      WebhookEventType = "email.suppressed"
	EventEmailReceived        WebhookEventType = "email.received"
	EventEmailScheduled       WebhookEventType = "email.scheduled"
	EventEmailFailed          WebhookEventType = "email.failed"
	EventDomainCreated        WebhookEventType = "domain.created"
	EventDomainUpdated        WebhookEventType = "domain.updated"
	EventDomainDeleted        WebhookEventType = "domain.deleted"
	EventContactCreated       WebhookEventType = "contact.created"
	EventContactUpdated       WebhookEventType = "contact.updated"
	EventContactDeleted       WebhookEventType = "contact.deleted"
)

// WebhookEventTypes lists every webhook event type, in the API's order.
var WebhookEventTypes = []WebhookEventType{
	EventEmailSent, EventEmailDelivered, EventEmailDeliveryDelayed, EventEmailBounced, EventEmailComplained,
	EventEmailOpened, EventEmailClicked, EventEmailSuppressed, EventEmailReceived, EventEmailScheduled,
	EventEmailFailed, EventDomainCreated, EventDomainUpdated, EventDomainDeleted, EventContactCreated,
	EventContactUpdated, EventContactDeleted,
}

// WebhookStatus is whether an endpoint receives events.
type WebhookStatus string

// The webhook statuses.
const (
	WebhookEnabled  WebhookStatus = "enabled"
	WebhookDisabled WebhookStatus = "disabled"
)

// WebhookDeliveryStatus is the state of a delivery.
type WebhookDeliveryStatus string

// The delivery statuses.
const (
	DeliveryPending   WebhookDeliveryStatus = "pending"
	DeliveryRetrying  WebhookDeliveryStatus = "retrying"
	DeliverySucceeded WebhookDeliveryStatus = "succeeded"
	DeliveryFailed    WebhookDeliveryStatus = "failed"
)

// Webhook is an endpoint isent sends events to.
type Webhook struct {
	// Object is always "webhook".
	Object string `json:"object"`
	// ID starts with wh_.
	ID          string             `json:"id"`
	URL         string             `json:"url"`
	Description *string            `json:"description"`
	Events      []WebhookEventType `json:"events"`
	Status      WebhookStatus      `json:"status"`
	// FailingSince is the start of the current run of failed deliveries; nil when healthy.
	FailingSince *time.Time `json:"failing_since"`
	CreatedAt    time.Time  `json:"created_at"`
}

// WebhookWithSecret is an endpoint with its signing secret, returned only by Create and RotateSecret.
type WebhookWithSecret struct {
	Webhook
	// SigningSecret (whsec_...) verifies the endpoint's requests; see the isent.dev/go/webhooks package.
	SigningSecret string `json:"signing_secret"`
}

// WebhookDelivery is one delivery of an event to an endpoint.
type WebhookDelivery struct {
	// Object is always "webhook_delivery".
	Object string `json:"object"`
	// ID starts with whd_.
	ID        string `json:"id"`
	WebhookID string `json:"webhook_id"`
	// EventID is sent as webhook-id; the same on every retry and replay.
	EventID   string                `json:"event_id"`
	EventType WebhookEventType      `json:"event_type"`
	Status    WebhookDeliveryStatus `json:"status"`
	Attempt   int64                 `json:"attempt"`
	// ResponseStatus is the endpoint's HTTP status; nil before an answer.
	ResponseStatus *int64     `json:"response_status"`
	ResponseBody   *string    `json:"response_body"`
	DurationMS     *int64     `json:"duration_ms"`
	NextAttemptAt  *time.Time `json:"next_attempt_at"`
	LastAttemptAt  *time.Time `json:"last_attempt_at"`
	CreatedAt      time.Time  `json:"created_at"`
	// Payload is the event as delivered, { type, created_at, data }, with its keys as sent.
	Payload map[string]any `json:"payload"`
}

// UnmarshalJSON accepts the counts as numbers, numeric strings or null.
func (d *WebhookDelivery) UnmarshalJSON(b []byte) error {
	type plain WebhookDelivery
	aux := struct {
		*plain
		Attempt        flex.Int     `json:"attempt"`
		ResponseStatus flex.NullInt `json:"response_status"`
		DurationMS     flex.NullInt `json:"duration_ms"`
	}{plain: (*plain)(d)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	d.Attempt, d.ResponseStatus, d.DurationMS = int64(aux.Attempt), aux.ResponseStatus.P, aux.DurationMS.P
	return nil
}

// CreateWebhookParams creates an endpoint.
type CreateWebhookParams struct {
	// URL is the HTTPS endpoint.
	URL string `json:"url"`
	// Events are the event types to send (WebhookEventTypes for all).
	Events []WebhookEventType `json:"events"`
	// Description is up to 200 characters.
	Description *string `json:"description,omitempty"`
}

// UpdateWebhookParams changes an endpoint. Fields left zero (nil) are not changed; Events nil leaves the list as it
// is, while an empty, non-nil slice is sent as []. URL is a pointer so an empty string can be sent. Description:
// isent.Null[string]() clears the description, isent.Value("") sets it empty.
type UpdateWebhookParams struct {
	URL    *string            `json:"url,omitempty"`
	Events []WebhookEventType `json:"events,omitzero"`
	// Description is up to 200 characters.
	Description Nullable[string] `json:"description,omitzero"`
	Status      WebhookStatus    `json:"status,omitempty"`
}

// TestWebhookParams sends a test event to an endpoint.
type TestWebhookParams struct {
	// Event is the event type to synthesize (isent.Ptr(isent.EventEmailSent)); nil defaults to the endpoint's first
	// subscribed event.
	Event *WebhookEventType `json:"event,omitempty"`
}

// ListWebhookDeliveriesParams are the query parameters of Webhooks.Deliveries.List.
type ListWebhookDeliveriesParams struct {
	// Limit is the number of items per page, 1 to 100; 0 leaves it to the API (20).
	Limit int `json:"limit,omitempty"`
	// After returns the deliveries after this id: the last id of the previous page.
	After string `json:"after,omitempty"`
}

// WebhooksService manages webhook endpoints. Verify webhook requests with the isent.dev/go/webhooks package.
type WebhooksService struct {
	client *Client
	// Deliveries lists an endpoint's deliveries and replays them.
	Deliveries WebhookDeliveriesService
}

// List returns every endpoint, oldest first.
//
// GET /webhooks
func (s *WebhooksService) List(ctx context.Context, opts ...RequestOption) (*List[Webhook], error) {
	return call[List[Webhook]](ctx, s.c(), operation{method: http.MethodGet, path: "/webhooks"}, opts)
}

// Create creates an endpoint; the answer carries the signing secret, shown only here and by RotateSecret.
//
// POST /webhooks
func (s *WebhooksService) Create(ctx context.Context, params CreateWebhookParams, opts ...RequestOption) (*WebhookWithSecret, error) {
	if params.Events == nil {
		params.Events = []WebhookEventType{}
	}
	return call[WebhookWithSecret](ctx, s.c(), operation{method: http.MethodPost, path: "/webhooks", body: params}, opts)
}

// Get returns an endpoint, without its secret.
//
// GET /webhooks/{id}
func (s *WebhooksService) Get(ctx context.Context, id string, opts ...RequestOption) (*Webhook, error) {
	return call[Webhook](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/webhooks/%s", id)}, opts)
}

// Update changes an endpoint.
//
// PATCH /webhooks/{id}
func (s *WebhooksService) Update(ctx context.Context, id string, params UpdateWebhookParams, opts ...RequestOption) (*Webhook, error) {
	return call[Webhook](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/webhooks/%s", id), body: params}, opts)
}

// Delete deletes an endpoint.
//
// DELETE /webhooks/{id}
func (s *WebhooksService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/webhooks/%s", id)}, opts)
}

// RotateSecret gives the endpoint a new signing secret; the old one stops working at once.
//
// POST /webhooks/{id}/rotate-secret
func (s *WebhooksService) RotateSecret(ctx context.Context, id string, opts ...RequestOption) (*WebhookWithSecret, error) {
	return call[WebhookWithSecret](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/webhooks/%s/rotate-secret", id)}, opts)
}

// Test sends one signed sample event right away without retries or affecting endpoint failure status.
//
// POST /webhooks/{id}/test
func (s *WebhooksService) Test(ctx context.Context, id string, params TestWebhookParams, opts ...RequestOption) (*WebhookDelivery, error) {
	return call[WebhookDelivery](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/webhooks/%s/test", id), body: params}, opts)
}

// WebhookDeliveriesService lists an endpoint's deliveries and replays them.
type WebhookDeliveriesService struct{ client *Client }

// List returns one page of an endpoint's deliveries, newest first.
//
// GET /webhooks/{id}/deliveries
func (s *WebhookDeliveriesService) List(ctx context.Context, webhookID string, params ListWebhookDeliveriesParams, opts ...RequestOption) (*List[WebhookDelivery], error) {
	return call[List[WebhookDelivery]](ctx, s.c(), operation{
		method: http.MethodGet,
		path:   pathf("/webhooks/%s/deliveries", webhookID),
		query:  pageQuery(params.Limit, params.After),
	}, opts)
}

// All iterates over every delivery of an endpoint from params.After on, fetching pages as it goes.
func (s *WebhookDeliveriesService) All(ctx context.Context, webhookID string, params ListWebhookDeliveriesParams, opts ...RequestOption) iter.Seq2[WebhookDelivery, error] {
	return paginate(params.After, func(d WebhookDelivery) string { return d.ID }, func(after string) (*List[WebhookDelivery], error) {
		p := params
		p.After = after
		return s.List(ctx, webhookID, p, opts...)
	})
}

// Replay sends the same event again (same webhook-id) as a new delivery, tried once right away.
//
// POST /webhooks/{id}/deliveries/{deliveryId}/replay
func (s *WebhookDeliveriesService) Replay(ctx context.Context, webhookID, deliveryID string, opts ...RequestOption) (*WebhookDelivery, error) {
	return call[WebhookDelivery](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/webhooks/%s/deliveries/%s/replay", webhookID, deliveryID)}, opts)
}
