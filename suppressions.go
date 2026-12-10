package isent

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// SuppressionReason is why an address is suppressed.
type SuppressionReason string

// The suppression reasons.
const (
	SuppressionBounce      SuppressionReason = "bounce"
	SuppressionComplaint   SuppressionReason = "complaint"
	SuppressionUnsubscribe SuppressionReason = "unsubscribe"
	SuppressionManual      SuppressionReason = "manual"
)

// Suppression is an address isent does not send to.
type Suppression struct {
	// Object is always "suppression".
	Object string `json:"object"`
	// ID starts with sup_.
	ID     string            `json:"id"`
	Email  string            `json:"email"`
	Reason SuppressionReason `json:"reason"`
	// SourceEmailID is the email that bounced or was marked as spam.
	SourceEmailID *string   `json:"source_email_id"`
	Detail        *string   `json:"detail"`
	CreatedAt     time.Time `json:"created_at"`
}

// DeletedSuppression is what Suppressions.Delete returns.
type DeletedSuppression struct {
	// Object is always "suppression".
	Object string `json:"object"`
	ID     string `json:"id"`
	Email  string `json:"email"`
	// Deleted is always true.
	Deleted bool `json:"deleted"`
}

// CreateSuppressionParams suppresses an address.
type CreateSuppressionParams struct {
	Email string `json:"email"`
	// Detail is a note, up to 300 characters.
	Detail *string `json:"detail,omitempty"`
}

// ListSuppressionsParams are the query parameters of Suppressions.List.
type ListSuppressionsParams struct {
	// Reason lists only the suppressions with this reason.
	Reason SuppressionReason `json:"reason,omitempty"`
	// Search matches the email address.
	Search string `json:"search,omitempty"`
	// Limit is the number of items per page, 1 to 100; 0 leaves it to the API (20).
	Limit int `json:"limit,omitempty"`
	// After returns the suppressions after this id: the last id of the previous page.
	After string `json:"after,omitempty"`
}

func (p ListSuppressionsParams) query() url.Values {
	q := pageQuery(p.Limit, p.After)
	if p.Reason != "" {
		q.Set("reason", string(p.Reason))
	}
	if p.Search != "" {
		q.Set("search", p.Search)
	}
	return q
}

// SuppressionsService manages the suppression list.
type SuppressionsService struct{ client *Client }

// List returns one page of suppressions, newest first.
//
// GET /suppressions
func (s *SuppressionsService) List(ctx context.Context, params ListSuppressionsParams, opts ...RequestOption) (*List[Suppression], error) {
	return call[List[Suppression]](ctx, s.c(), operation{method: http.MethodGet, path: "/suppressions", query: params.query()}, opts)
}

// All iterates over every suppression from params.After on, fetching pages as it goes.
func (s *SuppressionsService) All(ctx context.Context, params ListSuppressionsParams, opts ...RequestOption) iter.Seq2[Suppression, error] {
	return paginate(params.After, func(x Suppression) string { return x.ID }, func(after string) (*List[Suppression], error) {
		p := params
		p.After = after
		return s.List(ctx, p, opts...)
	})
}

// Create suppresses an address. The API answers 201 for a new suppression and 200 when the address was already
// suppressed.
//
// POST /suppressions
func (s *SuppressionsService) Create(ctx context.Context, params CreateSuppressionParams, opts ...RequestOption) (*Suppression, error) {
	return call[Suppression](ctx, s.c(), operation{method: http.MethodPost, path: "/suppressions", body: params}, opts)
}

// Delete removes an address (or a suppression id) from the suppression list: isent can send to it again. Complaint
// suppressions cannot be removed: the API answers 409 conflict.
//
// DELETE /suppressions/{email}
func (s *SuppressionsService) Delete(ctx context.Context, email string, opts ...RequestOption) (*DeletedSuppression, error) {
	return call[DeletedSuppression](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/suppressions/%s", email)}, opts)
}
