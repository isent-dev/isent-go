package isent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	isent "isent.dev/go"
)

func sentAttachments(t *testing.T, s *stub) []map[string]string {
	t.Helper()
	var body struct {
		Attachments []map[string]string `json:"attachments"`
	}
	if err := json.Unmarshal(s.last(t).Body, &body); err != nil {
		t.Fatal(err)
	}
	return body.Attachments
}

func files(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files/report%20Q4.pdf", "/files/report Q4.pdf":
			w.Header().Set("Content-Type", "application/pdf; charset=binary")
			_, _ = io.WriteString(w, "%PDF")
		case "/files/plain":
			w.Header()["Content-Type"] = nil
			_, _ = io.WriteString(w, "plain")
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAttachmentSources(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invoice.txt")
	if err := os.WriteFile(path, []byte("invoice"), 0o600); err != nil {
		t.Fatal(err)
	}
	fs := files(t)
	s := newStub(t)

	fromFile := isent.AttachmentFromFile(path)
	renamed := isent.AttachmentFromFile(path)
	renamed.Filename = "renamed.txt"
	renamed.ContentType = "text/plain"
	params := isent.SendEmailParams{
		To: []string{"a@x.dev"},
		Attachments: []isent.Attachment{
			isent.AttachmentFromBytes("hello.txt", []byte("hello")),
			fromFile,
			renamed,
			isent.AttachmentFromReader("stream.csv", strings.NewReader("a,b\n1,2\n")),
			isent.AttachmentFromURL(fs.URL + "/files/report%20Q4.pdf"),
			isent.AttachmentFromURL(fs.URL + "/files/plain"),
			{Filename: "pre.txt", Content: "cHJl", ContentType: "text/plain"},
		},
	}
	if _, err := s.client().Emails.Send(ctx, params); err != nil {
		t.Fatal(err)
	}
	got := sentAttachments(t, s)
	want := []map[string]string{
		{"filename": "hello.txt", "content": "aGVsbG8="},
		{"filename": "invoice.txt", "content": "aW52b2ljZQ=="},
		{"filename": "renamed.txt", "content": "aW52b2ljZQ==", "content_type": "text/plain"},
		{"filename": "stream.csv", "content": "YSxiCjEsMgo="},
		{"filename": "report Q4.pdf", "content": "JVBERg==", "content_type": "application/pdf"},
		{"filename": "plain", "content": "cGxhaW4="},
		{"filename": "pre.txt", "content": "cHJl", "content_type": "text/plain"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		for k, v := range want[i] {
			if got[i][k] != v {
				t.Errorf("attachment %d: %s = %q, want %q", i, k, got[i][k], v)
			}
		}
		if len(got[i]) != len(want[i]) {
			t.Errorf("attachment %d: %v, want %v", i, got[i], want[i])
		}
	}

	// The caller's params are left alone.
	if params.Attachments[1].Content != "" {
		t.Error("Send must not change the caller's attachments")
	}
}

func TestAttachmentContentID(t *testing.T) {
	s := newStub(t, reply{Body: `{"id":"em_1"}`}, reply{Body: `{"id":"em_1","attachments":[
		{"filename":"logo.png","contentType":"image/png","content_id":"logo@example.org","size":"3"},
		{"filename":"note.txt","contentType":"text/plain","size":1}
	]}`})
	client := s.client()
	logo := isent.AttachmentFromReader("logo.png", strings.NewReader("png"))
	logo.ContentType = "image/png"
	logo.ContentID = "logo@example.org"
	sent, err := client.Emails.Send(ctx, isent.SendEmailParams{
		From: "sender@example.org", To: []string{"to@example.org"}, Subject: isent.String("Logo"),
		HTML:        isent.String(`<img src="cid:logo@example.org">`),
		Attachments: []isent.Attachment{logo, isent.AttachmentFromBytes("note.txt", []byte("x"))},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []map[string]string{
		{"filename": "logo.png", "content_type": "image/png", "content_id": "logo@example.org", "content": "cG5n"},
		{"filename": "note.txt", "content": "eA=="},
	}
	if got := sentAttachments(t, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
	msg, err := client.Emails.Get(ctx, sent.ID)
	if err != nil {
		t.Fatal(err)
	}
	metadata := []isent.EmailAttachment{
		{Filename: "logo.png", ContentType: "image/png", ContentID: logo.ContentID, Size: 3},
		{Filename: "note.txt", ContentType: "text/plain", Size: 1},
	}
	if !reflect.DeepEqual(msg.Attachments, metadata) {
		t.Errorf("received %v, want %v", msg.Attachments, metadata)
	}
}

type blockingReader struct{ release chan struct{} }

func (b blockingReader) Read([]byte) (int, error) {
	<-b.release
	return 0, io.EOF
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("disk on fire") }

func TestAttachmentFailures(t *testing.T) {
	fs := files(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	cases := []struct {
		name    string
		a       isent.Attachment
		ctx     context.Context
		opts    []isent.RequestOption
		errName isent.ErrorName
	}{
		{"missing file", isent.AttachmentFromFile(filepath.Join(t.TempDir(), "nope.pdf")), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"URL 404", isent.AttachmentFromURL(fs.URL + "/missing.pdf"), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"relative URL", isent.AttachmentFromURL("/files/a.pdf"), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"bad scheme", isent.AttachmentFromURL("ftp://x.dev/a.pdf"), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"unparsable URL", isent.AttachmentFromURL("http://[::1"), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"unreachable URL", isent.AttachmentFromURL("http://127.0.0.1:1/a.pdf"), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"no filename", isent.Attachment{Content: "YQ=="}, ctx, nil, isent.ErrorNameInvalidAttachment},
		{"URL without a name", isent.AttachmentFromURL(fs.URL), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"nil reader", isent.AttachmentFromReader("x", nil), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"broken reader", isent.AttachmentFromReader("x", brokenReader{}), ctx, nil, isent.ErrorNameInvalidAttachment},
		{"slow URL", isent.AttachmentFromURL(fs.URL + "/slow"), ctx, []isent.RequestOption{isent.WithTimeout(50 * time.Millisecond)}, isent.ErrorNameTimeout},
		{"blocked reader", isent.AttachmentFromReader("x", blockingReader{release}), ctx, []isent.RequestOption{isent.WithTimeout(50 * time.Millisecond)}, isent.ErrorNameTimeout},
		{"canceled", isent.AttachmentFromURL(fs.URL + "/files/plain"), canceled, nil, isent.ErrorNameAborted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStub(t)
			_, err := s.client().Emails.Send(tc.ctx, isent.SendEmailParams{To: []string{"a@x.dev"}, Attachments: []isent.Attachment{tc.a}}, tc.opts...)
			var apiErr *isent.Error
			if !errors.As(err, &apiErr) || apiErr.Name != tc.errName {
				t.Fatalf("want %s, got %v", tc.errName, err)
			}
			if len(s.all()) != 0 {
				t.Error("the email must not be sent")
			}
		})
	}
}

func TestReaderCancelDuringRead(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	s := newStub(t)
	_, err := s.client().Emails.Send(c, isent.SendEmailParams{To: []string{"a@x.dev"},
		Attachments: []isent.Attachment{isent.AttachmentFromReader("x", blockingReader{release})}})
	var apiErr *isent.Error
	if !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameAborted || !errors.Is(err, context.Canceled) {
		t.Fatalf("want aborted, got %v", err)
	}
}

func TestAttachmentErrorsRedactSignedURLCredentials(t *testing.T) {
	fs := files(t)
	s := newStub(t)
	for _, signed := range []string{
		strings.Replace(fs.URL, "http://", "http://user:pass@", 1) + "/dl/tok_path_secret/report.pdf?X-Amz-Signature=secret_sig#frag",
		"http://user:pass@127.0.0.1:1/dl/tok_path_secret/report.pdf?X-Amz-Signature=secret_sig#frag",
	} {
		_, err := s.client().Emails.Send(context.Background(), isent.SendEmailParams{
			To:          []string{"a@x.dev"},
			Attachments: []isent.Attachment{isent.AttachmentFromURL(signed)},
		})
		if err == nil {
			t.Fatal("expected error")
		}
		for cur := err; cur != nil; cur = errors.Unwrap(cur) {
			msg := cur.Error()
			if strings.Contains(msg, "tok_path_secret") || strings.Contains(msg, "report.pdf") || strings.Contains(msg, "secret_sig") || strings.Contains(msg, "user:pass") || strings.Contains(msg, "#frag") {
				t.Fatalf("signed URL credentials leaked in error chain: %s", msg)
			}
		}
		if errors.Unwrap(err) != nil {
			t.Fatalf("expected nil unwrapped transport cause on URL download error, got %T: %v", errors.Unwrap(err), errors.Unwrap(err))
		}
	}
	for _, bad := range []string{"ftp://user:pass@files.example.com/a.pdf?sig=secret_sig", "http://user:pass@[::1?sig=secret_sig"} {
		_, badErr := s.client().Emails.Send(context.Background(), isent.SendEmailParams{
			To:          []string{"a@x.dev"},
			Attachments: []isent.Attachment{isent.AttachmentFromURL(bad)},
		})
		if badErr == nil || !strings.Contains(badErr.Error(), "<invalid-url>") || strings.Contains(badErr.Error(), "files.example.com") || strings.Contains(badErr.Error(), "user:pass") || strings.Contains(badErr.Error(), "secret_sig") || errors.Unwrap(badErr) != nil {
			t.Fatalf("credentials or parser cause leaked on rejected URL: %v (unwrap: %v)", badErr, errors.Unwrap(badErr))
		}
	}

	var gotReferer string
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReferer = r.Header.Get("Referer")
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(dest.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL+"/final.txt", http.StatusFound)
	}))
	t.Cleanup(origin.Close)
	_, redirErr := s.client().Emails.Send(context.Background(), isent.SendEmailParams{
		To:          []string{"a@x.dev"},
		Attachments: []isent.Attachment{isent.AttachmentFromURL(origin.URL + "/start.txt?X-Amz-Signature=secret_sig")},
	})
	if redirErr != nil {
		t.Fatalf("unexpected redirect download error: %v", redirErr)
	}
	if gotReferer != "" {
		t.Fatalf("expected Referer header stripped on attachment redirect, got %q", gotReferer)
	}

	// Out-of-range HTTP status codes from a custom RoundTripper never interpolate bogus values into errors.
	badStatusClient := &http.Client{Transport: outOfRangeStatusTransport{}}
	customIsent := isent.NewClient(isent.WithAPIKey("is_test_key"), isent.WithHTTPClient(badStatusClient))
	_, badStatusErr := customIsent.Emails.Send(context.Background(), isent.SendEmailParams{
		To:          []string{"a@x.dev"},
		Attachments: []isent.Attachment{isent.AttachmentFromURL("https://files.acme.com/a.pdf?sig=secret_sig")},
	})
	if badStatusErr == nil || badStatusErr.Error() == "" || strings.Contains(badStatusErr.Error(), "42") || strings.Contains(badStatusErr.Error(), "secret_sig") {
		t.Fatalf("expected sanitized attachment error for out-of-range status, got %v", badStatusErr)
	}

	// An injected transport error implementing As(any) bool cannot spoof SDK-owned redirect refusal text.
	spoofClient := &http.Client{Transport: spoofedAsErrorTransport{}}
	spoofIsent := isent.NewClient(isent.WithAPIKey("is_test_key"), isent.WithHTTPClient(spoofClient))
	_, spoofErr := spoofIsent.Emails.Send(context.Background(), isent.SendEmailParams{
		To:          []string{"a@x.dev"},
		Attachments: []isent.Attachment{isent.AttachmentFromURL("https://files.acme.com/a.pdf?sig=secret_sig")},
	})
	if spoofErr == nil || strings.Contains(spoofErr.Error(), "spoofed_transport_secret") || strings.Contains(spoofErr.Error(), "secret_sig") {
		t.Fatalf("expected fixed attachment diagnostic without transport-spoofed As text, got %v", spoofErr)
	}

	finalTokenURL := "https://user:pass@files.example.com/dl/tok_final_segment?X-Amz-Signature=secret_sig#frag"
	urlAtt := isent.AttachmentFromURL(finalTokenURL)
	if urlAtt.Filename != "tok_final_segment" {
		t.Fatalf("expected URL-derived Filename field to remain tok_final_segment, got %q", urlAtt.Filename)
	}
	for _, formatted := range []string{
		fmt.Sprint(urlAtt),
		fmt.Sprintf("%v", urlAtt),
		fmt.Sprintf("%+v", urlAtt),
		fmt.Sprintf("%#v", urlAtt),
		fmt.Sprintf("%s", urlAtt),
	} {
		if !strings.Contains(formatted, "https://files.example.com") || !strings.Contains(formatted, "[from-url]") {
			t.Fatalf("expected origin and [from-url] in debug output, got %q", formatted)
		}
		for _, secret := range []string{"tok_final_segment", "secret_sig", "user:pass", "#frag"} {
			if strings.Contains(formatted, secret) {
				t.Fatalf("attachment debug output leaked %q: %q", secret, formatted)
			}
		}
	}

	namedURLAtt := isent.AttachmentFromURL(finalTokenURL)
	namedURLAtt.Filename = "invoice.pdf"
	namedDbg := fmt.Sprintf("%#v", namedURLAtt)
	if !strings.Contains(namedDbg, "invoice.pdf") || strings.Contains(namedDbg, "tok_final_segment") || strings.Contains(namedDbg, "secret_sig") {
		t.Fatalf("expected caller-set Filename without URL secrets, got %q", namedDbg)
	}

	bytesDbg := fmt.Sprintf("%+v", isent.AttachmentFromBytes("secret.txt", []byte("top_secret_bytes")))
	if !strings.Contains(bytesDbg, "<24 base64 chars>") || strings.Contains(bytesDbg, "top_secret_bytes") || strings.Contains(bytesDbg, "dG9wX3NlY3JldF9ieXRlcw==") {
		t.Fatalf("expected inline attachment bytes redacted in debug output, got %q", bytesDbg)
	}
}

type outOfRangeStatusTransport struct{}

func (outOfRangeStatusTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: 42,
		Header:     make(http.Header),
		Body:       http.NoBody,
	}, nil
}

type spoofedAsError struct{}

func (spoofedAsError) Error() string { return "raw_transport_secret" }

func (spoofedAsError) As(target any) bool {
	rv := reflect.ValueOf(target)
	if rv.Kind() == reflect.Pointer && !rv.IsNil() && rv.Elem().Kind() == reflect.String && rv.Elem().CanSet() {
		rv.Elem().SetString("spoofed_transport_secret")
		return true
	}
	return false
}

type spoofedAsErrorTransport struct{}

func (spoofedAsErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, spoofedAsError{}
}
