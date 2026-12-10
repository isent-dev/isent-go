package isent

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// Segment is a group of contacts, by hand or by filter.
type Segment struct {
	// Object is always "segment".
	Object string `json:"object"`
	// ID starts with seg_.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Filter is the segment's filter, as given; nil for a segment you fill by hand.
	Filter        map[string]any `json:"filter"`
	ContactsCount int64          `json:"contacts_count"`
	CreatedAt     time.Time      `json:"created_at"`
}

// UnmarshalJSON accepts the count as a number or a numeric string.
func (s *Segment) UnmarshalJSON(b []byte) error {
	type plain Segment
	aux := struct {
		*plain
		ContactsCount flex.Int `json:"contacts_count"`
	}{plain: (*plain)(s)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.ContactsCount = int64(aux.ContactsCount)
	return nil
}

// SegmentContactsAdded is the answer to Segments.Contacts.Add.
type SegmentContactsAdded struct {
	// Object is always "segment".
	Object string `json:"object"`
	ID     string `json:"id"`
	// Added is the number of contacts found and added (unknown ones are skipped).
	Added         int64 `json:"added"`
	ContactsCount int64 `json:"contacts_count"`
}

// UnmarshalJSON accepts the counts as numbers or numeric strings.
func (s *SegmentContactsAdded) UnmarshalJSON(b []byte) error {
	type plain SegmentContactsAdded
	aux := struct {
		*plain
		Added         flex.Int `json:"added"`
		ContactsCount flex.Int `json:"contacts_count"`
	}{plain: (*plain)(s)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.Added, s.ContactsCount = int64(aux.Added), int64(aux.ContactsCount)
	return nil
}

// SegmentContactRemoved is the answer to Segments.Contacts.Remove.
type SegmentContactRemoved struct {
	// Object is always "segment".
	Object        string `json:"object"`
	ID            string `json:"id"`
	ContactsCount int64  `json:"contacts_count"`
}

// UnmarshalJSON accepts the count as a number or a numeric string.
func (s *SegmentContactRemoved) UnmarshalJSON(b []byte) error {
	type plain SegmentContactRemoved
	aux := struct {
		*plain
		ContactsCount flex.Int `json:"contacts_count"`
	}{plain: (*plain)(s)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	s.ContactsCount = int64(aux.ContactsCount)
	return nil
}

// CreateSegmentParams creates a segment.
type CreateSegmentParams struct {
	// Name is 1 to 100 characters.
	Name string `json:"name"`
	// Filter selects the segment's contacts; keys are sent as given. Leave it nil to add contacts by hand.
	Filter map[string]any `json:"filter,omitzero"`
}

// UpdateSegmentParams changes a segment. Fields left zero are not changed; Null clears the filter.
type UpdateSegmentParams struct {
	Name   string                   `json:"name,omitempty"`
	Filter Nullable[map[string]any] `json:"filter,omitzero"`
}

// AddSegmentContactsParams adds contacts to a segment, by id or email address (up to 1000 of each).
type AddSegmentContactsParams struct {
	ContactIDs []string `json:"contact_ids,omitzero"`
	Emails     []string `json:"emails,omitzero"`
}

// SegmentsService manages segments.
type SegmentsService struct {
	client *Client
	// Contacts adds contacts to a segment and removes them.
	Contacts SegmentContactsService
}

// List returns every segment.
//
// GET /segments
func (s *SegmentsService) List(ctx context.Context, opts ...RequestOption) (*List[Segment], error) {
	return call[List[Segment]](ctx, s.c(), operation{method: http.MethodGet, path: "/segments"}, opts)
}

// Create creates a segment.
//
// POST /segments
func (s *SegmentsService) Create(ctx context.Context, params CreateSegmentParams, opts ...RequestOption) (*Segment, error) {
	return call[Segment](ctx, s.c(), operation{method: http.MethodPost, path: "/segments", body: params}, opts)
}

// Get returns a segment.
//
// GET /segments/{id}
func (s *SegmentsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Segment, error) {
	return call[Segment](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/segments/%s", id)}, opts)
}

// Update changes a segment.
//
// PATCH /segments/{id}
func (s *SegmentsService) Update(ctx context.Context, id string, params UpdateSegmentParams, opts ...RequestOption) (*Segment, error) {
	return call[Segment](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/segments/%s", id), body: params}, opts)
}

// Delete deletes a segment (not its contacts).
//
// DELETE /segments/{id}
func (s *SegmentsService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/segments/%s", id)}, opts)
}

// SegmentContactsService adds contacts to a segment and removes them.
type SegmentContactsService struct{ client *Client }

// Add adds contacts to a segment; unknown ones are skipped.
//
// POST /segments/{id}/contacts
func (s *SegmentContactsService) Add(ctx context.Context, segmentID string, params AddSegmentContactsParams, opts ...RequestOption) (*SegmentContactsAdded, error) {
	return call[SegmentContactsAdded](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/segments/%s/contacts", segmentID), body: params}, opts)
}

// Remove removes a contact from a segment.
//
// DELETE /segments/{id}/contacts/{contactId}
func (s *SegmentContactsService) Remove(ctx context.Context, segmentID, contactID string, opts ...RequestOption) (*SegmentContactRemoved, error) {
	return call[SegmentContactRemoved](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/segments/%s/contacts/%s", segmentID, contactID)}, opts)
}
