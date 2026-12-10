package isent

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// BroadcastStatus is a broadcast's state.
type BroadcastStatus string

// The broadcast statuses.
const (
	BroadcastDraft     BroadcastStatus = "draft"
	BroadcastScheduled BroadcastStatus = "scheduled"
	BroadcastHeld      BroadcastStatus = "held"
	BroadcastSending   BroadcastStatus = "sending"
	BroadcastSent      BroadcastStatus = "sent"
	BroadcastCanceled  BroadcastStatus = "canceled"
)

// Broadcast is one email sent to a segment of your contacts.
type Broadcast struct {
	// Object is always "broadcast".
	Object string `json:"object"`
	// ID starts with bc_.
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	SegmentID   *string         `json:"segment_id"`
	TopicID     *string         `json:"topic_id"`
	TemplateID  *string         `json:"template_id"`
	From        *string         `json:"from"`
	ReplyTo     *string         `json:"reply_to"`
	Subject     string          `json:"subject"`
	PreviewText *string         `json:"preview_text"`
	HTML        *string         `json:"html"`
	Text        *string         `json:"text"`
	Status      BroadcastStatus `json:"status"`
	// RecipientCount is set once the broadcast is sending.
	RecipientCount *int64     `json:"recipient_count"`
	ScheduledAt    *time.Time `json:"scheduled_at"`
	SentAt         *time.Time `json:"sent_at"`
	CreatedAt      time.Time  `json:"created_at"`
}

// UnmarshalJSON accepts the recipient count as a number, a numeric string or null.
func (b *Broadcast) UnmarshalJSON(data []byte) error {
	type plain Broadcast
	aux := struct {
		*plain
		RecipientCount flex.NullInt `json:"recipient_count"`
	}{plain: (*plain)(b)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	b.RecipientCount = aux.RecipientCount.P
	return nil
}

// CreateBroadcastParams creates a draft broadcast. Nil and zero fields are left out; isent.String("") and
// isent.Value("") send "", and Null sends null.
type CreateBroadcastParams struct {
	// Name is 1 to 120 characters.
	Name string `json:"name"`
	// SegmentID is the audience; empty sends to every contact.
	SegmentID Nullable[string] `json:"segment_id,omitzero"`
	// TopicID limits the audience to contacts subscribed to this topic.
	TopicID    Nullable[string] `json:"topic_id,omitzero"`
	TemplateID Nullable[string] `json:"template_id,omitzero"`
	From       Nullable[string] `json:"from,omitzero"`
	ReplyTo    Nullable[string] `json:"reply_to,omitzero"`
	// Subject is up to 998 characters.
	Subject *string `json:"subject,omitempty"`
	// PreviewText is up to 200 characters.
	PreviewText Nullable[string] `json:"preview_text,omitzero"`
	HTML        Nullable[string] `json:"html,omitzero"`
	Text        Nullable[string] `json:"text,omitzero"`
}

// UpdateBroadcastParams changes a draft broadcast. Fields left zero (nil) are not changed; Null clears a nullable
// field (a null SegmentID sends to every contact, a null From clears the from address). Subject is a pointer so an
// empty string can be sent: isent.String("").
type UpdateBroadcastParams struct {
	Name        string           `json:"name,omitempty"`
	SegmentID   Nullable[string] `json:"segment_id,omitzero"`
	TopicID     Nullable[string] `json:"topic_id,omitzero"`
	TemplateID  Nullable[string] `json:"template_id,omitzero"`
	From        Nullable[string] `json:"from,omitzero"`
	ReplyTo     Nullable[string] `json:"reply_to,omitzero"`
	Subject     *string          `json:"subject,omitempty"`
	PreviewText Nullable[string] `json:"preview_text,omitzero"`
	HTML        Nullable[string] `json:"html,omitzero"`
	Text        Nullable[string] `json:"text,omitzero"`
}

// SendBroadcastParams sends a broadcast now, or schedules it.
type SendBroadcastParams struct {
	// ScheduledAt is ISO 8601 or "in 1 hour" (see ScheduleAt); empty sends now.
	ScheduledAt *string `json:"scheduled_at,omitempty"`
}

// ListBroadcastsParams are the query parameters of Broadcasts.List.
type ListBroadcastsParams struct {
	// Limit is the number of items per page, 1 to 100; 0 leaves it to the API (20).
	Limit int `json:"limit,omitempty"`
	// After returns the broadcasts after this id: the last id of the previous page.
	After string `json:"after,omitempty"`
}

// BroadcastsService manages broadcasts.
type BroadcastsService struct{ client *Client }

// List returns one page of broadcasts, newest first.
//
// GET /broadcasts
func (s *BroadcastsService) List(ctx context.Context, params ListBroadcastsParams, opts ...RequestOption) (*List[Broadcast], error) {
	return call[List[Broadcast]](ctx, s.c(), operation{method: http.MethodGet, path: "/broadcasts", query: pageQuery(params.Limit, params.After)}, opts)
}

// All iterates over every broadcast from params.After on, fetching pages as it goes.
func (s *BroadcastsService) All(ctx context.Context, params ListBroadcastsParams, opts ...RequestOption) iter.Seq2[Broadcast, error] {
	return paginate(params.After, func(b Broadcast) string { return b.ID }, func(after string) (*List[Broadcast], error) {
		p := params
		p.After = after
		return s.List(ctx, p, opts...)
	})
}

// Create creates a draft broadcast.
//
// POST /broadcasts
func (s *BroadcastsService) Create(ctx context.Context, params CreateBroadcastParams, opts ...RequestOption) (*Broadcast, error) {
	return call[Broadcast](ctx, s.c(), operation{method: http.MethodPost, path: "/broadcasts", body: params}, opts)
}

// Get returns a broadcast.
//
// GET /broadcasts/{id}
func (s *BroadcastsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Broadcast, error) {
	return call[Broadcast](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/broadcasts/%s", id)}, opts)
}

// Update changes a draft broadcast.
//
// PATCH /broadcasts/{id}
func (s *BroadcastsService) Update(ctx context.Context, id string, params UpdateBroadcastParams, opts ...RequestOption) (*Broadcast, error) {
	return call[Broadcast](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/broadcasts/%s", id), body: params}, opts)
}

// Delete deletes a draft broadcast.
//
// DELETE /broadcasts/{id}
func (s *BroadcastsService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/broadcasts/%s", id)}, opts)
}

// Send sends a broadcast now, or at params.ScheduledAt.
//
// POST /broadcasts/{id}/send
func (s *BroadcastsService) Send(ctx context.Context, id string, params SendBroadcastParams, opts ...RequestOption) (*Broadcast, error) {
	return call[Broadcast](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/broadcasts/%s/send", id), body: params}, opts)
}

// Cancel cancels a scheduled broadcast.
//
// POST /broadcasts/{id}/cancel
func (s *BroadcastsService) Cancel(ctx context.Context, id string, opts ...RequestOption) (*Broadcast, error) {
	return call[Broadcast](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/broadcasts/%s/cancel", id)}, opts)
}
