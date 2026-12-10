package isent

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"isent.dev/go/internal/flex"
)

// DomainStatus is the verification state of a domain or one of its DNS records.
type DomainStatus string

// The domain statuses.
const (
	DomainStatusNotStarted       DomainStatus = "not_started"
	DomainStatusPending          DomainStatus = "pending"
	DomainStatusVerified         DomainStatus = "verified"
	DomainStatusTemporaryFailure DomainStatus = "temporary_failure"
	DomainStatusFailed           DomainStatus = "failed"
)

// TLSMode is how a domain's mail is sent: over TLS when the receiver offers it, or only over TLS.
type TLSMode string

// The TLS modes.
const (
	TLSOpportunistic TLSMode = "opportunistic"
	TLSEnforced      TLSMode = "enforced"
)

// IPPool is where a domain sends from.
type IPPool string

// The IP pools.
const (
	IPPoolShared    IPPool = "shared"
	IPPoolDedicated IPPool = "dedicated"
)

// DNSRecord is a DNS record to publish for a domain.
type DNSRecord struct {
	// Record is what the record is for: ownership, dkim, spf, dmarc, receiving or tracking.
	Record string `json:"record"`
	// Type is TXT, MX or CNAME.
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
	// Priority is set on MX records.
	Priority *int64 `json:"priority"`
	// TTL is "Auto" unless the record needs a specific one.
	TTL    string       `json:"ttl"`
	Status DomainStatus `json:"status"`
	// Required says whether the domain needs this record to send.
	Required bool `json:"required"`
}

// UnmarshalJSON accepts the priority as a number, a numeric string or null.
func (r *DNSRecord) UnmarshalJSON(b []byte) error {
	type plain DNSRecord
	aux := struct {
		*plain
		Priority flex.NullInt `json:"priority"`
	}{plain: (*plain)(r)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	r.Priority = aux.Priority.P
	return nil
}

// Domain is a sending domain.
type Domain struct {
	// Object is always "domain".
	Object string `json:"object"`
	// ID starts with dom_.
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Status DomainStatus `json:"status"`
	// Region is the sending region, e.g. us-east-1.
	Region    string `json:"region"`
	Sending   bool   `json:"sending"`
	Receiving bool   `json:"receiving"`
	// DNSProvider is the DNS host, detected from the nameservers.
	DNSProvider       *string `json:"dns_provider"`
	OpenTracking      bool    `json:"open_tracking"`
	ClickTracking     bool    `json:"click_tracking"`
	TLS               TLSMode `json:"tls"`
	TrackingSubdomain *string `json:"tracking_subdomain"`
	// ReturnPath is the MAIL FROM domain, e.g. send.mail.acme.com.
	ReturnPath    string     `json:"return_path"`
	IPPool        IPPool     `json:"ip_pool"`
	DedicatedIPID *string    `json:"dedicated_ip_id"`
	CreatedAt     time.Time  `json:"created_at"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
	VerifiedAt    *time.Time `json:"verified_at"`
	// Records are the DNS records to publish. Lists leave them out.
	Records []DNSRecord `json:"records,omitempty"`
}

// CreateDomainParams adds a domain.
type CreateDomainParams struct {
	// Name is the domain, e.g. mail.acme.com.
	Name string `json:"name"`
	// Region is a sending region such as us-east-1. Default: the API's first region.
	Region *string `json:"region,omitempty"`
	// ReturnPath is the MAIL FROM subdomain. Default "send".
	ReturnPath    string  `json:"return_path,omitempty"`
	OpenTracking  *bool   `json:"open_tracking,omitempty"`
	ClickTracking *bool   `json:"click_tracking,omitempty"`
	TLS           TLSMode `json:"tls,omitempty"`
	// TrackingSubdomain is the subdomain for branded open and click tracking links, e.g. "links".
	TrackingSubdomain string `json:"tracking_subdomain,omitempty"`
	Receiving         *bool  `json:"receiving,omitempty"`
}

// UpdateDomainParams changes a domain's settings. Fields left zero are not changed; Null clears a nullable field.
type UpdateDomainParams struct {
	OpenTracking  *bool   `json:"open_tracking,omitempty"`
	ClickTracking *bool   `json:"click_tracking,omitempty"`
	TLS           TLSMode `json:"tls,omitempty"`
	// TrackingSubdomain is the subdomain for branded open and click tracking links, e.g. "links"; Null removes it.
	TrackingSubdomain Nullable[string] `json:"tracking_subdomain,omitzero"`
	Sending           *bool            `json:"sending,omitempty"`
	Receiving         *bool            `json:"receiving,omitempty"`
	// IPPool sends from the shared pool or your dedicated IP in the domain's region.
	IPPool IPPool `json:"ip_pool,omitempty"`
	// DedicatedIPID is a dedicated IP of yours in the domain's region; Null clears it.
	DedicatedIPID Nullable[string] `json:"dedicated_ip_id,omitzero"`
}

// DeletedObject is what a delete returns.
type DeletedObject struct {
	// Object is the kind of object deleted: domain, api_key, contact, segment, topic, broadcast, template or webhook.
	Object string `json:"object"`
	ID     string `json:"id"`
	// Deleted is always true.
	Deleted bool `json:"deleted"`
}

// DomainsService manages sending domains.
type DomainsService struct{ client *Client }

// List returns every domain.
//
// GET /domains
func (s *DomainsService) List(ctx context.Context, opts ...RequestOption) (*List[Domain], error) {
	return call[List[Domain]](ctx, s.c(), operation{method: http.MethodGet, path: "/domains"}, opts)
}

// Create adds a domain; the answer lists the DNS records to publish.
//
// POST /domains
func (s *DomainsService) Create(ctx context.Context, params CreateDomainParams, opts ...RequestOption) (*Domain, error) {
	return call[Domain](ctx, s.c(), operation{method: http.MethodPost, path: "/domains", body: params}, opts)
}

// Get returns a domain with its DNS records.
//
// GET /domains/{id}
func (s *DomainsService) Get(ctx context.Context, id string, opts ...RequestOption) (*Domain, error) {
	return call[Domain](ctx, s.c(), operation{method: http.MethodGet, path: pathf("/domains/%s", id)}, opts)
}

// Update changes a domain's settings.
//
// PATCH /domains/{id}
func (s *DomainsService) Update(ctx context.Context, id string, params UpdateDomainParams, opts ...RequestOption) (*Domain, error) {
	return call[Domain](ctx, s.c(), operation{method: http.MethodPatch, path: pathf("/domains/%s", id), body: params}, opts)
}

// Delete deletes a domain. Its queued and scheduled emails are canceled (status canceled, with the reason in
// Error).
//
// DELETE /domains/{id}
func (s *DomainsService) Delete(ctx context.Context, id string, opts ...RequestOption) (*DeletedObject, error) {
	return call[DeletedObject](ctx, s.c(), operation{method: http.MethodDelete, path: pathf("/domains/%s", id)}, opts)
}

// Verify checks the domain's DNS records now.
//
// POST /domains/{id}/verify
func (s *DomainsService) Verify(ctx context.Context, id string, opts ...RequestOption) (*Domain, error) {
	return call[Domain](ctx, s.c(), operation{method: http.MethodPost, path: pathf("/domains/%s/verify", id)}, opts)
}
