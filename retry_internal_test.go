package isent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock records the waits between attempts instead of sleeping.
type fakeClock struct {
	mu     sync.Mutex
	sleeps []time.Duration
}

func (f *fakeClock) sleep(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	f.sleeps = append(f.sleeps, d)
	f.mu.Unlock()
	return ctx.Err()
}

func (f *fakeClock) waits() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.sleeps...)
}

// server answers each attempt with the status and headers of script[n] (the last repeats) and counts attempts.
func server(t *testing.T, script ...func(w http.ResponseWriter)) (*httptest.Server, *atomic.Int32, *[]http.Header) {
	t.Helper()
	var n atomic.Int32
	var mu sync.Mutex
	var headers []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(n.Add(1)) - 1
		mu.Lock()
		headers = append(headers, r.Header.Clone())
		mu.Unlock()
		script[min(i, len(script)-1)](w)
	}))
	t.Cleanup(srv.Close)
	return srv, &n, &headers
}

func status(code int, header ...string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if code >= 400 {
			_, _ = io.WriteString(w, `{"statusCode":0,"name":"rate_limit_exceeded","message":"Slow down."}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"em_1","object":"list","has_more":false,"data":[]}`)
	}
}

func testClient(url string, clock *fakeClock, opts ...ClientOption) *Client {
	c := NewClient(append([]ClientOption{WithAPIKey("is_test_key"), WithBaseURL(url)}, opts...)...)
	c.sleep = clock.sleep
	c.jitter = func(n int64) int64 { return n - 1 } // the top of each backoff window
	return c
}

func TestRetryHonoursRetryAfterSeconds(t *testing.T) {
	srv, n, _ := server(t, status(429, "Retry-After", "3"), status(429, "Retry-After", "1.5"), status(200))
	clock := &fakeClock{}
	if _, err := testClient(srv.URL, clock).Domains.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 3 {
		t.Errorf("%d attempts, want 3", n.Load())
	}
	want := []time.Duration{3 * time.Second, 1500 * time.Millisecond}
	if got := clock.waits(); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("waits %v, want %v", got, want)
	}
}

func TestRetryHonoursRetryAfterDate(t *testing.T) {
	date := time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)
	srv, _, _ := server(t, status(503, "Retry-After", date), status(200))
	clock := &fakeClock{}
	if _, err := testClient(srv.URL, clock).Domains.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := clock.waits()
	if len(got) != 1 || got[0] <= 8*time.Second || got[0] > 10*time.Second {
		t.Errorf("waits %v, want about 10 s", got)
	}
}

func TestRetryAfterOverSixtySecondsIsNotWaited(t *testing.T) {
	srv, n, _ := server(t, status(429, "Retry-After", "61"))
	clock := &fakeClock{}
	_, err := testClient(srv.URL, clock).Domains.List(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 429 || apiErr.Name != ErrorNameRateLimitExceeded {
		t.Fatalf("want the 429 error, got %v", err)
	}
	if n.Load() != 1 || len(clock.waits()) != 0 {
		t.Errorf("%d attempts, waits %v: a retry-after over 60 s must not be waited for", n.Load(), clock.waits())
	}
	if apiErr.Header.Get("Retry-After") != "61" {
		t.Errorf("the error must carry the response headers")
	}
}

func TestBackoffIsFullJitterCapped(t *testing.T) {
	srv, n, _ := server(t, status(500))
	clock := &fakeClock{}
	_, err := testClient(srv.URL, clock, WithMaxRetries(6)).Domains.List(context.Background())
	if err == nil {
		t.Fatal("want an error")
	}
	if n.Load() != 7 {
		t.Errorf("%d attempts, want 7", n.Load())
	}
	ceilings := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second}
	got := clock.waits()
	if len(got) != len(ceilings) {
		t.Fatalf("waits %v", got)
	}
	for i, c := range ceilings {
		if got[i] != c-1 {
			t.Errorf("wait %d = %v, want just under %v", i, got[i], c)
		}
	}

	// The jitter is drawn below the ceiling.
	c := NewClient(WithAPIKey("k"))
	for attempt := range 10 {
		if d := c.backoff(attempt); d < 0 || d >= backoffCap {
			t.Errorf("backoff(%d) = %v", attempt, d)
		}
	}
}

func TestWhatIsRetried(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		call     func(c *Client) error
		attempts int32
	}{
		{"GET on 500", 500, func(c *Client) error { _, err := c.Domains.List(context.Background()); return err }, 3},
		{"GET on 502", 502, func(c *Client) error { _, err := c.Domains.List(context.Background()); return err }, 3},
		{"GET on 501", 501, func(c *Client) error { _, err := c.Domains.List(context.Background()); return err }, 1},
		{"GET on 400", 400, func(c *Client) error { _, err := c.Domains.List(context.Background()); return err }, 1},
		{"GET on 409", 409, func(c *Client) error { _, err := c.Domains.List(context.Background()); return err }, 1},
		{"keyed POST on 503", 503, func(c *Client) error {
			_, err := c.Events.Send(context.Background(), SendEventParams{Event: "x.y"})
			return err
		}, 3},
		{"plain POST on 503", 503, func(c *Client) error {
			_, err := c.Domains.Create(context.Background(), CreateDomainParams{Name: "a.dev"})
			return err
		}, 1},
		{"plain POST with an ignored WithIdempotencyKey on 429", 429, func(c *Client) error {
			_, err := c.Domains.Verify(context.Background(), "dom_1", WithIdempotencyKey("mine"))
			return err
		}, 1},
		{"DELETE on 500", 500, func(c *Client) error { _, err := c.Domains.Delete(context.Background(), "dom_1"); return err }, 1},
		{"PATCH on 500", 500, func(c *Client) error {
			_, err := c.Domains.Update(context.Background(), "dom_1", UpdateDomainParams{})
			return err
		}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, n, _ := server(t, status(tc.status))
			if err := tc.call(testClient(srv.URL, &fakeClock{})); err == nil {
				t.Fatal("want an error")
			}
			if n.Load() != tc.attempts {
				t.Errorf("%d attempts, want %d", n.Load(), tc.attempts)
			}
		})
	}
}

func TestRetriesReuseTheIdempotencyKey(t *testing.T) {
	srv, n, headers := server(t, status(500), status(429, "Retry-After", "0"), status(200))
	if _, err := testClient(srv.URL, &fakeClock{}).Emails.Send(context.Background(), SendEmailParams{To: []string{"a@x.dev"}}); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 3 {
		t.Fatalf("%d attempts", n.Load())
	}
	key := (*headers)[0].Get("Idempotency-Key")
	for i, h := range *headers {
		if got := h.Values("Idempotency-Key"); len(got) != 1 || got[0] != key {
			t.Errorf("attempt %d: Idempotency-Key %q, want %q once", i, got, key)
		}
	}
}

func TestPerCallMaxRetries(t *testing.T) {
	srv, n, _ := server(t, status(500))
	c := testClient(srv.URL, &fakeClock{}, WithMaxRetries(5))
	_, _ = c.Domains.List(context.Background(), WithMaxRetries(1))
	if n.Load() != 2 {
		t.Errorf("%d attempts, want 2", n.Load())
	}
	n.Store(0)
	_, _ = c.Domains.List(context.Background(), WithMaxRetries(-3))
	if n.Load() != 1 {
		t.Errorf("%d attempts, want 1", n.Load())
	}
}

// failingTransport fails the first `failures` round trips with a network error.
type failingTransport struct {
	failures int32
	n        atomic.Int32
}

func (f *failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.n.Add(1) <= f.failures {
		return nil, errors.New("connection reset by peer")
	}
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"object":"list","has_more":false,"data":[]}`)),
		Request:    r,
	}, nil
}

func TestNetworkErrorsAreRetried(t *testing.T) {
	ft := &failingTransport{failures: 2}
	clock := &fakeClock{}
	c := testClient("http://isent.test", clock, WithHTTPClient(&http.Client{Transport: ft}))
	if _, err := c.Domains.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ft.n.Load() != 3 || len(clock.waits()) != 2 {
		t.Errorf("%d attempts, waits %v", ft.n.Load(), clock.waits())
	}

	ft = &failingTransport{failures: 10}
	_, err := testClient("http://isent.test", &fakeClock{}, WithHTTPClient(&http.Client{Transport: ft})).Domains.List(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameNetworkError || apiErr.StatusCode != 0 || apiErr.Err == nil {
		t.Fatalf("want a network_error, got %#v", err)
	}
	if ft.n.Load() != 3 {
		t.Errorf("%d attempts, want 3", ft.n.Load())
	}

	ft = &failingTransport{failures: 10}
	_, _ = testClient("http://isent.test", &fakeClock{}, WithHTTPClient(&http.Client{Transport: ft})).Domains.Create(context.Background(), CreateDomainParams{Name: "a"})
	if ft.n.Load() != 1 {
		t.Errorf("a POST without a key is not retried: %d attempts", ft.n.Load())
	}
}

func TestAttemptTimeout(t *testing.T) {
	release := make(chan struct{})
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	clock := &fakeClock{}
	c := testClient(srv.URL, clock, WithTimeout(50*time.Millisecond), WithMaxRetries(1))
	_, err := c.Domains.List(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameTimeout {
		t.Fatalf("want a timeout, got %v", err)
	}
	if n.Load() != 2 {
		t.Errorf("%d attempts, want 2 (a timeout is retried)", n.Load())
	}
	if !strings.Contains(apiErr.Message, "50ms") {
		t.Errorf("message %q", apiErr.Message)
	}

	// A per-call timeout overrides the client's.
	n.Store(0)
	start := time.Now()
	_, err = testClient(srv.URL, clock, WithTimeout(time.Hour), WithMaxRetries(0)).Domains.List(context.Background(), WithTimeout(20*time.Millisecond))
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameTimeout || time.Since(start) > 10*time.Second {
		t.Fatalf("want a quick timeout, got %v", err)
	}
}

func TestCanceledContextIsAbortedAndNotRetried(t *testing.T) {
	var n atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		cancel()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	_, err := testClient(srv.URL, &fakeClock{}).Domains.List(ctx)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameAborted {
		t.Fatalf("want aborted, got %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) must hold")
	}
	if n.Load() != 1 {
		t.Errorf("%d attempts", n.Load())
	}

	// Already canceled: no request at all.
	n.Store(0)
	_, err = testClient(srv.URL, &fakeClock{}).Domains.List(ctx)
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameAborted || n.Load() != 0 {
		t.Fatalf("want aborted without a request, got %v after %d", err, n.Load())
	}
}

func TestContextDeadlineIsATimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := testClient(srv.URL, &fakeClock{}).Domains.List(ctx)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameTimeout || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a timeout wrapping DeadlineExceeded, got %v", err)
	}
}

func TestCancelDuringBackoff(t *testing.T) {
	srv, n, _ := server(t, status(503, "Retry-After", "30"))
	c := NewClient(WithAPIKey("k"), WithBaseURL(srv.URL))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := c.Domains.List(ctx)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Name != ErrorNameAborted {
		t.Fatalf("want aborted, got %v", err)
	}
	if time.Since(start) > 5*time.Second || n.Load() != 1 {
		t.Errorf("the wait must stop when the context ends (%v, %d attempts)", time.Since(start), n.Load())
	}
}

func TestSleepContext(t *testing.T) {
	if err := sleepContext(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if err := sleepContext(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"", 0, false},
		{"  ", 0, false},
		{"0", 0, true},
		{"2", 2 * time.Second, true},
		{"0.25", 250 * time.Millisecond, true},
		{"-1", 0, true},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"-Inf", 0, false},
		{"+Infinity", 0, false},
		{"1e999", 0, false},
		{"0x10", 0, false},
		{"1e12", 365 * 24 * time.Hour, true},
		{now.Add(5 * time.Second).Format(http.TimeFormat), 5 * time.Second, true},
		{now.Add(-5 * time.Second).Format(http.TimeFormat), 0, true},
		{"Thursday, 03-Dec-26 00:00:07 GMT", 7 * time.Second, true},
		{"Thu Dec  3 00:00:09 2026", 9 * time.Second, true},
		{"Thu, 03 Dec 2026 00:00:07 PST", 0, false},
		{"soon", 0, false},
	}
	// The dates are GMT whatever the local time zone, even one that names its own offset GMT.
	defer func(local *time.Location) { time.Local = local }(time.Local)
	for _, local := range []*time.Location{time.UTC, time.FixedZone("GMT", 5*3600), time.FixedZone("EST", -5*3600)} {
		time.Local = local
		for _, c := range cases {
			got, ok := parseRetryAfter(c.in, now)
			if got != c.want || ok != c.ok {
				t.Errorf("local %s: parseRetryAfter(%q) = %v, %v; want %v, %v", local, c.in, got, ok, c.want, c.ok)
			}
		}
	}
}

func TestUUIDv7(t *testing.T) {
	seen := map[string]bool{}
	before := time.Now().UnixMilli()
	for range 1000 {
		id := newUUIDv7()
		if len(id) != 36 || id[14] != '7' || !strings.ContainsRune("89ab", rune(id[19])) {
			t.Fatalf("not a UUID v7: %s", id)
		}
		if seen[id] {
			t.Fatalf("duplicate %s", id)
		}
		seen[id] = true
	}
	id := newUUIDv7()
	var ms int64
	for _, ch := range strings.ReplaceAll(id[:13], "-", "") {
		ms = ms<<4 | int64(strings.IndexRune("0123456789abcdef", ch))
	}
	if ms < before || ms > time.Now().UnixMilli() {
		t.Errorf("timestamp %d outside [%d, now]", ms, before)
	}
}

func TestEscapeSegment(t *testing.T) {
	cases := map[string]string{
		"em_1":                "em_1",
		"amira+x@example.com": "amira+x@example.com",
		"a/b":                 "a%2Fb",
		"a b?c#d":             "a%20b%3Fc%23d",
		"zoë":                 "zo%C3%AB",
		"-_.!~*'()":           "-_.!~*'()",
		"$&,:;=":              "%24%26%2C%3A%3B%3D",
	}
	for in, want := range cases {
		if got := escapeSegment(in); got != want {
			t.Errorf("escapeSegment(%q) = %q, want %q", in, got, want)
		}
	}
}
