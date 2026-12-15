package isent_test

import (
	"context"
	"net/url"
	"testing"

	isent "isent.dev/go"
)

// operationCase calls one SDK method and says what must go over the wire.
type operationCase struct {
	op     string // operationId
	run    func(ctx context.Context, c *isent.Client) error
	method string
	path   string // escaped
	query  url.Values
	body   string // JSON; empty for no body
}

func ignore[T any](_ T, err error) error { return err }

// operationCases covers every operation in the spec (spec_test.go checks that).
var operationCases = []operationCase{
	// Emails
	{
		op: "emails.send",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.Send(ctx, isent.SendEmailParams{
				From:    "Acme <hello@mail.acme.com>",
				To:      []string{"amira@example.com"},
				Cc:      []string{"cc@example.com"},
				Bcc:     []string{"b1@example.com", "b2@example.com"},
				ReplyTo: []string{"support@acme.com"},
				Subject: isent.String("Welcome <3"),
				HTML:    isent.String("<p>Hi & welcome</p>"),
				Text:    isent.String("Hi"),
				Tags:    []isent.EmailTag{{Name: "category", Value: "welcome"}},
				Headers: map[string]string{"X-Entity-Ref-ID": "42"},
				Attachments: []isent.Attachment{
					isent.AttachmentFromBytes("hello.txt", []byte("hello")),
				},
				ScheduledAt: "in 1 hour",
			}))
		},
		method: "POST", path: "/emails",
		body: `{"from":"Acme <hello@mail.acme.com>","to":["amira@example.com"],"cc":["cc@example.com"],
			"bcc":["b1@example.com","b2@example.com"],"reply_to":["support@acme.com"],"subject":"Welcome <3",
			"html":"<p>Hi & welcome</p>","text":"Hi","tags":[{"name":"category","value":"welcome"}],
			"headers":{"X-Entity-Ref-ID":"42"},"attachments":[{"filename":"hello.txt","content":"aGVsbG8="}],
			"scheduled_at":"in 1 hour"}`,
	},
	{
		op: "emails.send",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.Send(ctx, isent.SendEmailParams{
				To:       []string{"amira@example.com"},
				Template: &isent.TemplateRef{ID: "welcome", Variables: map[string]any{"first_name": "Amira", "orderTotal": 12, "vip": true, "note": nil}},
			}))
		},
		method: "POST", path: "/emails",
		body: `{"to":["amira@example.com"],"template":{"id":"welcome","variables":{"first_name":"Amira","orderTotal":12,"vip":true,"note":null}}}`,
	},
	{
		op: "emails.batch",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.Batch(ctx, []isent.BatchEmailParams{
				{From: "a@x.dev", To: []string{"b@x.dev"}, Subject: isent.String("One"), Text: isent.String("1")},
				{From: "a@x.dev", To: []string{"c@x.dev"}, Subject: isent.String("Two"), HTML: isent.String("<b>2</b>")},
			}))
		},
		method: "POST", path: "/emails/batch",
		body: `[{"from":"a@x.dev","to":["b@x.dev"],"subject":"One","text":"1"},{"from":"a@x.dev","to":["c@x.dev"],"subject":"Two","html":"<b>2</b>"}]`,
	},
	{
		op: "emails.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.List(ctx, isent.ListEmailsParams{Limit: 10, After: "em_9"}))
		},
		method: "GET", path: "/emails", query: url.Values{"limit": {"10"}, "after": {"em_9"}},
	},
	{
		op:     "emails.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Emails.Get(ctx, "em_1")) },
		method: "GET", path: "/emails/em_1",
	},
	{
		op: "emails.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.Update(ctx, "em_1", isent.UpdateEmailParams{ScheduledAt: "2030-01-01T09:00:00.000Z"}))
		},
		method: "PATCH", path: "/emails/em_1", body: `{"scheduled_at":"2030-01-01T09:00:00.000Z"}`,
	},
	{
		op:     "emails.cancel",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Emails.Cancel(ctx, "em_1")) },
		method: "POST", path: "/emails/em_1/cancel",
	},

	{
		op: "emails.simulate",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Emails.Simulate(ctx, isent.SimulateEmailParams{
				From: "sender@example.org", To: []string{"to@example.org"}, Subject: "Hello", Text: isent.String("Hi"),
				Event: isent.EventEmailReceived, Variables: map[string]string{"First_Name": "Amira"},
			}))
		},
		method: "POST", path: "/sandbox/emails",
		body: `{"from":"sender@example.org","to":["to@example.org"],"subject":"Hello","text":"Hi","event":"email.received","variables":{"First_Name":"Amira"}}`,
	},
	// Received emails
	{
		op: "receivedEmails.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.ReceivedEmails.List(ctx, isent.ListReceivedEmailsParams{
				Limit: 10, After: "em_9", Recipient: "support+reply@example.org", Query: "hello & goodbye", DomainID: "dom_1",
			}))
		},
		method: "GET", path: "/received-emails",
		query: url.Values{"limit": {"10"}, "after": {"em_9"}, "recipient": {"support+reply@example.org"}, "query": {"hello & goodbye"}, "domain_id": {"dom_1"}},
	},
	{
		op:     "receivedEmails.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.ReceivedEmails.Get(ctx, "em/1")) },
		method: "GET", path: "/received-emails/em%2F1",
	},
	{
		op: "receivedEmails.attachments.download",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.ReceivedEmails.Attachments.Download(ctx, "em/1", "att/1?x"))
		},
		method: "GET", path: "/received-emails/em%2F1/attachments/att%2F1%3Fx",
	},
	// Domains
	{
		op:     "domains.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Domains.List(ctx)) },
		method: "GET", path: "/domains",
	},
	{
		op: "domains.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Domains.Create(ctx, isent.CreateDomainParams{
				Name: "mail.acme.com", Region: isent.String("us-east-1"), ReturnPath: "send", OpenTracking: isent.Bool(false),
				ClickTracking: isent.Bool(true), TrackingSubdomain: "links", Receiving: isent.Bool(true),
			}))
		},
		method: "POST", path: "/domains",
		body: `{"name":"mail.acme.com","region":"us-east-1","return_path":"send","open_tracking":false,
			"click_tracking":true,"tracking_subdomain":"links","receiving":true}`,
	},
	{
		op:     "domains.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Domains.Get(ctx, "dom_1")) },
		method: "GET", path: "/domains/dom_1",
	},
	{
		op: "domains.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Domains.Update(ctx, "dom_1", isent.UpdateDomainParams{
				OpenTracking: isent.Bool(true), ClickTracking: isent.Bool(false), TLS: isent.TLSEnforced,
				TrackingSubdomain: isent.Null[string](), Sending: isent.Bool(true), Receiving: isent.Bool(false),
				IPPool: isent.IPPoolDedicated, DedicatedIPID: isent.Null[string](),
			}))
		},
		method: "PATCH", path: "/domains/dom_1",
		body: `{"open_tracking":true,"click_tracking":false,"tls":"enforced","tracking_subdomain":null,"sending":true,
			"receiving":false,"ip_pool":"dedicated","dedicated_ip_id":null}`,
	},
	{
		op:     "domains.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Domains.Delete(ctx, "dom_1")) },
		method: "DELETE", path: "/domains/dom_1",
	},
	{
		op:     "domains.verify",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Domains.Verify(ctx, "dom_1")) },
		method: "POST", path: "/domains/dom_1/verify",
	},

	// API keys
	{
		op:     "apiKeys.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.APIKeys.List(ctx)) },
		method: "GET", path: "/api-keys",
	},
	{
		op: "apiKeys.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.APIKeys.Create(ctx, isent.CreateAPIKeyParams{
				Name: "CI", Permission: isent.APIKeySendingAccess, DomainID: isent.String("dom_1"), Mode: isent.APIKeyModeTest,
			}))
		},
		method: "POST", path: "/api-keys",
		body: `{"name":"CI","permission":"sending_access","domain_id":"dom_1","mode":"test"}`,
	},
	{
		op:     "apiKeys.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.APIKeys.Delete(ctx, "key_1")) },
		method: "DELETE", path: "/api-keys/key_1",
	},

	// Contacts
	{
		op: "contacts.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Contacts.List(ctx, isent.ListContactsParams{Search: "am ira", SegmentID: "seg_1", Limit: 5, After: "ct_1"}))
		},
		method: "GET", path: "/contacts",
		query: url.Values{"search": {"am ira"}, "segment_id": {"seg_1"}, "limit": {"5"}, "after": {"ct_1"}},
	},
	{
		op: "contacts.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Contacts.Create(ctx, isent.CreateContactParams{
				Email: "amira@example.com", FirstName: isent.String("Amira"), LastName: isent.String("K"), Unsubscribed: isent.Bool(false),
				Properties: map[string]any{"plan_tier": "pro", "signupSource": "ads", "seats": 3},
				Topics:     []isent.TopicSubscription{{ID: "top_1", Subscribed: true}},
				SegmentIDs: []string{"seg_1"},
			}))
		},
		method: "POST", path: "/contacts",
		body: `{"email":"amira@example.com","first_name":"Amira","last_name":"K","unsubscribed":false,
			"properties":{"plan_tier":"pro","signupSource":"ads","seats":3},"topics":[{"id":"top_1","subscribed":true}],
			"segment_ids":["seg_1"]}`,
	},
	{
		op: "contacts.get",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Contacts.Get(ctx, "amira+news@example.com"))
		},
		method: "GET", path: "/contacts/amira+news@example.com",
	},
	{
		op: "contacts.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Contacts.Update(ctx, "ct_1", isent.UpdateContactParams{
				FirstName: isent.Value("Amira"), LastName: isent.Null[string](), Unsubscribed: isent.Bool(true),
				Properties: map[string]any{"plan_tier": nil},
				Topics:     []isent.TopicSubscription{{ID: "top_1", Subscribed: false}},
			}))
		},
		method: "PATCH", path: "/contacts/ct_1",
		body: `{"first_name":"Amira","last_name":null,"unsubscribed":true,"properties":{"plan_tier":null},
			"topics":[{"id":"top_1","subscribed":false}]}`,
	},
	{
		op:     "contacts.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Contacts.Delete(ctx, "ct/1")) },
		method: "DELETE", path: "/contacts/ct%2F1",
	},
	{
		op:     "contacts.topics.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Contacts.Topics.List(ctx, "ct_1")) },
		method: "GET", path: "/contacts/ct_1/topics",
	},
	{
		op: "contacts.topics.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Contacts.Topics.Update(ctx, "ct_1", []isent.TopicSubscription{{ID: "top_1", Subscribed: false}}))
		},
		method: "PATCH", path: "/contacts/ct_1/topics", body: `[{"id":"top_1","subscribed":false}]`,
	},

	// Segments
	{
		op:     "segments.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Segments.List(ctx)) },
		method: "GET", path: "/segments",
	},
	{
		op: "segments.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Segments.Create(ctx, isent.CreateSegmentParams{Name: "VIP", Filter: map[string]any{"plan_tier": "pro"}}))
		},
		method: "POST", path: "/segments", body: `{"name":"VIP","filter":{"plan_tier":"pro"}}`,
	},
	{
		op:     "segments.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Segments.Get(ctx, "seg_1")) },
		method: "GET", path: "/segments/seg_1",
	},
	{
		op: "segments.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Segments.Update(ctx, "seg_1", isent.UpdateSegmentParams{Name: "VIPs", Filter: isent.Null[map[string]any]()}))
		},
		method: "PATCH", path: "/segments/seg_1", body: `{"name":"VIPs","filter":null}`,
	},
	{
		op:     "segments.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Segments.Delete(ctx, "seg_1")) },
		method: "DELETE", path: "/segments/seg_1",
	},
	{
		op: "segments.contacts.add",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Segments.Contacts.Add(ctx, "seg_1", isent.AddSegmentContactsParams{ContactIDs: []string{"ct_1"}, Emails: []string{"zoe@example.com"}}))
		},
		method: "POST", path: "/segments/seg_1/contacts", body: `{"contact_ids":["ct_1"],"emails":["zoe@example.com"]}`,
	},
	{
		op: "segments.contacts.remove",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Segments.Contacts.Remove(ctx, "seg_1", "ct_1"))
		},
		method: "DELETE", path: "/segments/seg_1/contacts/ct_1",
	},

	// Topics
	{
		op:     "topics.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Topics.List(ctx)) },
		method: "GET", path: "/topics",
	},
	{
		op: "topics.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Topics.Create(ctx, isent.CreateTopicParams{
				Name: "Product news", Description: isent.String("Monthly"), DefaultSubscription: isent.TopicOptOut, Visibility: isent.TopicPublic,
			}))
		},
		method: "POST", path: "/topics",
		body: `{"name":"Product news","description":"Monthly","default_subscription":"opt_out","visibility":"public"}`,
	},
	{
		op:     "topics.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Topics.Get(ctx, "top_1")) },
		method: "GET", path: "/topics/top_1",
	},
	{
		op: "topics.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Topics.Update(ctx, "top_1", isent.UpdateTopicParams{
				Name: "News", Description: isent.Null[string](), DefaultSubscription: isent.TopicOptIn, Visibility: isent.TopicPrivate,
			}))
		},
		method: "PATCH", path: "/topics/top_1",
		body: `{"name":"News","description":null,"default_subscription":"opt_in","visibility":"private"}`,
	},
	{
		op:     "topics.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Topics.Delete(ctx, "top_1")) },
		method: "DELETE", path: "/topics/top_1",
	},

	// Broadcasts
	{
		op: "broadcasts.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Broadcasts.List(ctx, isent.ListBroadcastsParams{Limit: 2}))
		},
		method: "GET", path: "/broadcasts", query: url.Values{"limit": {"2"}},
	},
	{
		op: "broadcasts.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Broadcasts.Create(ctx, isent.CreateBroadcastParams{
				Name: "Launch", SegmentID: isent.Value("seg_1"), TopicID: isent.Value("top_1"), TemplateID: isent.Value("tmpl_1"), From: isent.Value("a@x.dev"),
				ReplyTo: isent.Value("r@x.dev"), Subject: isent.String("We launched"), PreviewText: isent.Value("Big news"), HTML: isent.Value("<p>Hi {{first_name}}</p>"), Text: isent.Value("Hi"),
			}))
		},
		method: "POST", path: "/broadcasts",
		body: `{"name":"Launch","segment_id":"seg_1","topic_id":"top_1","template_id":"tmpl_1","from":"a@x.dev",
			"reply_to":"r@x.dev","subject":"We launched","preview_text":"Big news","html":"<p>Hi {{first_name}}</p>","text":"Hi"}`,
	},
	{
		op:     "broadcasts.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Broadcasts.Get(ctx, "bc_1")) },
		method: "GET", path: "/broadcasts/bc_1",
	},
	{
		op: "broadcasts.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Broadcasts.Update(ctx, "bc_1", isent.UpdateBroadcastParams{
				Name: "L", SegmentID: isent.Null[string](), TopicID: isent.Value("top_2"), TemplateID: isent.Null[string](),
				From: isent.Null[string](), ReplyTo: isent.Null[string](), Subject: isent.String("S"), PreviewText: isent.Value("P"),
				HTML: isent.Null[string](), Text: isent.Value("T"),
			}))
		},
		method: "PATCH", path: "/broadcasts/bc_1",
		body: `{"name":"L","segment_id":null,"topic_id":"top_2","template_id":null,"from":null,"reply_to":null,
			"subject":"S","preview_text":"P","html":null,"text":"T"}`,
	},
	{
		op:     "broadcasts.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Broadcasts.Delete(ctx, "bc_1")) },
		method: "DELETE", path: "/broadcasts/bc_1",
	},
	{
		op: "broadcasts.send",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Broadcasts.Send(ctx, "bc_1", isent.SendBroadcastParams{ScheduledAt: isent.String("in 1 hour")}))
		},
		method: "POST", path: "/broadcasts/bc_1/send", body: `{"scheduled_at":"in 1 hour"}`,
	},
	{
		op:     "broadcasts.cancel",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Broadcasts.Cancel(ctx, "bc_1")) },
		method: "POST", path: "/broadcasts/bc_1/cancel",
	},

	// Templates
	{
		op:     "templates.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Templates.List(ctx)) },
		method: "GET", path: "/templates",
	},
	{
		op: "templates.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Templates.Create(ctx, isent.CreateTemplateParams{
				Name: "Welcome", Alias: "welcome", Subject: isent.String("Hi {{first_name}}"), PreviewText: isent.String("Hello"),
				From: isent.String("a@x.dev"), ReplyTo: isent.String("r@x.dev"), HTML: isent.String("<p>Hi</p>"), Text: isent.String("Hi"),
				Variables: []isent.TemplateVariable{
					{Key: "first_name", Type: isent.VariableString, Fallback: isent.String("there")},
					{Key: "order_url", Type: isent.VariableURL, Required: isent.Bool(true)},
					{Key: "ordered_on", Type: isent.VariableDate, Required: isent.Bool(false)},
				},
			}))
		},
		method: "POST", path: "/templates",
		body: `{"name":"Welcome","alias":"welcome","subject":"Hi {{first_name}}","preview_text":"Hello","from":"a@x.dev","reply_to":"r@x.dev",
			"html":"<p>Hi</p>","text":"Hi","variables":[{"key":"first_name","type":"string","fallback":"there"},
			{"key":"order_url","type":"url","required":true},{"key":"ordered_on","type":"date","required":false}]}`,
	},
	{
		op:     "templates.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Templates.Get(ctx, "welcome")) },
		method: "GET", path: "/templates/welcome",
	},
	{
		op: "templates.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Templates.Update(ctx, "welcome", isent.UpdateTemplateParams{
				Name: "W", Alias: isent.Null[string](), Subject: isent.String("S"), PreviewText: isent.Null[string](), From: isent.Value("a@x.dev"),
				ReplyTo: isent.Null[string](), HTML: isent.String("<p/>"), Text: isent.Null[string](), Variables: []isent.TemplateVariable{{Key: "n", Type: isent.VariableNumber}},
			}))
		},
		method: "PATCH", path: "/templates/welcome",
		body: `{"name":"W","alias":null,"subject":"S","preview_text":null,"from":"a@x.dev","reply_to":null,"html":"<p/>","text":null,
			"variables":[{"key":"n","type":"number"}]}`,
	},
	{
		op:     "templates.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Templates.Delete(ctx, "welcome")) },
		method: "DELETE", path: "/templates/welcome",
	},
	{
		op:     "templates.publish",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Templates.Publish(ctx, "welcome")) },
		method: "POST", path: "/templates/welcome/publish",
	},

	// Events
	{
		op: "events.send",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Events.Send(ctx, isent.SendEventParams{
				Event: "order.paid", ContactID: isent.String("ct_1"), Email: isent.String("amira@example.com"),
				Payload: map[string]any{"order_id": "o_1", "lineItems": []any{map[string]any{"sku_code": "a"}}},
			}))
		},
		method: "POST", path: "/events",
		body: `{"event":"order.paid","contact_id":"ct_1","email":"amira@example.com","payload":{"order_id":"o_1","lineItems":[{"sku_code":"a"}]}}`,
	},

	// Webhooks
	{
		op:     "webhooks.list",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Webhooks.List(ctx)) },
		method: "GET", path: "/webhooks",
	},
	{
		op: "webhooks.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Webhooks.Create(ctx, isent.CreateWebhookParams{
				URL: "https://acme.com/hooks", Events: []isent.WebhookEventType{isent.EventEmailDelivered, isent.EventEmailBounced}, Description: isent.String("Prod"),
			}))
		},
		method: "POST", path: "/webhooks",
		body: `{"url":"https://acme.com/hooks","events":["email.delivered","email.bounced"],"description":"Prod"}`,
	},
	{
		op:     "webhooks.get",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Webhooks.Get(ctx, "wh_1")) },
		method: "GET", path: "/webhooks/wh_1",
	},
	{
		op: "webhooks.update",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Webhooks.Update(ctx, "wh_1", isent.UpdateWebhookParams{
				URL: isent.String("https://acme.com/h2"), Events: []isent.WebhookEventType{isent.EventContactCreated}, Description: isent.Null[string](), Status: isent.WebhookDisabled,
			}))
		},
		method: "PATCH", path: "/webhooks/wh_1",
		body: `{"url":"https://acme.com/h2","events":["contact.created"],"description":null,"status":"disabled"}`,
	},
	{
		op:     "webhooks.delete",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Webhooks.Delete(ctx, "wh_1")) },
		method: "DELETE", path: "/webhooks/wh_1",
	},
	{
		op:     "webhooks.rotateSecret",
		run:    func(ctx context.Context, c *isent.Client) error { return ignore(c.Webhooks.RotateSecret(ctx, "wh_1")) },
		method: "POST", path: "/webhooks/wh_1/rotate-secret",
	},
	{
		op: "webhooks.deliveries.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Webhooks.Deliveries.List(ctx, "wh_1", isent.ListWebhookDeliveriesParams{Limit: 3, After: "whd_1"}))
		},
		method: "GET", path: "/webhooks/wh_1/deliveries", query: url.Values{"limit": {"3"}, "after": {"whd_1"}},
	},
	{
		op: "webhooks.deliveries.replay",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Webhooks.Deliveries.Replay(ctx, "wh_1", "whd_1"))
		},
		method: "POST", path: "/webhooks/wh_1/deliveries/whd_1/replay",
	},
	{
		op: "webhooks.test",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Webhooks.Test(ctx, "wh_1", isent.TestWebhookParams{Event: isent.Ptr(isent.EventEmailSent)}))
		},
		method: "POST", path: "/webhooks/wh_1/test", body: `{"event":"email.sent"}`,
	},

	// Suppressions
	{
		op: "suppressions.list",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Suppressions.List(ctx, isent.ListSuppressionsParams{Reason: isent.SuppressionBounce, Search: "zoe", Limit: 50}))
		},
		method: "GET", path: "/suppressions", query: url.Values{"reason": {"bounce"}, "search": {"zoe"}, "limit": {"50"}},
	},
	{
		op: "suppressions.create",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Suppressions.Create(ctx, isent.CreateSuppressionParams{Email: "zoe@example.com", Detail: isent.String("Asked by phone")}))
		},
		method: "POST", path: "/suppressions", body: `{"email":"zoe@example.com","detail":"Asked by phone"}`,
	},
	{
		op: "suppressions.delete",
		run: func(ctx context.Context, c *isent.Client) error {
			return ignore(c.Suppressions.Delete(ctx, "zoe@example.com"))
		},
		method: "DELETE", path: "/suppressions/zoe@example.com",
	},
}

// idempotentOperations get an automatic Idempotency-Key.
var idempotentOperations = map[string]bool{"emails.send": true, "emails.batch": true, "events.send": true}

func TestOperations(t *testing.T) {
	for _, tc := range operationCases {
		t.Run(tc.op+" "+tc.path, func(t *testing.T) {
			s := newStub(t)
			if err := tc.run(context.Background(), s.client()); err != nil {
				t.Fatalf("call failed: %v", err)
			}
			got := s.last(t)
			if got.Method != tc.method {
				t.Errorf("method %s, want %s", got.Method, tc.method)
			}
			if got.Path != tc.path {
				t.Errorf("path %s, want %s", got.Path, tc.path)
			}
			wantQuery := ""
			if tc.query != nil {
				wantQuery = tc.query.Encode()
			}
			if got.Query != wantQuery {
				t.Errorf("query %q, want %q", got.Query, wantQuery)
			}
			if tc.body == "" {
				if len(got.Body) != 0 {
					t.Errorf("unexpected body %s", got.Body)
				}
				if ct := got.Header.Get("Content-Type"); ct != "" {
					t.Errorf("Content-Type %q without a body", ct)
				}
			} else {
				if !jsonEqual(t, got.Body, tc.body) {
					t.Errorf("body\n got: %s\nwant: %s", got.Body, tc.body)
				}
				if ct := got.Header.Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type %q", ct)
				}
			}
			key := got.Header.Values("Idempotency-Key")
			if idempotentOperations[tc.op] != (len(key) == 1) || len(key) > 1 {
				t.Errorf("Idempotency-Key %q on %s", key, tc.op)
			}
		})
	}
}
