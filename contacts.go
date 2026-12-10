package isent

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// Contact is a person you send broadcasts to.
type Contact struct {
	// Object is always "contact".
	Object string `json:"object"`
	// ID starts with ct_.
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
	// Unsubscribed is true when the contact is unsubscribed from every broadcast.
	Unsubscribed bool `json:"unsubscribed"`
	// Properties are your own fields; keys are kept as given. Values are strings, numbers, booleans or nil.
	Properties map[string]any `json:"properties"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

// TopicSubscription subscribes a contact to a topic, or unsubscribes it.
type TopicSubscription struct {
	// ID is the topic's id.
	ID         string `json:"id"`
	Subscribed bool   `json:"subscribed"`
}

// ContactTopic is a topic and whether a contact is subscribed to it.
type ContactTopic struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Subscribed says whether the contact receives broadcasts sent to this topic.
	Subscribed bool `json:"subscribed"`
}

// CreateContactParams creates a contact. Nil fields are left out; isent.String("") sends "" and an empty, non-nil
// map or slice is sent as {} or [].
type CreateContactParams struct {
	Email        string  `json:"email"`
	FirstName    *string `json:"first_name,omitempty"`
	LastName     *string `json:"last_name,omitempty"`
	Unsubscribed *bool   `json:"unsubscribed,omitempty"`
	// Properties are your own fields; keys are sent as given. Values are strings, numbers, booleans or nil.
	Properties map[string]any      `json:"properties,omitzero"`
	Topics     []TopicSubscription `json:"topics,omitzero"`
	SegmentIDs []string            `json:"segment_ids,omitzero"`
}

// UpdateContactParams changes a contact. Fields left zero are not changed; Null clears a name. A nil map or slice is
// left out, while an empty one is sent as {} or [].
type UpdateContactParams struct {
	FirstName Nullable[string] `json:"first_name,omitzero"`
	LastName  Nullable[string] `json:"last_name,omitzero"`
	// Unsubscribed true unsubscribes the contact from every broadcast.
	Unsubscribed *bool `json:"unsubscribed,omitempty"`
	// Properties are your own fields; keys are sent as given.
	Properties map[string]any      `json:"properties,omitzero"`
	Topics     []TopicSubscription `json:"topics,omitzero"`
}

// ListContactsParams are the query parameters of Contacts.List.
type ListContactsParams struct {
	// Search matches the email address and names.
	Search string `json:"search,omitempty"`
	// SegmentID lists only the contacts of this segment.
	SegmentID string `json:"segment_id,omitempty"`
	// Limit is the number of items per page, 1 to 100; 0 leaves it to the API (20).
	Limit int `json:"limit,omitempty"`
	// After returns the contacts after this id: the last id of the previous page.
	After string `json:"after,omitempty"`
}

func (p ListContactsParams) query() url.Values {
	q := pageQuery(p.Limit, p.After)
	if p.Search != "" {
		q.Set("search", p.Search)
	}
	if p.SegmentID != "" {
		q.Set("segment_id", p.SegmentID)
	}
	return q
}

// ContactsService manages contacts.
type ContactsService struct {
	client *Client
	// Topics manages a contact's topic subscriptions.
	Topics ContactTopicsService
}

// List returns one page of contacts, newest first.
//
// GET /contacts
func (s *ContactsService) List(ctx context.Context, params ListContactsParams, opts ...RequestOption) (*List[Contact], error) {
	return call[List[Contact]](ctx, s.c(), operation{method: http.MethodGet, path: "/contacts", query: params.query()}, opts)
}

// All iterates over every contact from params.After on, fetching pages as it goes.
func (s *ContactsService) All(ctx context.Context, params ListContactsParams, opts ...RequestOption) iter.Seq2[Contact, error] {
	return paginate(params.After, func(c Contact) string { return c.ID }, func(after string) (*List[Contact], error) {
		p := params
		p.After = after
		return s.List(ctx, p, opts...)
	})
}

// Create creates a contact.
//
// POST /contacts
func (s *ContactsService) Create(ctx context.Context, params CreateContactParams, opts ...RequestOption) (*Contact, error) {
	return call[Contact](ctx, s.c(), operation{method: http.MethodPost, path: "/contacts", body: params}, opts)
}

// Get returns a contact by id or email address.
//
// GET /contacts/{id}
func (s *ContactsService) Get(ctx context.Context, idOrEmail string, opts ...RequestOption) (*Contact, error) {
	return call[Contact](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/contacts/%s", idOrEmail)}, opts)
}

// Update changes a contact, by id or email address.
//
// PATCH /contacts/{id}
func (s *ContactsService) Update(ctx context.Context, idOrEmail string, params UpdateContactParams, opts ...RequestOption) (*Contact, error) {
	return call[Contact](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/contacts/%s", idOrEmail), body: params}, opts)
}

// Delete deletes a contact, by id or email address.
//
// DELETE /contacts/{id}
func (s *ContactsService) Delete(ctx context.Context, idOrEmail string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/contacts/%s", idOrEmail)}, opts)
}

// ContactTopicsService manages a contact's topic subscriptions.
type ContactTopicsService struct{ client *Client }

// List returns every topic with the contact's subscription.
//
// GET /contacts/{id}/topics
func (s *ContactTopicsService) List(ctx context.Context, contactID string, opts ...RequestOption) (*List[ContactTopic], error) {
	return call[List[ContactTopic]](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/contacts/%s/topics", contactID)}, opts)
}

// Update subscribes the contact to topics, or unsubscribes it, and returns every topic.
//
// PATCH /contacts/{id}/topics
func (s *ContactTopicsService) Update(ctx context.Context, contactID string, topics []TopicSubscription, opts ...RequestOption) (*List[ContactTopic], error) {
	if topics == nil {
		topics = []TopicSubscription{}
	}
	return call[List[ContactTopic]](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/contacts/%s/topics", contactID), body: topics}, opts)
}
