package isent_test

import (
	"errors"
	"net/url"
	"slices"
	"testing"

	isent "isent.dev/go"
)

func TestReceivedEmailsPagination(t *testing.T) {
	s := newStub(t,
		reply{Body: `{"object":"list","has_more":true,"data":[{"id":"em_2","received_at":"2026-01-01T00:00:00Z"}]}`},
		reply{Body: `{"object":"list","has_more":false,"data":[{"id":"em_1","received_at":"2025-01-01T00:00:00Z"}]}`},
	)
	params := isent.ListReceivedEmailsParams{After: "em_3", Limit: 1, Recipient: "hello+in@example.org", DomainID: "dom_1", Query: "A & B"}
	var ids []string
	for msg, err := range s.client().ReceivedEmails.All(ctx, params) {
		if err != nil {
			t.Fatal(err)
		}
		if msg.ReceivedAt.IsZero() {
			t.Error("missing timestamp")
		}
		ids = append(ids, msg.ID)
	}
	if !slices.Equal(ids, []string{"em_2", "em_1"}) || len(s.all()) != 2 {
		t.Fatalf("got ids %v in %d requests", ids, len(s.all()))
	}
	want := url.Values{"limit": {"1"}, "recipient": {params.Recipient}, "query": {params.Query}, "domain_id": {params.DomainID}}
	for i, req := range s.all() {
		want.Set("after", []string{"em_3", "em_2"}[i])
		if req.Query != want.Encode() {
			t.Errorf("query %q, want %q", req.Query, want.Encode())
		}
	}
}

func TestReceivedEmailsGet(t *testing.T) {
	s := newStub(t, reply{Body: `{
		"object":"email","id":"em_1","direction":"inbound","domain_id":null,
		"from":"sender@example.org","to":["support@example.org"],"cc":[],"reply_to":[],
		"subject":"Re: Hello","received_at":"2026-01-01T00:00:00Z","envelope_recipient":null,
		"text":"Hi","html":null,"headers":{"X-Origin_Id":"123"},"error":null,
		"message_id":"<reply@example.org>","in_reply_to":"<first@example.org>",
		"attachments":[
			{"id":"att_1","filename":"logo.png","content_type":"image/png","size":3,"content_id":"logo","disposition":"inline","available":true},
			{"id":null,"filename":"lost","content_type":"text/plain","size":0,"content_id":null,"disposition":null,"available":false}
		]
	}`})
	msg, err := s.client().ReceivedEmails.Get(ctx, "em_1")
	if err != nil {
		t.Fatal(err)
	}
	if msg.ID != "em_1" || msg.DomainID != nil || msg.HTML != nil || msg.Text == nil || *msg.Text != "Hi" ||
		msg.Headers["X-Origin_Id"] != "123" || msg.InReplyTo == nil || *msg.InReplyTo != "<first@example.org>" {
		t.Errorf("unexpected message: %+v", msg)
	}
	files := msg.Attachments
	if len(files) != 2 || files[0].ID == nil || *files[0].ID != "att_1" || !files[0].Available ||
		files[0].Disposition == nil || *files[0].Disposition != "inline" || files[1].Available || files[1].ID != nil {
		t.Errorf("unexpected attachments: %+v", files)
	}
}

func TestReceivedEmailsDownload(t *testing.T) {
	for _, body := range []string{"\x00\xff\n\x00", " \r\n", "", `{"name":"not an error"}`} {
		s := newStub(t, reply{Header: map[string]string{
			"Content-Type":        "application/octet-stream",
			"Content-Disposition": "attachment; filename=reply.bin",
			"X-Request-ID":        "rq_1",
		}, Body: body})
		var response isent.Response
		got, err := s.client().ReceivedEmails.Attachments.Download(ctx, "em_1", "att_1", isent.WithResponse(&response))
		if err != nil || string(got) != body {
			t.Fatalf("download %q: got %q, err %v", body, got, err)
		}
		if accept := s.last(t).Header.Get("Accept"); accept != "application/octet-stream" {
			t.Errorf("unexpected Accept: %q", accept)
		}
		if response.RequestID != "rq_1" || response.Header.Get("Content-Disposition") != "attachment; filename=reply.bin" {
			t.Errorf("missing response metadata: %+v", response)
		}
	}
}

func TestReceivedEmailsDownloadContract(t *testing.T) {
	s := newStub(t, reply{Header: map[string]string{"Content-Type": "application/octet-stream"}, Body: "\xff\x00"})
	ops, apiErrors := loadSpec(t)
	sc := scenario{
		Operation: "receivedEmails.attachments.download",
		Path:      map[string]string{"id": "em_1", "attachment_id": "att_1"},
	}
	sc.Expect.Status = 200
	sc.Expect.RequestHeaders = map[string]string{"Accept": "application/octet-stream"}
	runScenario(t, s.URL, sc, ops, apiErrors)
}

func TestReceivedEmailsDownloadAPIError(t *testing.T) {
	s := newStub(t, reply{Status: 404, Body: `{"name":"not_found","message":"Attachment unavailable"}`})
	data, err := s.client().ReceivedEmails.Attachments.Download(ctx, "em_1", "att_1")
	var apiErr *isent.Error
	if data != nil || !errors.As(err, &apiErr) || apiErr.StatusCode != 404 || apiErr.Name != isent.ErrorNameNotFound ||
		apiErr.Message != "Attachment unavailable" {
		t.Fatalf("expected API error and no bytes, got %v, %v", data, err)
	}
}
