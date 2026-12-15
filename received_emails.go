package isent

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// ReceivedEmail describes an inbound message without its contents.
type ReceivedEmail struct {
	// Object is always "email".
	Object string `json:"object"`
	ID     string `json:"id"`
	// Direction is always "inbound".
	Direction         string    `json:"direction"`
	DomainID          *string   `json:"domain_id"`
	From              string    `json:"from"`
	To                []string  `json:"to"`
	Subject           string    `json:"subject"`
	EnvelopeRecipient *string   `json:"envelope_recipient"`
	ReceivedAt        time.Time `json:"received_at"`
}

// ReceivedEmailDetail includes message content, original headers and attachment metadata.
type ReceivedEmailDetail struct {
	ReceivedEmail
	Cc          []string                  `json:"cc"`
	ReplyTo     []string                  `json:"reply_to"`
	Text        *string                   `json:"text"`
	HTML        *string                   `json:"html"`
	Headers     map[string]string         `json:"headers"`
	MessageID   *string                   `json:"message_id"`
	InReplyTo   *string                   `json:"in_reply_to"`
	Error       *string                   `json:"error"`
	Attachments []ReceivedEmailAttachment `json:"attachments"`
}

// ReceivedEmailAttachment describes one attachment. Download it by ID when Available is true.
type ReceivedEmailAttachment struct {
	ID          *string `json:"id"`
	Filename    string  `json:"filename"`
	ContentType string  `json:"content_type"`
	Size        int     `json:"size"`
	ContentID   *string `json:"content_id"`
	// Disposition is "attachment", "inline" or nil.
	Disposition *string `json:"disposition"`
	Available   bool    `json:"available"`
}

// ListReceivedEmailsParams filters inbound messages. Empty fields are omitted.
type ListReceivedEmailsParams struct {
	Limit int    `json:"limit,omitempty"`
	After string `json:"after,omitempty"`
	// Recipient matches an exact envelope recipient, ignoring case.
	Recipient string `json:"recipient,omitempty"`
	// Query searches the sender, subject and plain-text body, ignoring case.
	Query    string `json:"query,omitempty"`
	DomainID string `json:"domain_id,omitempty"`
}

func (p ListReceivedEmailsParams) query() url.Values {
	q := pageQuery(p.Limit, p.After)
	if p.Recipient != "" {
		q.Set("recipient", p.Recipient)
	}
	if p.Query != "" {
		q.Set("query", p.Query)
	}
	if p.DomainID != "" {
		q.Set("domain_id", p.DomainID)
	}
	return q
}

// ReceivedEmailsService retrieves inbound messages.
type ReceivedEmailsService struct {
	client *Client
	// Attachments downloads individual files from received messages.
	Attachments ReceivedEmailAttachmentsService
}

// ReceivedEmailAttachmentsService downloads attachments from inbound messages.
type ReceivedEmailAttachmentsService struct{ client *Client }

// List returns one page of inbound messages without their content.
//
// GET /received-emails
func (s *ReceivedEmailsService) List(ctx context.Context, params ListReceivedEmailsParams, opts ...RequestOption) (*List[ReceivedEmail], error) {
	return call[List[ReceivedEmail]](ctx, s.c(), operation{method: http.MethodGet, path: "/received-emails", query: params.query()}, opts)
}

// All iterates through matching messages, fetching subsequent pages as needed.
func (s *ReceivedEmailsService) All(ctx context.Context, params ListReceivedEmailsParams, opts ...RequestOption) iter.Seq2[ReceivedEmail, error] {
	return paginate(params.After, func(e ReceivedEmail) string { return e.ID }, func(after string) (*List[ReceivedEmail], error) {
		p := params
		p.After = after
		return s.List(ctx, p, opts...)
	})
}

// Get retrieves one inbound message with its contents and attachment metadata.
//
// GET /received-emails/{id}
func (s *ReceivedEmailsService) Get(ctx context.Context, id string, opts ...RequestOption) (*ReceivedEmailDetail, error) {
	return call[ReceivedEmailDetail](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/received-emails/%s", id)}, opts)
}

// Download returns the attachment's bytes. Use WithResponse to inspect the response headers.
//
// GET /received-emails/{id}/attachments/{attachment_id}
func (s *ReceivedEmailAttachmentsService) Download(ctx context.Context, emailID, attachmentID string, opts ...RequestOption) ([]byte, error) {
	path := pathf("/received-emails/%s/attachments/%s", emailID, attachmentID)
	data, err := call[[]byte](ctx, s.c(), operation{method: http.MethodGet, path: path}, opts)
	if err != nil {
		return nil, err
	}
	return *data, nil
}
