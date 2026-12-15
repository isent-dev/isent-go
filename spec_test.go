package isent_test

// Spec coverage: fails when the OpenAPI document has an operation, a schema, a schema property, an enum value or a
// query parameter the SDK does not implement, so a change to the contract breaks CI until the SDK follows it.

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	isent "isent.dev/go"
	"isent.dev/go/webhooks"
)

type schema struct {
	Ref                  string             `json:"$ref"`
	Type                 any                `json:"type"`
	Properties           map[string]*schema `json:"properties"`
	Items                *schema            `json:"items"`
	AnyOf                []*schema          `json:"anyOf"`
	OneOf                []*schema          `json:"oneOf"`
	AdditionalProperties any                `json:"additionalProperties"`
	Enum                 []string           `json:"enum"`
	Required             []string           `json:"required"`
	MinLength            *int               `json:"minLength"`
	MinItems             *int               `json:"minItems"`
	MinProperties        *int               `json:"minProperties"`
	Minimum              *float64           `json:"minimum"`
	ExclusiveMinimum     *float64           `json:"exclusiveMinimum"`
	Pattern              string             `json:"pattern"`
	Format               string             `json:"format"`
}

type openAPI struct {
	Paths map[string]map[string]struct {
		OperationID string `json:"operationId"`
		Parameters  []struct {
			Name   string  `json:"name"`
			In     string  `json:"in"`
			Schema *schema `json:"schema"`
		} `json:"parameters"`
		RequestBody *struct {
			Content map[string]struct {
				Schema *schema `json:"schema"`
			} `json:"content"`
		} `json:"requestBody"`
	} `json:"paths"`
	Webhooks map[string]map[string]struct {
		RequestBody struct {
			Content map[string]struct {
				Schema *schema `json:"schema"`
			} `json:"content"`
		} `json:"requestBody"`
	} `json:"webhooks"`
	Components struct {
		Schemas map[string]*schema `json:"schemas"`
	} `json:"components"`
}

func readSpec(t *testing.T) *openAPI {
	t.Helper()
	raw, err := os.ReadFile("openapi/isent.openapi.json")
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("openapi/isent.openapi.json is excluded from the published Go module")
		}
		t.Fatalf("reading the spec: %v", err)
	}
	var spec openAPI
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parsing the spec: %v", err)
	}
	return &spec
}

// schemaTypes maps every component schema to the Go type that implements it.
var schemaTypes = map[string]reflect.Type{
	"ApiKey":                    reflect.TypeFor[isent.APIKey](),
	"ApiKeyCreated":             reflect.TypeFor[isent.APIKeyCreated](),
	"ApiKeyList":                reflect.TypeFor[isent.List[isent.APIKey]](),
	"AttachmentDownload":        reflect.TypeFor[[]byte](),
	"AutomationRun":             reflect.TypeFor[isent.AutomationRun](),
	"Broadcast":                 reflect.TypeFor[isent.Broadcast](),
	"BroadcastList":             reflect.TypeFor[isent.List[isent.Broadcast]](),
	"Contact":                   reflect.TypeFor[isent.Contact](),
	"ContactList":               reflect.TypeFor[isent.List[isent.Contact]](),
	"ContactTopic":              reflect.TypeFor[isent.ContactTopic](),
	"ContactTopicList":          reflect.TypeFor[isent.List[isent.ContactTopic]](),
	"DeletedObject":             reflect.TypeFor[isent.DeletedObject](),
	"DeletedSuppression":        reflect.TypeFor[isent.DeletedSuppression](),
	"DnsRecord":                 reflect.TypeFor[isent.DNSRecord](),
	"Domain":                    reflect.TypeFor[isent.Domain](),
	"DomainList":                reflect.TypeFor[isent.List[isent.Domain]](),
	"Email":                     reflect.TypeFor[isent.Email](),
	"EmailAttachment":           reflect.TypeFor[isent.EmailAttachment](),
	"EmailDetail":               reflect.TypeFor[isent.EmailDetail](),
	"EmailEvent":                reflect.TypeFor[isent.EmailEvent](),
	"EmailList":                 reflect.TypeFor[isent.List[isent.Email]](),
	"EmailTag":                  reflect.TypeFor[isent.EmailTag](),
	"EventAccepted":             reflect.TypeFor[isent.EventAccepted](),
	"ReceivedEmail":             reflect.TypeFor[isent.ReceivedEmail](),
	"ReceivedEmailAttachment":   reflect.TypeFor[isent.ReceivedEmailAttachment](),
	"ReceivedEmailDetail":       reflect.TypeFor[isent.ReceivedEmailDetail](),
	"ReceivedEmailList":         reflect.TypeFor[isent.List[isent.ReceivedEmail]](),
	"SandboxEmail":              reflect.TypeFor[isent.SandboxEmail](),
	"Segment":                   reflect.TypeFor[isent.Segment](),
	"SegmentContactRemoved":     reflect.TypeFor[isent.SegmentContactRemoved](),
	"SegmentContactsAdded":      reflect.TypeFor[isent.SegmentContactsAdded](),
	"SegmentList":               reflect.TypeFor[isent.List[isent.Segment]](),
	"SendBatchResponse":         reflect.TypeFor[isent.SendBatchResponse](),
	"SendEmailRequest":          reflect.TypeFor[isent.SendEmailParams](),
	"SendEmailResponse":         reflect.TypeFor[isent.SendEmailResponse](),
	"Suppression":               reflect.TypeFor[isent.Suppression](),
	"SuppressionList":           reflect.TypeFor[isent.List[isent.Suppression]](),
	"Template":                  reflect.TypeFor[isent.Template](),
	"TemplateList":              reflect.TypeFor[isent.List[isent.Template]](),
	"TemplateVariable":          reflect.TypeFor[isent.TemplateVariable](),
	"Topic":                     reflect.TypeFor[isent.Topic](),
	"TopicList":                 reflect.TypeFor[isent.List[isent.Topic]](),
	"Webhook":                   reflect.TypeFor[isent.Webhook](),
	"WebhookDelivery":           reflect.TypeFor[isent.WebhookDelivery](),
	"WebhookDeliveryList":       reflect.TypeFor[isent.List[isent.WebhookDelivery]](),
	"WebhookList":               reflect.TypeFor[isent.List[isent.Webhook]](),
	"WebhookWithSecret":         reflect.TypeFor[isent.WebhookWithSecret](),
	"EmailSentEvent":            reflect.TypeFor[webhooks.EmailSentEvent](),
	"EmailDeliveredEvent":       reflect.TypeFor[webhooks.EmailDeliveredEvent](),
	"EmailDeliveryDelayedEvent": reflect.TypeFor[webhooks.EmailDeliveryDelayedEvent](),
	"EmailBouncedEvent":         reflect.TypeFor[webhooks.EmailBouncedEvent](),
	"EmailComplainedEvent":      reflect.TypeFor[webhooks.EmailComplainedEvent](),
	"EmailOpenedEvent":          reflect.TypeFor[webhooks.EmailOpenedEvent](),
	"EmailClickedEvent":         reflect.TypeFor[webhooks.EmailClickedEvent](),
	"EmailSuppressedEvent":      reflect.TypeFor[webhooks.EmailSuppressedEvent](),
	"EmailReceivedEvent":        reflect.TypeFor[webhooks.EmailReceivedEvent](),
	"EmailScheduledEvent":       reflect.TypeFor[webhooks.EmailScheduledEvent](),
	"EmailFailedEvent":          reflect.TypeFor[webhooks.EmailFailedEvent](),
	"DomainCreatedEvent":        reflect.TypeFor[webhooks.DomainCreatedEvent](),
	"DomainUpdatedEvent":        reflect.TypeFor[webhooks.DomainUpdatedEvent](),
	"DomainDeletedEvent":        reflect.TypeFor[webhooks.DomainDeletedEvent](),
	"ContactCreatedEvent":       reflect.TypeFor[webhooks.ContactCreatedEvent](),
	"ContactUpdatedEvent":       reflect.TypeFor[webhooks.ContactUpdatedEvent](),
	"ContactDeletedEvent":       reflect.TypeFor[webhooks.ContactDeletedEvent](),
}

// requestTypes maps every operation with a request body to its Go params type.
var requestTypes = map[string]reflect.Type{
	"apiKeys.create":         reflect.TypeFor[isent.CreateAPIKeyParams](),
	"broadcasts.create":      reflect.TypeFor[isent.CreateBroadcastParams](),
	"broadcasts.update":      reflect.TypeFor[isent.UpdateBroadcastParams](),
	"broadcasts.send":        reflect.TypeFor[isent.SendBroadcastParams](),
	"contacts.create":        reflect.TypeFor[isent.CreateContactParams](),
	"contacts.update":        reflect.TypeFor[isent.UpdateContactParams](),
	"contacts.topics.update": reflect.TypeFor[[]isent.TopicSubscription](),
	"domains.create":         reflect.TypeFor[isent.CreateDomainParams](),
	"domains.update":         reflect.TypeFor[isent.UpdateDomainParams](),
	"emails.send":            reflect.TypeFor[isent.SendEmailParams](),
	"emails.simulate":        reflect.TypeFor[isent.SimulateEmailParams](),
	"emails.batch":           reflect.TypeFor[[]isent.BatchEmailParams](),
	"emails.update":          reflect.TypeFor[isent.UpdateEmailParams](),
	"events.send":            reflect.TypeFor[isent.SendEventParams](),
	"segments.create":        reflect.TypeFor[isent.CreateSegmentParams](),
	"segments.update":        reflect.TypeFor[isent.UpdateSegmentParams](),
	"segments.contacts.add":  reflect.TypeFor[isent.AddSegmentContactsParams](),
	"suppressions.create":    reflect.TypeFor[isent.CreateSuppressionParams](),
	"templates.create":       reflect.TypeFor[isent.CreateTemplateParams](),
	"templates.update":       reflect.TypeFor[isent.UpdateTemplateParams](),
	"topics.create":          reflect.TypeFor[isent.CreateTopicParams](),
	"topics.update":          reflect.TypeFor[isent.UpdateTopicParams](),
	"webhooks.create":        reflect.TypeFor[isent.CreateWebhookParams](),
	"webhooks.update":        reflect.TypeFor[isent.UpdateWebhookParams](),
	"webhooks.test":          reflect.TypeFor[isent.TestWebhookParams](),
}

// queryTypes maps every operation with query parameters to its Go params type.
var queryTypes = map[string]reflect.Type{
	"emails.list":              reflect.TypeFor[isent.ListEmailsParams](),
	"receivedEmails.list":      reflect.TypeFor[isent.ListReceivedEmailsParams](),
	"contacts.list":            reflect.TypeFor[isent.ListContactsParams](),
	"broadcasts.list":          reflect.TypeFor[isent.ListBroadcastsParams](),
	"suppressions.list":        reflect.TypeFor[isent.ListSuppressionsParams](),
	"webhooks.deliveries.list": reflect.TypeFor[isent.ListWebhookDeliveriesParams](),
}

func values[T ~string](v ...T) []string {
	out := make([]string, len(v))
	for i, x := range v {
		out[i] = string(x)
	}
	return out
}

// enumValues lists the constants of every Go type that holds an enum of the spec: an enum value without a constant
// fails the coverage tests.
var enumValues = map[reflect.Type][]string{
	reflect.TypeFor[isent.APIKeyPermission](): values(isent.APIKeyFullAccess, isent.APIKeySendingAccess),
	reflect.TypeFor[isent.APIKeyMode]():       values(isent.APIKeyModeLive, isent.APIKeyModeTest),
	reflect.TypeFor[isent.BroadcastStatus](): values(isent.BroadcastDraft, isent.BroadcastScheduled, isent.BroadcastHeld,
		isent.BroadcastSending, isent.BroadcastSent, isent.BroadcastCanceled),
	reflect.TypeFor[isent.DomainStatus](): values(isent.DomainStatusNotStarted, isent.DomainStatusPending,
		isent.DomainStatusVerified, isent.DomainStatusTemporaryFailure, isent.DomainStatusFailed),
	reflect.TypeFor[isent.TLSMode](): values(isent.TLSOpportunistic, isent.TLSEnforced),
	reflect.TypeFor[isent.IPPool]():  values(isent.IPPoolShared, isent.IPPoolDedicated),
	reflect.TypeFor[isent.EmailStatus](): values(isent.EmailStatusQueued, isent.EmailStatusScheduled,
		isent.EmailStatusSent, isent.EmailStatusDelivered, isent.EmailStatusDeliveryDelayed, isent.EmailStatusOpened,
		isent.EmailStatusClicked, isent.EmailStatusBounced, isent.EmailStatusComplained, isent.EmailStatusSuppressed,
		isent.EmailStatusFailed, isent.EmailStatusCanceled),
	reflect.TypeFor[isent.EmailEventType](): values(isent.EmailEventScheduled, isent.EmailEventSent,
		isent.EmailEventDelivered, isent.EmailEventDeliveryDelayed, isent.EmailEventOpened, isent.EmailEventClicked,
		isent.EmailEventBounced, isent.EmailEventComplained, isent.EmailEventSuppressed, isent.EmailEventFailed,
		isent.EmailEventReceived, isent.EmailEventCanceled),
	reflect.TypeFor[isent.AutomationRunStatus](): values(isent.RunRunning, isent.RunWaiting, isent.RunCompleted,
		isent.RunFailed, isent.RunCanceled, isent.RunExited),
	reflect.TypeFor[isent.TemplateStatus](): values(isent.TemplateDraft, isent.TemplatePublished),
	reflect.TypeFor[isent.TemplateEditor](): values(isent.TemplateEditorVisual, isent.TemplateEditorHTML),
	reflect.TypeFor[isent.TemplateVariableType](): values(isent.VariableString, isent.VariableNumber, isent.VariableURL,
		isent.VariableDate),
	reflect.TypeFor[isent.SuppressionReason](): values(isent.SuppressionBounce, isent.SuppressionComplaint,
		isent.SuppressionUnsubscribe, isent.SuppressionManual),
	reflect.TypeFor[isent.TopicSubscriptionDefault](): values(isent.TopicOptIn, isent.TopicOptOut),
	reflect.TypeFor[isent.TopicVisibility]():          values(isent.TopicPublic, isent.TopicPrivate),
	reflect.TypeFor[isent.WebhookEventType]():         values(isent.WebhookEventTypes...),
	reflect.TypeFor[isent.WebhookStatus]():            values(isent.WebhookEnabled, isent.WebhookDisabled),
	reflect.TypeFor[isent.WebhookDeliveryStatus](): values(isent.DeliveryPending, isent.DeliveryRetrying,
		isent.DeliverySucceeded, isent.DeliveryFailed),
}

// notModelled are the spec's properties the SDK leaves out on purpose, with the reason.
var notModelled = map[string]string{
	"emails.batch[].attachments":  "the API refuses attachments in a batch",
	"emails.batch[].scheduled_at": "the API refuses scheduling in a batch",
}

// plainEnums are the enum properties the SDK keeps as a plain string, by Go type and JSON name, with the values the
// field's comment lists: a new value fails the coverage tests until the comment names it.
var plainEnums = map[string][]string{
	"isent.DNSRecord.record":     {"ownership", "dkim", "spf", "dmarc", "receiving", "tracking"},
	"isent.DNSRecord.type":       {"TXT", "MX", "CNAME"},
	"isent.DeletedObject.object": {"domain", "api_key", "contact", "segment", "topic", "broadcast", "template", "webhook"},

	// The schema's enum includes null, decoded into []string as an empty string.
	"isent.ReceivedEmailAttachment.disposition": {"attachment", "inline", ""},
}

// reporter is the part of *testing.T the checks use, so that a test can check the checks.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// specOperations lists the spec's operationIds with their method and path.
func specOperations(spec *openAPI) map[string][2]string {
	out := map[string][2]string{}
	for path, item := range spec.Paths {
		for method, op := range item {
			if op.OperationID != "" {
				out[op.OperationID] = [2]string{strings.ToUpper(method), path}
			}
		}
	}
	return out
}

func TestSpecOperationsAreImplemented(t *testing.T) {
	spec := readSpec(t)
	ops := specOperations(spec)
	if len(ops) == 0 {
		t.Fatal("the spec has no operations")
	}
	covered := map[string]bool{}
	for _, tc := range operationCases {
		want, ok := ops[tc.op]
		if !ok {
			t.Errorf("%s is not in the spec", tc.op)
			continue
		}
		covered[tc.op] = true
		if tc.method != want[0] {
			t.Errorf("%s: method %s, the spec says %s", tc.op, tc.method, want[0])
		}
		if !pathMatches(want[1], tc.path) {
			t.Errorf("%s: path %s does not match the spec's %s", tc.op, tc.path, want[1])
		}
	}
	var missing []string
	for op := range ops {
		if !covered[op] {
			missing = append(missing, op)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("operations in the spec without an SDK method (or a test): %v", missing)
	}

	// The contract runner and the paginated iterators cover the same operations.
	for op := range ops {
		if _, ok := calls(isent.NewClient())[op]; !ok {
			t.Errorf("%s has no entry in the contract runner", op)
		}
	}
}

func TestSpecIdempotentOperations(t *testing.T) {
	spec := readSpec(t)
	for _, item := range spec.Paths {
		for _, op := range item {
			has := slices.ContainsFunc(op.Parameters, func(p struct {
				Name   string  `json:"name"`
				In     string  `json:"in"`
				Schema *schema `json:"schema"`
			},
			) bool {
				return p.In == "header" && strings.EqualFold(p.Name, "Idempotency-Key")
			})
			if has != idempotentOperations[op.OperationID] {
				t.Errorf("%s: the spec's Idempotency-Key header (%v) and the SDK disagree", op.OperationID, has)
			}
		}
	}
}

func TestSpecPaginatedOperationsHaveIterators(t *testing.T) {
	raw, err := os.ReadFile("openapi/isent.openapi.json")
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("openapi/isent.openapi.json is excluded from the published Go module")
		}
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Pagination  any    `json:"x-isent-pagination"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	iterators := walks(isent.NewClient())
	n := 0
	for _, item := range spec.Paths {
		for _, op := range item {
			if op.Pagination == nil {
				continue
			}
			n++
			if _, ok := iterators[op.OperationID]; !ok {
				t.Errorf("%s is paginated but has no All iterator", op.OperationID)
			}
		}
	}
	if n != len(iterators) {
		t.Errorf("the spec has %d paginated operations, the SDK %d iterators", n, len(iterators))
	}
}

func TestSpecSchemasAreImplemented(t *testing.T) {
	checkSchemas(t, readSpec(t))
}

func TestSpecRequestBodiesAreImplemented(t *testing.T) {
	checkRequests(t, readSpec(t))
}

// The checks above catch drift: a property, an enum value or a query parameter the SDK lacks.
func TestSpecCoverageCatchesDrift(t *testing.T) {
	type check struct {
		name   string
		change func(spec *openAPI)
		run    func(r reporter, spec *openAPI)
		want   string
	}
	queryParam := func(op, name string) func(spec *openAPI) {
		return func(spec *openAPI) {
			for _, item := range spec.Paths {
				for method, o := range item {
					if o.OperationID == op {
						o.Parameters = append(o.Parameters, struct {
							Name   string  `json:"name"`
							In     string  `json:"in"`
							Schema *schema `json:"schema"`
						}{Name: name, In: "query", Schema: &schema{Type: "string"}})
						item[method] = o
					}
				}
			}
		}
	}
	checks := []check{
		{"schema property", func(spec *openAPI) {
			spec.Components.Schemas["Template"].Properties["thumbnail"] = &schema{Type: "string"}
		}, checkSchemas, "Template.thumbnail: no field"},
		{"enum value", func(spec *openAPI) {
			e := spec.Components.Schemas["Template"].Properties["editor"]
			e.Enum = append(e.Enum, "markdown")
		}, checkSchemas, `Template.editor: enum value "markdown"`},
		{"request property", func(spec *openAPI) {
			spec.Paths["/templates"]["post"].RequestBody.Content["application/json"].Schema.Properties["thumbnail"] = &schema{Type: "string"}
		}, checkRequests, "templates.create.thumbnail: no field"},
		{"request enum value", func(spec *openAPI) {
			v := spec.Paths["/templates"]["post"].RequestBody.Content["application/json"].Schema.Properties["variables"].Items.Properties["type"]
			v.Enum = append(v.Enum, "color")
		}, checkRequests, `templates.create.variables[].type: enum value "color"`},
		{"query parameter", queryParam("emails.list", "status"), checkRequests, "emails.list: query parameter status"},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			spec := readSpec(t)
			var clean collected
			c.run(&clean, spec)
			if len(clean) > 0 {
				t.Fatalf("the unchanged spec already fails: %v", clean)
			}
			c.change(spec)
			var got collected
			c.run(&got, spec)
			if !slices.ContainsFunc(got, func(m string) bool { return strings.Contains(m, c.want) }) {
				t.Errorf("want a failure containing %q, got %v", c.want, got)
			}
		})
	}
}

// collected records the failures of a check.
type collected []string

func (*collected) Helper() {}

func (c *collected) Errorf(format string, args ...any) { *c = append(*c, fmt.Sprintf(format, args...)) }

func checkSchemas(r reporter, spec *openAPI) {
	r.Helper()
	for name, s := range spec.Components.Schemas {
		switch name {
		case "WebhookEvent":
			// A oneOf of the event schemas: webhooks.Event, checked below.
			continue
		case "ApiError":
			checkAPIError(r, s)
			continue
		}
		typ, ok := schemaTypes[name]
		if !ok {
			r.Errorf("schema %s has no Go type", name)
			continue
		}
		checkSchema(r, spec, name, s, typ)
	}
}

func checkRequests(r reporter, spec *openAPI) {
	r.Helper()
	for _, item := range spec.Paths {
		for _, op := range item {
			if op.RequestBody != nil {
				typ, ok := requestTypes[op.OperationID]
				if !ok {
					r.Errorf("%s: the request body has no Go type", op.OperationID)
					continue
				}
				checkSchema(r, spec, op.OperationID, op.RequestBody.Content["application/json"].Schema, typ)
			}
			var query []string
			schemas := map[string]*schema{}
			for _, p := range op.Parameters {
				if p.In == "query" {
					query = append(query, p.Name)
					schemas[p.Name] = p.Schema
				}
			}
			if len(query) == 0 {
				continue
			}
			typ, ok := queryTypes[op.OperationID]
			if !ok {
				r.Errorf("%s: the query parameters have no Go type", op.OperationID)
				continue
			}
			fields := jsonFields(typ)
			for _, q := range query {
				ft, ok := fields[q]
				if !ok {
					r.Errorf("%s: query parameter %s is not in %s", op.OperationID, q, typ)
					continue
				}
				checkSchema(r, spec, op.OperationID+"."+q, schemas[q], ft)
			}
		}
	}
}

func TestSpecWebhookEvents(t *testing.T) {
	spec := readSpec(t)
	var names []string
	for name, item := range spec.Webhooks {
		names = append(names, name)
		post, ok := item["post"]
		if !ok {
			t.Errorf("webhook %s has no post", name)
			continue
		}
		ref := post.RequestBody.Content["application/json"].Schema.Ref
		schemaName := strings.TrimPrefix(ref, "#/components/schemas/")
		typ, ok := schemaTypes[schemaName]
		if !ok {
			t.Errorf("webhook %s (%s) has no Go type", name, ref)
			continue
		}
		event, err := webhooks.ParseEvent([]byte(`{"type":"` + name + `","created_at":"2026-01-01T00:00:00Z","data":{}}`))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := reflect.TypeOf(event).Elem(); got != typ {
			t.Errorf("%s decodes to %s, want %s", name, got, typ)
		}
	}
	if len(names) != len(isent.WebhookEventTypes) {
		t.Errorf("the spec has %d webhook events, isent.WebhookEventTypes %d", len(names), len(isent.WebhookEventTypes))
	}
	for _, name := range names {
		if !slices.Contains(isent.WebhookEventTypes, isent.WebhookEventType(name)) {
			t.Errorf("%s is not in isent.WebhookEventTypes", name)
		}
	}
}

// pathMatches reports whether an escaped path fills a spec path template such as /webhooks/{id}/deliveries.
func pathMatches(template, path string) bool {
	want, got := strings.Split(template, "/"), strings.Split(path, "/")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if strings.HasPrefix(want[i], "{") {
			if got[i] == "" {
				return false
			}
		} else if want[i] != got[i] {
			return false
		}
	}
	return true
}

func checkAPIError(t reporter, s *schema) {
	t.Helper()
	fields := map[string]string{"statusCode": "StatusCode", "name": "Name", "message": "Message"}
	typ := reflect.TypeFor[isent.Error]()
	for prop := range s.Properties {
		field, ok := fields[prop]
		if !ok {
			t.Errorf("ApiError.%s has no isent.Error field", prop)
			continue
		}
		if _, ok := typ.FieldByName(field); !ok {
			t.Errorf("isent.Error has no %s", field)
		}
	}
	names := []isent.ErrorName{
		isent.ErrorNameValidationError, isent.ErrorNameMissingAPIKey, isent.ErrorNameInvalidAPIKey,
		isent.ErrorNameRestrictedAPIKey, isent.ErrorNameForbidden, isent.ErrorNameNotFound, isent.ErrorNameConflict,
		isent.ErrorNameRateLimitExceeded, isent.ErrorNameDailyQuotaExceeded, isent.ErrorNameMonthlyQuotaExceeded,
		isent.ErrorNamePlanLimitReached, isent.ErrorNameSendingRestricted, isent.ErrorNameDailyLimitReached,
		isent.ErrorNameEmailNotVerified, isent.ErrorNameSendingPaused, isent.ErrorNameInvalidFromAddress,
		isent.ErrorNameInvalidAttachment, isent.ErrorNameInvalidScheduledAt, isent.ErrorNameInvalidIdempotencyKey,
		isent.ErrorNameInvalidIdempotentRequest, isent.ErrorNameConcurrentIdempotentRequests,
		isent.ErrorNameInvalidSignature, isent.ErrorNameNotImplemented, isent.ErrorNameInternalServerError,
	}
	for _, n := range s.Properties["name"].Enum {
		if !slices.Contains(names, isent.ErrorName(n)) {
			t.Errorf("ApiError name %s has no ErrorName constant", n)
		}
	}
}

// jsonFields returns a struct type's fields by JSON name, embedded structs included.
func jsonFields(typ reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return out
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			for k, v := range jsonFields(f.Type) {
				if _, ok := out[k]; !ok {
					out[k] = v
				}
			}
			continue
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f.Type
	}
	return out
}

func resolve(spec *openAPI, s *schema) *schema {
	for s != nil && s.Ref != "" {
		s = spec.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
	}
	return s
}

var nullableType = regexp.MustCompile(`^isent\.Nullable\[(.+)\]$`)

// elem unwraps pointers, slices, arrays and isent.Nullable to the type that holds the schema's properties.
func elem(typ reflect.Type) reflect.Type {
	for {
		switch {
		case typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array:
			typ = typ.Elem()
		case nullableType.MatchString(typ.String()):
			f, _ := typ.FieldByName("value")
			typ = f.Type
		default:
			return typ
		}
	}
}

// checkSchema checks that typ has a JSON field for every property of s, recursively, and a constant for every enum
// value.
func checkSchema(t reporter, spec *openAPI, where string, s *schema, typ reflect.Type) {
	t.Helper()
	s = resolve(spec, s)
	if s == nil {
		return
	}
	typ = elem(typ)
	checkEnum(t, where, s, typ)
	if s.Items != nil {
		checkSchema(t, spec, where+"[]", s.Items, typ)
		return
	}
	for _, variant := range append(append([]*schema{}, s.AnyOf...), s.OneOf...) {
		if v := resolve(spec, variant); v != nil && (len(v.Properties) > 0 || v.Items != nil) {
			checkSchema(t, spec, where, v, typ)
		}
	}
	if len(s.Properties) == 0 {
		if s.AdditionalProperties != nil && typ.Kind() != reflect.Map && typ.Kind() != reflect.Interface &&
			typ != reflect.TypeFor[json.RawMessage]() {
			t.Errorf("%s: a free-form object should be a map, not %s", where, typ)
		}
		return
	}
	if typ.Kind() == reflect.Interface {
		return
	}
	fields := jsonFields(typ)
	for prop, ps := range s.Properties {
		ft, ok := fields[prop]
		if _, skip := notModelled[where+"."+prop]; skip {
			if ok {
				t.Errorf("%s.%s: %s has the field, but notModelled says it should not", where, prop, typ)
			}
			continue
		}
		if !ok {
			t.Errorf("%s.%s: no field in %s", where, prop, typ)
			continue
		}
		if elem(ft) == reflect.TypeFor[string]() {
			checkPlainEnum(t, where+"."+prop, typ.String()+"."+prop, resolve(spec, ps))
		}
		checkSchema(t, spec, where+"."+prop, ps, ft)
	}
}

// checkEnum checks that typ has a constant for every value of an enum (plain strings: see checkPlainEnum).
func checkEnum(t reporter, where string, s *schema, typ reflect.Type) {
	t.Helper()
	if len(s.Enum) == 0 || typ == reflect.TypeFor[string]() {
		return
	}
	known, ok := enumValues[typ]
	if !ok {
		t.Errorf("%s: %s holds an enum but has no entry in enumValues", where, typ)
		return
	}
	for _, v := range s.Enum {
		if !slices.Contains(known, v) {
			t.Errorf("%s: enum value %q has no %s constant", where, v, typ)
		}
	}
}

// checkPlainEnum checks an enum property held by a plain string (field is "isent.Type.json_name") against plainEnums.
func checkPlainEnum(t reporter, where, field string, s *schema) {
	t.Helper()
	if s != nil && s.Items != nil {
		s = s.Items
	}
	if s == nil || len(s.Enum) == 0 {
		return
	}
	known, ok := plainEnums[field]
	if !ok {
		t.Errorf("%s: an enum (%v) held by a plain string; give it a named type with constants", where, s.Enum)
		return
	}
	for _, v := range s.Enum {
		if !slices.Contains(known, v) {
			t.Errorf("%s: enum value %q is not in plainEnums (and the comment of %s)", where, v, field)
		}
	}
}
