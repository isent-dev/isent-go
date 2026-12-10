package isent_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	isent "isent.dev/go"
)

func TestDotPathParametersAreRefused(t *testing.T) {
	s := newStub(t)
	c := s.client()
	ctx := context.Background()
	calls := map[string]func() error{
		"empty id":       func() error { _, err := c.Emails.Get(ctx, ""); return err },
		"dot":            func() error { _, err := c.Domains.Delete(ctx, "."); return err },
		"dot dot":        func() error { _, err := c.Emails.Get(ctx, ".."); return err },
		"second id":      func() error { _, err := c.Webhooks.Deliveries.Replay(ctx, "wh_1", ".."); return err },
		"empty first id": func() error { _, err := c.Webhooks.Deliveries.Replay(ctx, "", "del_1"); return err },
		"address":        func() error { _, err := c.Suppressions.Delete(ctx, ".."); return err },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			var apiErr *isent.Error
			if err := call(); !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameValidationError || apiErr.StatusCode != 0 {
				t.Fatalf("want validation_error without a status, got %v", err)
			}
		})
	}
	if n := len(s.all()); n != 0 {
		t.Fatalf("%d requests were sent", n)
	}
}

func TestIDsWithDotsAreSent(t *testing.T) {
	s := newStub(t, reply{Body: `{"id":"em_1"}`})
	c := s.client()
	for _, id := range []string{"...", "../x", "first.last@example.com"} {
		if _, err := c.Emails.Get(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	var paths []string
	for _, r := range s.all() {
		paths = append(paths, r.Path)
	}
	if got := strings.Join(paths, " "); got != "/emails/... /emails/..%2Fx /emails/first.last@example.com" {
		t.Fatalf("paths %s", got)
	}
}

func TestAPIRequestsNeverFollowRedirects(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	s := newStub(t, reply{Status: http.StatusTemporaryRedirect, Header: map[string]string{"Location": other.URL + "/v1/domains/dom_1"}})
	// The caller's own client follows redirects; the SDK must not, and must leave the caller's client as it was.
	own := &http.Client{}
	_, err := s.client(isent.WithHTTPClient(own), isent.WithMaxRetries(2)).Domains.Get(context.Background(), "dom_1")
	var apiErr *isent.Error
	if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameUnknownError || apiErr.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("want unknown_error 307, got %v", err)
	}
	if n := len(s.all()); n != 1 || elsewhere.Load() != 0 {
		t.Fatalf("%d requests to the API, %d elsewhere", n, elsewhere.Load())
	}
	if own.CheckRedirect != nil {
		t.Fatal("the caller's client was changed")
	}
}

// downloads serves URL attachments: redirect chains, endless bodies and a declared size.
func downloads(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.txt":
			http.Redirect(w, r, "/b.txt", http.StatusFound)
		case "/b.txt":
			_, _ = io.WriteString(w, "b")
		case "/to-file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/endless":
			chunk := make([]byte, 64<<10)
			for {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		case "/declared":
			w.Header().Set("Content-Length", "3145729")
			_, _ = io.WriteString(w, "x")
		case "/exact":
			_, _ = w.Write(make([]byte, 3<<20))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestURLAttachmentDownloads(t *testing.T) {
	dl := downloads(t)
	send := func(s *stub, url string) error {
		_, err := s.client().Emails.Send(context.Background(), isent.SendEmailParams{
			To: []string{"a@x.dev"}, Attachments: []isent.Attachment{isent.AttachmentFromURL(url)},
		})
		return err
	}

	t.Run("follows an http(s) redirect", func(t *testing.T) {
		s := newStub(t)
		if err := send(s, dl.URL+"/a.txt"); err != nil {
			t.Fatal(err)
		}
		if got := sentAttachments(t, s)[0]["content"]; got != "Yg==" {
			t.Fatalf("content %q", got)
		}
	})
	t.Run("sends exactly 3 MB", func(t *testing.T) {
		s := newStub(t)
		if err := send(s, dl.URL+"/exact"); err != nil {
			t.Fatal(err)
		}
	})

	refused := []struct{ path, message string }{
		{"/to-file", "it redirects to file:, which is not followed"},
		{"/loop", "more than 10 redirects"},
		{"/endless", "larger than 3 MB, the API's limit for an email's attachments"},
		{"/declared", "larger than 3 MB"},
	}
	for _, tc := range refused {
		t.Run(tc.path, func(t *testing.T) {
			s := newStub(t)
			err := send(s, dl.URL+tc.path)
			var apiErr *isent.Error
			if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameInvalidAttachment || !strings.Contains(apiErr.Message, tc.message) {
				t.Fatalf("want invalid_attachment %q, got %v", tc.message, err)
			}
			if len(s.all()) != 0 {
				t.Fatal("the email must not be sent")
			}
		})
	}
}

func TestDownloadRedirectFromHTTPSToHTTPIsRefused(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "x") }))
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/a.txt", http.StatusFound)
	}))
	t.Cleanup(secure.Close)
	s := newStub(t)
	_, err := s.client(isent.WithHTTPClient(secure.Client())).Emails.Send(context.Background(), isent.SendEmailParams{
		To: []string{"a@x.dev"}, Attachments: []isent.Attachment{isent.AttachmentFromURL(secure.URL + "/a.txt")},
	})
	var apiErr *isent.Error
	if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameInvalidAttachment || !strings.Contains(apiErr.Message, "redirects to http:") {
		t.Fatalf("want invalid_attachment, got %v", err)
	}
}
