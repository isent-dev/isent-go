package isent

import (
	"context"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is the API's base URL.
const DefaultBaseURL = "https://api.isent.dev/v1"

const (
	defaultTimeout    = 30 * time.Second
	defaultMaxRetries = 2
)

type clientConfig struct {
	apiKey     string
	apiKeySet  bool
	baseURL    string
	httpClient *http.Client
	// downloadClient fetches URL attachments: httpClient, following only http(s) redirects (see attachments.go).
	downloadClient *http.Client
	timeout        time.Duration
	maxRetries     int
	headers        http.Header
}

// Client is the isent API client. Its fields group the operations by resource, nested resources included
// (client.Contacts.Topics). A Client is safe for concurrent use; make one with NewClient and reuse it. The services are
// values rather than pointers, so a zero-value Client never dereferences nil: each call fails with missing_api_key.
type Client struct {
	// Emails sends, simulates, lists, reschedules and cancels emails.
	Emails EmailsService
	// ReceivedEmails lists inbound messages and retrieves their contents and attachments.
	ReceivedEmails ReceivedEmailsService
	// Domains manages sending domains.
	Domains DomainsService
	// APIKeys manages API keys.
	APIKeys APIKeysService
	// Contacts manages contacts and their topic subscriptions.
	Contacts ContactsService
	// Segments manages segments and their contacts.
	Segments SegmentsService
	// Topics manages subscription topics.
	Topics TopicsService
	// Broadcasts manages broadcasts.
	Broadcasts BroadcastsService
	// Templates manages templates.
	Templates TemplatesService
	// Events sends events that start automations.
	Events EventsService
	// Webhooks manages webhook endpoints and their deliveries. Verify webhook requests with the
	// isent.dev/go/webhooks package.
	Webhooks WebhooksService
	// Suppressions manages the suppression list.
	Suppressions SuppressionsService

	// cfg is behind a pointer so that fmt, which cannot call Format on the unexported client field of a service,
	// prints its address rather than the API key.
	cfg *clientConfig
	// sleep waits between attempts; tests replace it.
	sleep func(ctx context.Context, d time.Duration) error
	// jitter returns a number in [0, n); tests replace it.
	jitter func(n int64) int64
}

// NewClient returns a client. Without WithAPIKey it reads the ISENT_API_KEY environment variable; when there is no
// key, every call fails with an *Error named missing_api_key.
//
//	client := isent.NewClient(isent.WithAPIKey("is_live_..."))
func NewClient(opts ...ClientOption) *Client {
	cfg := clientConfig{
		httpClient: http.DefaultClient,
		timeout:    defaultTimeout,
		maxRetries: defaultMaxRetries,
		headers:    http.Header{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt.applyClient(&cfg)
		}
	}
	if !cfg.apiKeySet {
		cfg.apiKey = os.Getenv("ISENT_API_KEY")
	}
	cfg.apiKey = strings.TrimSpace(cfg.apiKey)
	if cfg.baseURL == "" {
		cfg.baseURL = os.Getenv("ISENT_BASE_URL")
	}
	if cfg.baseURL == "" {
		cfg.baseURL = DefaultBaseURL
	}
	cfg.baseURL = strings.TrimRight(cfg.baseURL, "/")
	if cfg.timeout <= 0 {
		cfg.timeout = defaultTimeout
	}
	// Copies of the caller's client (its Transport and Jar are shared), so that setting CheckRedirect leaves theirs
	// alone. API requests never follow a redirect: the API key would go along. A 3xx answer is an error.
	api, download := *cfg.httpClient, *cfg.httpClient
	api.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	download.CheckRedirect = checkDownloadRedirect
	cfg.httpClient, cfg.downloadClient = &api, &download

	c := &Client{cfg: &cfg, sleep: sleepContext, jitter: rand.Int64N}
	c.Emails = EmailsService{c}
	c.ReceivedEmails = ReceivedEmailsService{client: c, Attachments: ReceivedEmailAttachmentsService{c}}
	c.Domains = DomainsService{c}
	c.APIKeys = APIKeysService{c}
	c.Contacts = ContactsService{client: c, Topics: ContactTopicsService{c}}
	c.Segments = SegmentsService{client: c, Contacts: SegmentContactsService{c}}
	c.Topics = TopicsService{c}
	c.Broadcasts = BroadcastsService{c}
	c.Templates = TemplatesService{c}
	c.Events = EventsService{c}
	c.Webhooks = WebhooksService{client: c, Deliveries: WebhookDeliveriesService{c}}
	c.Suppressions = SuppressionsService{c}
	return c
}

// errNoClient is the error of a call on a Client that NewClient did not make: the services of a zero-value Client
// have no client, so no API key.
func errNoClient() *Error {
	return &Error{
		Name:    ErrorNameMissingAPIKey,
		Message: "This isent.Client was not made with isent.NewClient, so it has no API key: use client := isent.NewClient(...).",
	}
}

// The services' client: nil for the service of a zero-value Client, a service made by hand or a nil service pointer,
// and the call then fails with errNoClient instead of a nil dereference.

func (s *APIKeysService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *BroadcastsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *ContactsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *ContactTopicsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *DomainsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *EmailsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *EventsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *ReceivedEmailsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *ReceivedEmailAttachmentsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *SegmentsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *SegmentContactsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *TemplatesService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *SuppressionsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *TopicsService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *WebhooksService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}

func (s *WebhookDeliveriesService) c() *Client {
	if s == nil {
		return nil
	}
	return s.client
}
