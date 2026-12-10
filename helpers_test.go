package isent_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	isent "isent.dev/go"
)

// recorded is a request the stub received.
type recorded struct {
	Method  string
	Path    string // escaped, as sent
	Query   string // raw query
	Header  http.Header
	Body    []byte
	Attempt int
}

// reply is one canned answer.
type reply struct {
	Status int
	Header map[string]string
	Body   string
}

// stub is an HTTP server that records every request and answers from a script (the last reply repeats).
type stub struct {
	*httptest.Server
	mu       sync.Mutex
	requests []recorded
	replies  []reply
	handler  func(w http.ResponseWriter, r *http.Request, n int) bool
}

func newStub(t *testing.T, replies ...reply) *stub {
	t.Helper()
	s := &stub{replies: replies}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		n := len(s.requests)
		s.requests = append(s.requests, recorded{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Clone(), body, n})
		rep := reply{Status: 200, Body: "{}"}
		if len(s.replies) > 0 {
			rep = s.replies[min(n, len(s.replies)-1)]
		}
		handler := s.handler
		s.mu.Unlock()
		if handler != nil && handler(w, r, n) {
			return
		}
		for k, v := range rep.Header {
			w.Header().Set(k, v)
		}
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json")
		}
		status := rep.Status
		if status == 0 {
			status = 200
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, rep.Body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *stub) all() []recorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recorded(nil), s.requests...)
}

func (s *stub) last(t *testing.T) recorded {
	t.Helper()
	all := s.all()
	if len(all) == 0 {
		t.Fatal("no request was sent")
	}
	return all[len(all)-1]
}

// client returns a client pointed at the stub, without retries unless opts say otherwise.
func (s *stub) client(opts ...isent.ClientOption) *isent.Client {
	base := []isent.ClientOption{isent.WithAPIKey("is_test_key"), isent.WithBaseURL(s.URL), isent.WithMaxRetries(0)}
	return isent.NewClient(append(base, opts...)...)
}

// jsonEqual reports whether two JSON documents are equal, ignoring formatting and key order.
func jsonEqual(t *testing.T, got []byte, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("not JSON: %s", got)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("bad expectation: %s", want)
	}
	return reflect.DeepEqual(a, b)
}
