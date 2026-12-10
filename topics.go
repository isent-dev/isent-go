package isent

import (
	"context"
	"net/http"
	"time"
)

// TopicSubscriptionDefault is whether contacts receive a topic's broadcasts until they choose.
type TopicSubscriptionDefault string

// The topic subscription defaults.
const (
	TopicOptIn  TopicSubscriptionDefault = "opt_in"
	TopicOptOut TopicSubscriptionDefault = "opt_out"
)

// TopicVisibility is whether contacts see a topic on the preferences page.
type TopicVisibility string

// The topic visibilities.
const (
	TopicPublic  TopicVisibility = "public"
	TopicPrivate TopicVisibility = "private"
)

// Topic is a subscription topic contacts opt in to or out of.
type Topic struct {
	// Object is always "topic".
	Object string `json:"object"`
	// ID starts with top_.
	ID                  string                   `json:"id"`
	Name                string                   `json:"name"`
	Description         *string                  `json:"description"`
	DefaultSubscription TopicSubscriptionDefault `json:"default_subscription"`
	Visibility          TopicVisibility          `json:"visibility"`
	CreatedAt           time.Time                `json:"created_at"`
}

// CreateTopicParams creates a topic.
type CreateTopicParams struct {
	// Name is 1 to 100 characters.
	Name string `json:"name"`
	// Description is up to 300 characters.
	Description         *string                  `json:"description,omitempty"`
	DefaultSubscription TopicSubscriptionDefault `json:"default_subscription,omitempty"`
	Visibility          TopicVisibility          `json:"visibility,omitempty"`
}

// UpdateTopicParams changes a topic. Fields left zero are not changed; Null clears the description.
type UpdateTopicParams struct {
	Name                string                   `json:"name,omitempty"`
	Description         Nullable[string]         `json:"description,omitzero"`
	DefaultSubscription TopicSubscriptionDefault `json:"default_subscription,omitempty"`
	Visibility          TopicVisibility          `json:"visibility,omitempty"`
}

// TopicsService manages subscription topics.
type TopicsService struct{ client *Client }

// List returns every topic.
//
// GET /topics
func (s *TopicsService) List(ctx context.Context, opts ...RequestOption) (*List[Topic], error) {
	return call[List[Topic]](ctx, s.c(), operation{method: http.MethodGet, path: "/topics"}, opts)
}

// Create creates a topic.
//
// POST /topics
func (s *TopicsService) Create(ctx context.Context, params CreateTopicParams, opts ...RequestOption) (*Topic, error) {
	return call[Topic](ctx, s.c(), operation{method: http.MethodPost, path: "/topics", body: params}, opts)
}

// Get returns a topic.
//
// GET /topics/{id}
func (s *TopicsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Topic, error) {
	return call[Topic](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/topics/%s", id)}, opts)
}

// Update changes a topic.
//
// PATCH /topics/{id}
func (s *TopicsService) Update(ctx context.Context, id string, params UpdateTopicParams, opts ...RequestOption) (*Topic, error) {
	return call[Topic](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/topics/%s", id), body: params}, opts)
}

// Delete deletes a topic.
//
// DELETE /topics/{id}
func (s *TopicsService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/topics/%s", id)}, opts)
}
