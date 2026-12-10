package isent_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	isent "isent.dev/go"
)

// A nil slice or map in update params is left out (no change); an empty one is sent, so a list can be cleared.
func TestUpdateParamsNilVersusEmpty(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"template variables nil", isent.UpdateTemplateParams{Name: "n"}, `{"name":"n"}`},
		{"template variables empty", isent.UpdateTemplateParams{Variables: []isent.TemplateVariable{}}, `{"variables":[]}`},
		{"template variables set", isent.UpdateTemplateParams{Variables: []isent.TemplateVariable{{Key: "k", Type: isent.VariableString}}}, `{"variables":[{"key":"k","type":"string"}]}`},
		{"contact properties and topics nil", isent.UpdateContactParams{}, `{}`},
		{"contact properties empty", isent.UpdateContactParams{Properties: map[string]any{}}, `{"properties":{}}`},
		{"contact topics empty", isent.UpdateContactParams{Topics: []isent.TopicSubscription{}}, `{"topics":[]}`},
		{"contact properties set", isent.UpdateContactParams{Properties: map[string]any{"planTier": "pro", "seats": nil}}, `{"properties":{"planTier":"pro","seats":null}}`},
		{"webhook events nil", isent.UpdateWebhookParams{URL: isent.String("https://x.dev/h")}, `{"url":"https://x.dev/h"}`},
		{"webhook events empty", isent.UpdateWebhookParams{Events: []isent.WebhookEventType{}}, `{"events":[]}`},
		{"segment filter left out", isent.UpdateSegmentParams{Name: "n"}, `{"name":"n"}`},
		{"segment filter empty", isent.UpdateSegmentParams{Filter: isent.Value(map[string]any{})}, `{"filter":{}}`},
		{"segment filter null", isent.UpdateSegmentParams{Filter: isent.Null[map[string]any]()}, `{"filter":null}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Errorf("got %s, want %s", out, tc.want)
			}
		})
	}
}

// Every string, number and boolean an update accepts as empty, zero or false can be sent so, and is left out when
// nil. Fields that cannot be empty (names with a minimum length, enums, patterns) stay plain values.
func TestUpdateParamsOmittedVersusExplicitEmpty(t *testing.T) {
	no, empty := (*string)(nil), isent.String("")
	f := isent.Bool(false)
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"broadcast omitted", isent.UpdateBroadcastParams{Subject: no}, `{}`},
		{"broadcast empty from and subject", isent.UpdateBroadcastParams{From: isent.Value(""), Subject: empty}, `{"from":"","subject":""}`},
		{"broadcast from cleared", isent.UpdateBroadcastParams{From: isent.Null[string]()}, `{"from":null}`},
		{"broadcast empty nullable strings", isent.UpdateBroadcastParams{ReplyTo: isent.Value(""), PreviewText: isent.Value(""), HTML: isent.Value(""), Text: isent.Value("")},
			`{"reply_to":"","preview_text":"","html":"","text":""}`},
		{"template omitted", isent.UpdateTemplateParams{Subject: no, HTML: no}, `{}`},
		{"template empty subject", isent.UpdateTemplateParams{Subject: empty}, `{"subject":""}`},
		{"template text only", isent.UpdateTemplateParams{HTML: empty, Text: isent.Value("Hi")}, `{"html":"","text":"Hi"}`},
		{"template empty nullable strings", isent.UpdateTemplateParams{From: isent.Value(""), ReplyTo: isent.Value(""), Text: isent.Value(""), PreviewText: isent.Value("")},
			`{"preview_text":"","from":"","reply_to":"","text":""}`},
		{"template preview text cleared", isent.UpdateTemplateParams{PreviewText: isent.Null[string]()}, `{"preview_text":null}`},
		{"webhook omitted", isent.UpdateWebhookParams{URL: no}, `{}`},
		{"webhook empty description", isent.UpdateWebhookParams{Description: isent.Value("")}, `{"description":""}`},
		{"webhook description cleared", isent.UpdateWebhookParams{Description: isent.Null[string]()}, `{"description":null}`},
		{"webhook empty url", isent.UpdateWebhookParams{URL: empty}, `{"url":""}`},
		{"contact omitted", isent.UpdateContactParams{}, `{}`},
		{"contact false and empty names", isent.UpdateContactParams{Unsubscribed: f, FirstName: isent.Value(""), LastName: isent.Value("")},
			`{"first_name":"","last_name":"","unsubscribed":false}`},
		{"domain omitted", isent.UpdateDomainParams{}, `{}`},
		{"domain all false", isent.UpdateDomainParams{OpenTracking: f, ClickTracking: f, Sending: f, Receiving: f},
			`{"open_tracking":false,"click_tracking":false,"sending":false,"receiving":false}`},
		{"domain empty dedicated ip", isent.UpdateDomainParams{DedicatedIPID: isent.Value("")}, `{"dedicated_ip_id":""}`},
		{"domain tracking subdomain removed", isent.UpdateDomainParams{TrackingSubdomain: isent.Null[string]()}, `{"tracking_subdomain":null}`},
		{"topic omitted", isent.UpdateTopicParams{}, `{}`},
		{"topic empty description", isent.UpdateTopicParams{Description: isent.Value("")}, `{"description":""}`},
		{"email scheduled_at always sent", isent.UpdateEmailParams{}, `{"scheduled_at":""}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !jsonEqual(t, out, tc.want) {
				t.Errorf("got %s, want %s", out, tc.want)
			}
		})
	}
}

// The same on the wire, through the client.
func TestUpdateSendsEmptyLists(t *testing.T) {
	s := newStub(t)
	c := s.client()
	if _, err := c.Templates.Update(ctx, "tmpl_1", isent.UpdateTemplateParams{Variables: []isent.TemplateVariable{}}); err != nil {
		t.Fatal(err)
	}
	if got := string(s.last(t).Body); got != `{"variables":[]}` {
		t.Errorf("templates.update body %s", got)
	}
	if _, err := c.Contacts.Update(ctx, "ct_1", isent.UpdateContactParams{Topics: []isent.TopicSubscription{}, Properties: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, s.last(t).Body, `{"properties":{},"topics":[]}`) {
		t.Errorf("contacts.update body %s", s.last(t).Body)
	}
	if _, err := c.Webhooks.Update(ctx, "wh_1", isent.UpdateWebhookParams{Events: []isent.WebhookEventType{}}); err != nil {
		t.Fatal(err)
	}
	if got := string(s.last(t).Body); got != `{"events":[]}` {
		t.Errorf("webhooks.update body %s", got)
	}
	if _, err := c.Templates.Update(ctx, "tmpl_1", isent.UpdateTemplateParams{HTML: isent.String(""), Text: isent.Value("Hi")}); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, s.last(t).Body, `{"html":"","text":"Hi"}`) {
		t.Errorf("templates.update body %s", s.last(t).Body)
	}
	if _, err := c.Contacts.Topics.Update(ctx, "ct_1", nil); err != nil {
		t.Fatal(err)
	}
	if got := string(s.last(t).Body); got != `[]` {
		t.Errorf("contacts.topics.update body %s", got)
	}
}

// SendEmailParams sends what is set and nothing else: nil Subject, HTML and Text are left out, with or without a
// template, and isent.String("") sends "" (an empty subject, or an empty override of a template's value).
func TestSendEmailEncoding(t *testing.T) {
	tmpl := &isent.TemplateRef{ID: "welcome"}
	S, empty := isent.String, isent.String("")
	cases := []struct {
		name string
		in   isent.SendEmailParams
		want string
	}{
		{"no template, all left out", isent.SendEmailParams{To: []string{"b@x.dev"}},
			`{"to":["b@x.dev"]}`},
		{"no template, all set", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("S"), HTML: S("<p>&</p>"), Text: S("T"), ScheduledAt: "in 1 hour"},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"S","html":"<p>&</p>","text":"T","scheduled_at":"in 1 hour"}`},
		{"no template, subject left out", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Text: S("T")},
			`{"from":"a@x.dev","to":["b@x.dev"],"text":"T"}`},
		{"no template, empty subject", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: empty, Text: S("T")},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"","text":"T"}`},
		{"no template, html only", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("S"), HTML: S("<b>x</b>")},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"S","html":"<b>x</b>"}`},
		{"no template, body left out", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("S")},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"S"}`},
		{"no template, empty body", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("S"), Text: empty},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"S","text":""}`},
		{"template, all left out", isent.SendEmailParams{To: []string{"b@x.dev"}, Template: tmpl},
			`{"to":["b@x.dev"],"template":{"id":"welcome"}}`},
		{"template, overrides", isent.SendEmailParams{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("S"), HTML: S("<p/>"), Text: S("T"), ScheduledAt: "in 1 hour", Template: tmpl},
			`{"from":"a@x.dev","to":["b@x.dev"],"subject":"S","html":"<p/>","text":"T","scheduled_at":"in 1 hour","template":{"id":"welcome"}}`},
		{"template, empty overrides", isent.SendEmailParams{To: []string{"b@x.dev"}, Subject: empty, HTML: empty, Text: empty, Template: tmpl},
			`{"to":["b@x.dev"],"subject":"","html":"","text":"","template":{"id":"welcome"}}`},
		{"lists nil", isent.SendEmailParams{Template: tmpl},
			`{"to":[],"template":{"id":"welcome"}}`},
		{"lists empty", isent.SendEmailParams{To: []string{}, Cc: []string{}, Tags: []isent.EmailTag{}, Headers: map[string]string{},
			Attachments: []isent.Attachment{}, Template: &isent.TemplateRef{ID: "w", Variables: map[string]any{}}},
			`{"to":[],"cc":[],"tags":[],"headers":{},"attachments":[],"template":{"id":"w","variables":{}}}`},
		{"recipient forms", isent.SendEmailParams{To: []string{"a@x.dev"}, Cc: []string{"c@x.dev"}, Bcc: []string{"d@x.dev"}, ReplyTo: []string{"r@x.dev"}, Template: tmpl},
			`{"to":["a@x.dev"],"cc":["c@x.dev"],"bcc":["d@x.dev"],"reply_to":["r@x.dev"],"template":{"id":"welcome"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !jsonEqual(t, out, tc.want) {
				t.Errorf("got  %s\nwant %s", out, tc.want)
			}
			s := newStub(t)
			if _, err := s.client().Emails.Send(ctx, tc.in); err != nil {
				t.Fatal(err)
			}
			if !jsonEqual(t, s.last(t).Body, tc.want) {
				t.Errorf("emails.send body %s", s.last(t).Body)
			}
		})
	}
}

// BatchEmailParams encodes like SendEmailParams, and has no attachments or scheduling to send.
func TestBatchEmailEncoding(t *testing.T) {
	for _, field := range []string{"Attachments", "ScheduledAt"} {
		if _, ok := reflect.TypeFor[isent.BatchEmailParams]().FieldByName(field); ok {
			t.Errorf("BatchEmailParams has %s, which the API refuses in a batch", field)
		}
	}
	S := isent.String
	emails := []isent.BatchEmailParams{
		{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: S("One"), Text: S("1")},
		{From: "a@x.dev", To: []string{"c@x.dev"}, Cc: []string{"d@x.dev"}, Subject: S(""), HTML: S("<b>2 & 3</b>"),
			Tags: []isent.EmailTag{}, Headers: map[string]string{"X-A": "b"}},
		{To: []string{"e@x.dev"}, Template: &isent.TemplateRef{ID: "welcome"}},
		{},
	}
	want := `[{"from":"a@x.dev","to":["b@x.dev"],"subject":"One","text":"1"},
		{"from":"a@x.dev","to":["c@x.dev"],"cc":["d@x.dev"],"subject":"","html":"<b>2 & 3</b>","tags":[],"headers":{"X-A":"b"}},
		{"to":["e@x.dev"],"template":{"id":"welcome"}},{"to":[]}]`
	s := newStub(t)
	if _, err := s.client().Emails.Batch(ctx, emails); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, s.last(t).Body, want) {
		t.Errorf("emails.batch body %s", s.last(t).Body)
	}
	if !strings.Contains(string(s.last(t).Body), "<b>2 & 3</b>") {
		t.Errorf("HTML is escaped: %s", s.last(t).Body)
	}
}
