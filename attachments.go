package isent

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"time"
)

// Attachment is a file sent with an email. Set Content to base64 yourself, or build one with AttachmentFromBytes,
// AttachmentFromFile, AttachmentFromReader or AttachmentFromURL; the last three are read when the email is sent,
// within the call's context and timeout. An attachment that cannot be read fails the send with an *Error named
// invalid_attachment (or aborted or timeout, like the request itself).
type Attachment struct {
	// Filename is 1 to 255 characters. Its extension sets the MIME type when ContentType is empty.
	Filename string `json:"filename"`
	// Content is the file's content, base64.
	Content string `json:"content"`
	// ContentType is the MIME type, e.g. application/pdf. Optional: empty leaves it out, and a URL attachment then
	// takes the type the server answers with.
	ContentType string `json:"content_type,omitempty"`
	// ContentID makes the attachment inline. Supply a unique ID of 1 to 78 characters without angle brackets
	// or the cid: prefix, e.g. "logo" for <img src="cid:logo">. Empty leaves it out.
	ContentID string `json:"content_id,omitempty"`

	// source is read when sending (file, reader or URL); nil when Content is set.
	source          attachmentSource
	derivedFilename string
}

type attachmentShown struct {
	Filename    string `json:"filename,omitempty"`
	Content     string `json:"content,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	URL         string `json:"url,omitempty"`
	Path        string `json:"path,omitempty"`
}

func (a Attachment) shown() attachmentShown {
	filename := a.Filename
	if a.derivedFilename != "" && filename == a.derivedFilename {
		filename = "[from-url]"
	}
	out := attachmentShown{
		Filename:    filename,
		ContentType: a.ContentType,
	}
	if a.Content != "" {
		out.Content = fmt.Sprintf("<%d base64 chars>", len(a.Content))
	}
	switch src := a.source.(type) {
	case urlSource:
		out.URL = shownRawURL(src.raw)
	case fileSource:
		out.Path = string(src)
	case readerSource:
		out.Content = "<reader>"
	}
	return out
}

// Format prints the attachment with URL credentials, URL-derived filenames and inline content redacted, for every verb.
func (a Attachment) Format(f fmt.State, verb rune) {
	formatShown(f, verb, a.shown(), "isent.attachmentShown", "isent.Attachment")
}

// String returns the attachment with URL credentials, URL-derived filenames and inline content redacted.
func (a Attachment) String() string { return fmt.Sprint(a) }

// GoString returns the attachment as Go syntax, with URL credentials, URL-derived filenames and inline content redacted.
func (a Attachment) GoString() string { return fmt.Sprintf("%#v", a) }

// LogValue logs the attachment with URL credentials, URL-derived filenames and inline content redacted (log/slog).
func (a Attachment) LogValue() slog.Value { return slog.AnyValue(a.shown()) }

type attachmentSource interface {
	read(ctx context.Context, c *Client) (data []byte, contentType string, err error)
}

// AttachmentFromBytes returns an attachment with data as its content.
func AttachmentFromBytes(filename string, data []byte) Attachment {
	return Attachment{Filename: filename, Content: base64.StdEncoding.EncodeToString(data)}
}

// AttachmentFromFile returns an attachment read from the file at path when the email is sent. Its filename is the
// file's name; change Filename to send it under another.
func AttachmentFromFile(path string) Attachment {
	return Attachment{Filename: filepath.Base(path), source: fileSource(path)}
}

// AttachmentFromReader returns an attachment whose content is read from r when the email is sent. When the call's
// context ends or its timeout passes first, the send fails without waiting for r.
func AttachmentFromReader(filename string, r io.Reader) Attachment {
	return Attachment{Filename: filename, source: readerSource{r}}
}

// AttachmentFromURL returns an attachment downloaded from rawURL (with the client's HTTP client) when the email is
// sent. Its filename is the URL's last path segment and its MIME type the response's content-type, unless you set
// Filename or ContentType.
func AttachmentFromURL(rawURL string) Attachment {
	derived := ""
	if u, err := url.Parse(rawURL); err == nil {
		if name := path.Base(u.Path); name != "/" && name != "." {
			derived = name
		}
	}
	return Attachment{
		Filename:        derived,
		source:          urlSource{raw: rawURL},
		derivedFilename: derived,
	}
}

func invalidAttachment(message string, cause error) *Error {
	return &Error{Name: ErrorNameInvalidAttachment, Message: message, Err: cause}
}

type fileSource string

func (p fileSource) read(context.Context, *Client) ([]byte, string, error) {
	data, err := os.ReadFile(string(p))
	if err != nil {
		return nil, "", invalidAttachment(fmt.Sprintf("Could not read the attachment %s: %v", string(p), err), err)
	}
	return data, "", nil
}

type readerSource struct{ r io.Reader }

func (s readerSource) read(ctx context.Context, _ *Client) ([]byte, string, error) {
	if s.r == nil {
		return nil, "", invalidAttachment("The attachment's reader is nil.", nil)
	}
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := io.ReadAll(s.r)
		done <- result{data, err}
	}()
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case res := <-done:
		if res.err != nil {
			return nil, "", invalidAttachment("Could not read the attachment: "+res.err.Error(), res.err)
		}
		return res.data, "", nil
	}
}

// maxAttachmentBytes is the API's limit for an email's attachments (3 MB). A URL attachment's download stops past it.
const maxAttachmentBytes = 3 << 20

// maxRedirects is how many redirects a URL attachment's download follows.
const maxRedirects = 10

type downloadRedirectStateKey struct{}

type downloadRedirectState struct {
	reason string
}

var errRefusedRedirect = errors.New("redirect not followed")

// checkDownloadRedirect follows a download's redirect only to http or https, never from https to http, and at most
// maxRedirects times, stripping Go's auto-populated Referer header so signed URL query parameters never reach redirect hops.
func checkDownloadRedirect(req *http.Request, via []*http.Request) error {
	req.Header.Del("Referer")
	if len(via) > maxRedirects {
		if st, ok := req.Context().Value(downloadRedirectStateKey{}).(*downloadRedirectState); ok && st != nil {
			st.reason = fmt.Sprintf("more than %d redirects", maxRedirects)
		}
		return errRefusedRedirect
	}
	prev := via[len(via)-1].URL.Scheme
	if next := req.URL.Scheme; (next != "http" && next != "https") || (prev == "https" && next == "http") {
		if st, ok := req.Context().Value(downloadRedirectStateKey{}).(*downloadRedirectState); ok && st != nil {
			st.reason = fmt.Sprintf("it redirects to %s:, which is not followed", next)
		}
		return errRefusedRedirect
	}
	return nil
}

// shownURL formats u as origin-only (omitting userinfo, path, query string and fragment) so URL credentials never enter errors.
func shownURL(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()
}

func shownRawURL(raw string) string {
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return shownURL(u)
	}
	return "<invalid-url>"
}

func tooLarge(u *url.URL) *Error {
	return invalidAttachment(fmt.Sprintf("The attachment %s is larger than 3 MB, the API's limit for an email's attachments.", shownURL(u)), nil)
}

type urlSource struct {
	raw string
}

func (s urlSource) String() string   { return shownRawURL(s.raw) }
func (s urlSource) GoString() string { return fmt.Sprintf("%q", shownRawURL(s.raw)) }

func (s urlSource) read(ctx context.Context, c *Client) ([]byte, string, error) {
	u, err := url.Parse(s.raw)
	if err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "", invalidAttachment(fmt.Sprintf("The attachment URL %q is not an absolute http(s) URL.", shownRawURL(s.raw)), nil)
	}
	shown := shownURL(u)
	state := &downloadRedirectState{}
	reqCtx := context.WithValue(ctx, downloadRedirectStateKey{}, state)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s.", shown), nil)
	}
	resp, err := c.cfg.downloadClient.Do(req)
	if err != nil {
		if state.reason != "" {
			return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s: %s.", shown, state.reason), nil)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", ctxErr
		}
		return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s.", shown), nil)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 100 || resp.StatusCode > 999 {
		return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s.", shown), nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s: HTTP %d.", shown, resp.StatusCode), nil)
	}
	if resp.ContentLength > maxAttachmentBytes {
		return nil, "", tooLarge(u)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAttachmentBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, "", ctxErr
		}
		return nil, "", invalidAttachment(fmt.Sprintf("Could not fetch the attachment %s.", shown), nil)
	}
	if len(data) > maxAttachmentBytes {
		return nil, "", tooLarge(u)
	}
	contentType := ""
	if mt, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type")); err == nil {
		contentType = mt
	}
	return data, contentType, nil
}

// resolveAttachments reads every attachment with a source, each within timeout, and returns them encoded. The
// caller's slice is left alone.
func (c *Client) resolveAttachments(ctx context.Context, list []Attachment, timeout time.Duration) ([]Attachment, error) {
	if len(list) == 0 {
		return list, nil
	}
	out := make([]Attachment, len(list))
	for i, a := range list {
		if a.source != nil {
			data, contentType, err := readSource(ctx, c, a.source, timeout)
			if err != nil {
				return nil, err
			}
			a.Content = base64.StdEncoding.EncodeToString(data)
			if a.ContentType == "" {
				a.ContentType = contentType
			}
			a.source = nil
		}
		if a.Filename == "" {
			return nil, invalidAttachment("An attachment needs a Filename.", nil)
		}
		out[i] = a
	}
	return out, nil
}

func readSource(ctx context.Context, c *Client, src attachmentSource, timeout time.Duration) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", contextError(ctx, err)
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	data, contentType, err := src.read(rctx, c)
	if err == nil {
		return data, contentType, nil
	}
	var sdkErr *Error
	if errors.As(err, &sdkErr) {
		return nil, "", sdkErr
	}
	if ctx.Err() != nil {
		return nil, "", contextError(ctx, err)
	}
	if errors.Is(rctx.Err(), context.DeadlineExceeded) {
		return nil, "", &Error{Name: ErrorNameTimeout, Message: fmt.Sprintf("Reading an attachment took over %s.", timeout), Err: err}
	}
	return nil, "", invalidAttachment("Could not read the attachment: "+err.Error(), err)
}
