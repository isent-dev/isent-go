package isent

import (
	"net/http"
	"time"
)

// ClientOption configures a Client: pass it to NewClient.
type ClientOption interface {
	applyClient(*clientConfig)
}

// RequestOption configures one call: pass it as the last arguments of any method.
type RequestOption interface {
	applyRequest(*requestConfig)
}

// Option works both for the client (NewClient) and for one call.
type Option interface {
	ClientOption
	RequestOption
}

type clientOptionFunc func(*clientConfig)

func (f clientOptionFunc) applyClient(c *clientConfig) { f(c) }

type requestOptionFunc func(*requestConfig)

func (f requestOptionFunc) applyRequest(c *requestConfig) { f(c) }

type sharedOption struct {
	client  func(*clientConfig)
	request func(*requestConfig)
}

func (o sharedOption) applyClient(c *clientConfig)   { o.client(c) }
func (o sharedOption) applyRequest(c *requestConfig) { o.request(c) }

// WithAPIKey sets the API key (is_live_... or is_test_...). Default: the ISENT_API_KEY environment variable.
func WithAPIKey(key string) ClientOption {
	return clientOptionFunc(func(c *clientConfig) { c.apiKey = key; c.apiKeySet = true })
}

// WithBaseURL sets the API's base URL. Default: the ISENT_BASE_URL environment variable, else
// https://api.isent.dev/v1.
func WithBaseURL(url string) ClientOption {
	return clientOptionFunc(func(c *clientConfig) { c.baseURL = url })
}

// WithHTTPClient sets the HTTP client that sends requests (and downloads URL attachments). Default:
// http.DefaultClient. The SDK applies its own timeout per attempt; see WithTimeout. It uses copies of the client with
// its own redirect policy (API requests follow none), so the client you pass is left unchanged.
func WithHTTPClient(client *http.Client) ClientOption {
	return clientOptionFunc(func(c *clientConfig) {
		if client != nil {
			c.httpClient = client
		}
	})
}

// WithTimeout sets how long one attempt may take, reading the response included (default 30 s). On the client it
// is the default for every call; on a call it overrides it. URL and reader attachments are read within it too.
func WithTimeout(d time.Duration) Option {
	return sharedOption{
		client:  func(c *clientConfig) { c.timeout = d },
		request: func(c *requestConfig) { c.timeout = d },
	}
}

// WithMaxRetries sets how many times a failed attempt is retried (default 2). Only safe requests are retried: GETs,
// and sends carrying an Idempotency-Key.
func WithMaxRetries(n int) Option {
	if n < 0 {
		n = 0
	}
	return sharedOption{
		client:  func(c *clientConfig) { c.maxRetries = n },
		request: func(c *requestConfig) { c.maxRetries = &n },
	}
}

// WithHeader adds a request header: to every request on the client, or to one call. The SDK's own Authorization
// header cannot be replaced.
//
// On emails.send, emails.batch and events.send, an Idempotency-Key header passed to one call counts as
// WithIdempotencyKey, but one set on the client is ignored: a fixed key would make every later send a replay of the
// first, so those emails would never go out. Other operations never send an Idempotency-Key header.
func WithHeader(key, value string) Option {
	return sharedOption{
		client:  func(c *clientConfig) { c.headers.Set(key, value) },
		request: func(c *requestConfig) { c.headers.Set(key, value) },
	}
}

// WithIdempotencyKey sets the Idempotency-Key of emails.send, emails.batch or events.send, instead of the UUID v7 the
// SDK generates. Retrying with the same key (from a queue, a later process) within 24 hours returns the first
// response instead of sending again. A blank key counts as none. Other operations take no key and ignore it.
//
// It is a per-call option on purpose: there is no client-wide key, and an Idempotency-Key header set on the client
// with WithHeader is ignored (by every operation), since one key for every send would turn each later send into a
// replay of the first.
func WithIdempotencyKey(key string) RequestOption {
	return requestOptionFunc(func(c *requestConfig) { c.idempotencyKey = key })
}

// WithResponse stores the HTTP response of the call (status, headers, request id) in dst, also when the call fails.
func WithResponse(dst *Response) RequestOption {
	return requestOptionFunc(func(c *requestConfig) { c.response = dst })
}
