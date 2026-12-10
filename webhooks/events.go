package webhooks

import (
	"encoding/json"
	"fmt"
	"time"

	isent "isent.dev/go"
	"isent.dev/go/internal/flex"
)

// Event is a verified webhook event. Switch on its concrete type:
//
//	switch e := event.(type) {
//	case *webhooks.EmailBouncedEvent:
//		suppress(e.Data.To)
//	case *webhooks.DomainUpdatedEvent:
//		log.Println(e.Data.Name, e.Data.Status)
//	}
//
// An event type the SDK does not know yet arrives as *UnknownEvent.
type Event interface {
	// EventType is the event's type, such as email.delivered.
	EventType() isent.WebhookEventType
	// EventTime is when the event happened (its created_at).
	EventTime() time.Time
}

// Envelope holds the fields every event has.
type Envelope struct {
	// Type is the event's type.
	Type isent.WebhookEventType `json:"type"`
	// CreatedAt is when the event happened.
	CreatedAt time.Time `json:"created_at"`
}

// EventType returns e.Type.
func (e Envelope) EventType() isent.WebhookEventType { return e.Type }

// EventTime returns e.CreatedAt.
func (e Envelope) EventTime() time.Time { return e.CreatedAt }

// EmailEventData is what every email event carries about the email.
type EmailEventData struct {
	EmailID     string           `json:"email_id"`
	From        string           `json:"from"`
	To          []string         `json:"to"`
	Subject     string           `json:"subject"`
	Tags        []isent.EmailTag `json:"tags"`
	BroadcastID *string          `json:"broadcast_id"`
	// CreatedAt is when the email was created.
	CreatedAt time.Time `json:"created_at"`
}

// DeliveryReport is the mail server's delivery report.
type DeliveryReport struct {
	SMTPResponse string `json:"smtpResponse,omitempty"`
	// Recipients are the recipients this report is about.
	Recipients []string `json:"recipients,omitempty"`
}

// DelayReport is a delay report, or a soft (transient) bounce: those arrive as email.delivery_delayed, never as
// email.bounced.
type DelayReport struct {
	DelayType string `json:"delayType,omitempty"`
	// ExpiresAt is when delivery stops being retried.
	ExpiresAt     string   `json:"expiresAt,omitempty"`
	BounceType    string   `json:"bounceType,omitempty"`
	BounceSubType string   `json:"bounceSubType,omitempty"`
	Recipients    []string `json:"recipients,omitempty"`
	// Diagnostic is the receiving server's answer, e.g. 550 5.1.1 user unknown.
	Diagnostic string `json:"diagnostic,omitempty"`
}

// BounceReport is a bounce report. email.bounced always means a permanent bounce.
type BounceReport struct {
	// BounceType is Permanent or Transient.
	BounceType string `json:"bounceType,omitempty"`
	// BounceSubType is e.g. General or NoEmail.
	BounceSubType string   `json:"bounceSubType,omitempty"`
	Recipients    []string `json:"recipients,omitempty"`
	// Diagnostic is the receiving server's answer, e.g. 550 5.1.1 user unknown.
	Diagnostic string `json:"diagnostic,omitempty"`
}

// ComplaintReport is a spam complaint.
type ComplaintReport struct {
	Recipients   []string `json:"recipients,omitempty"`
	FeedbackType string   `json:"feedbackType,omitempty"`
}

// OpenReport is an open.
type OpenReport struct {
	UserAgent string `json:"userAgent,omitempty"`
	IPAddress string `json:"ipAddress,omitempty"`
}

// ClickReport is a click.
type ClickReport struct {
	Link      string `json:"link,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	IPAddress string `json:"ipAddress,omitempty"`
}

// FailureReport is the transport's rejection.
type FailureReport struct {
	Reason string `json:"reason,omitempty"`
}

// EmailSentData is the data of email.sent.
type EmailSentData struct {
	EmailEventData
}

// EmailDeliveredData is the data of email.delivered.
type EmailDeliveredData struct {
	EmailEventData
	Event DeliveryReport `json:"event"`
}

// EmailDeliveryDelayedData is the data of email.delivery_delayed.
type EmailDeliveryDelayedData struct {
	EmailEventData
	Event DelayReport `json:"event"`
}

// EmailBouncedData is the data of email.bounced.
type EmailBouncedData struct {
	EmailEventData
	Event BounceReport `json:"event"`
}

// EmailComplainedData is the data of email.complained.
type EmailComplainedData struct {
	EmailEventData
	Event ComplaintReport `json:"event"`
}

// EmailOpenedData is the data of email.opened.
type EmailOpenedData struct {
	EmailEventData
	Event OpenReport `json:"event"`
}

// EmailClickedData is the data of email.clicked.
type EmailClickedData struct {
	EmailEventData
	Event ClickReport `json:"event"`
}

// EmailSuppressedData is the data of email.suppressed.
type EmailSuppressedData struct {
	EmailEventData
	// Recipients were left out because they are on the suppression list.
	Recipients []string `json:"recipients"`
}

// EmailScheduledData is the data of email.scheduled.
type EmailScheduledData struct {
	EmailEventData
	ScheduledAt time.Time `json:"scheduled_at"`
}

// EmailFailedData is the data of email.failed.
type EmailFailedData struct {
	EmailEventData
	// Reason is why the transport refused the email.
	Reason string `json:"reason,omitempty"`
	// Event is the rejection report, when there is one.
	Event *FailureReport `json:"event,omitempty"`
}

// ReceivedAttachment is the metadata of an inbound email's attachment.
type ReceivedAttachment struct {
	Filename string `json:"filename"`
	// ContentType is the MIME type.
	ContentType string `json:"content_type"`
	// Size is in bytes.
	Size int64 `json:"size"`
}

// UnmarshalJSON accepts the size as a number or a numeric string.
func (a *ReceivedAttachment) UnmarshalJSON(b []byte) error {
	type plain ReceivedAttachment
	aux := struct {
		*plain
		Size flex.Int `json:"size"`
	}{plain: (*plain)(a)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	a.Size = int64(aux.Size)
	return nil
}

// EmailReceivedData is the data of email.received: an inbound email, received and parsed.
type EmailReceivedData struct {
	// EmailID is the stored inbound email.
	EmailID string `json:"email_id"`
	// InboxID is the inbox it was filed in, if any.
	InboxID  *string  `json:"inbox_id"`
	ThreadID *string  `json:"thread_id"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	Cc       []string `json:"cc"`
	Subject  string   `json:"subject"`
	// MessageID is the Message-ID header.
	MessageID   *string              `json:"message_id"`
	Attachments []ReceivedAttachment `json:"attachments"`
	// CreatedAt is when isent received it.
	CreatedAt time.Time `json:"created_at"`
}

// EmailSentEvent is sent when the email was handed to the recipient's mail server.
type EmailSentEvent struct {
	Envelope
	Data EmailSentData `json:"data"`
}

// EmailDeliveredEvent is sent when the recipient's mail server accepted the email.
type EmailDeliveredEvent struct {
	Envelope
	Data EmailDeliveredData `json:"data"`
}

// EmailDeliveryDelayedEvent is sent when delivery is taking longer; the email is still being retried (soft
// bounces too).
type EmailDeliveryDelayedEvent struct {
	Envelope
	Data EmailDeliveryDelayedData `json:"data"`
}

// EmailBouncedEvent is sent when the email was permanently rejected; the address is suppressed.
type EmailBouncedEvent struct {
	Envelope
	Data EmailBouncedData `json:"data"`
}

// EmailComplainedEvent is sent when the email was marked as spam; the address is suppressed.
type EmailComplainedEvent struct {
	Envelope
	Data EmailComplainedData `json:"data"`
}

// EmailOpenedEvent is sent when the email was opened (open tracking on).
type EmailOpenedEvent struct {
	Envelope
	Data EmailOpenedData `json:"data"`
}

// EmailClickedEvent is sent when a link was clicked (click tracking on).
type EmailClickedEvent struct {
	Envelope
	Data EmailClickedData `json:"data"`
}

// EmailSuppressedEvent is sent when recipients were skipped because they are suppressed.
type EmailSuppressedEvent struct {
	Envelope
	Data EmailSuppressedData `json:"data"`
}

// EmailReceivedEvent is sent when an inbound email was received and parsed.
type EmailReceivedEvent struct {
	Envelope
	Data EmailReceivedData `json:"data"`
}

// EmailScheduledEvent is sent when the email was accepted for sending later.
type EmailScheduledEvent struct {
	Envelope
	Data EmailScheduledData `json:"data"`
}

// EmailFailedEvent is sent when the email could not be sent.
type EmailFailedEvent struct {
	Envelope
	Data EmailFailedData `json:"data"`
}

// DomainCreatedEvent is sent when a domain was added.
type DomainCreatedEvent struct {
	Envelope
	Data isent.Domain `json:"data"`
}

// DomainUpdatedEvent is sent when a domain changed, its status after a check or its settings.
type DomainUpdatedEvent struct {
	Envelope
	Data isent.Domain `json:"data"`
}

// DomainDeletedEvent is sent when a domain was deleted.
type DomainDeletedEvent struct {
	Envelope
	Data isent.Domain `json:"data"`
}

// ContactCreatedEvent is sent when a contact was created.
type ContactCreatedEvent struct {
	Envelope
	Data isent.Contact `json:"data"`
}

// ContactUpdatedEvent is sent when a contact changed, unsubscribed or changed topics.
type ContactUpdatedEvent struct {
	Envelope
	Data isent.Contact `json:"data"`
}

// ContactDeletedEvent is sent when a contact was deleted.
type ContactDeletedEvent struct {
	Envelope
	Data isent.Contact `json:"data"`
}

// UnknownEvent is an event of a type this SDK version does not know; Data is its data as received.
type UnknownEvent struct {
	Envelope
	Data json.RawMessage `json:"data"`
}

// newEvent returns an empty event of the type's concrete Go type.
func newEvent(t isent.WebhookEventType) Event {
	switch t {
	case isent.EventEmailSent:
		return &EmailSentEvent{}
	case isent.EventEmailDelivered:
		return &EmailDeliveredEvent{}
	case isent.EventEmailDeliveryDelayed:
		return &EmailDeliveryDelayedEvent{}
	case isent.EventEmailBounced:
		return &EmailBouncedEvent{}
	case isent.EventEmailComplained:
		return &EmailComplainedEvent{}
	case isent.EventEmailOpened:
		return &EmailOpenedEvent{}
	case isent.EventEmailClicked:
		return &EmailClickedEvent{}
	case isent.EventEmailSuppressed:
		return &EmailSuppressedEvent{}
	case isent.EventEmailReceived:
		return &EmailReceivedEvent{}
	case isent.EventEmailScheduled:
		return &EmailScheduledEvent{}
	case isent.EventEmailFailed:
		return &EmailFailedEvent{}
	case isent.EventDomainCreated:
		return &DomainCreatedEvent{}
	case isent.EventDomainUpdated:
		return &DomainUpdatedEvent{}
	case isent.EventDomainDeleted:
		return &DomainDeletedEvent{}
	case isent.EventContactCreated:
		return &ContactCreatedEvent{}
	case isent.EventContactUpdated:
		return &ContactUpdatedEvent{}
	case isent.EventContactDeleted:
		return &ContactDeletedEvent{}
	default:
		return &UnknownEvent{}
	}
}

// ParseEvent decodes an event's JSON into its concrete type, without verifying a signature. Use Verify for requests.
func ParseEvent(payload []byte) (Event, error) {
	var head struct {
		Type *string `json:"type"`
	}
	if err := json.Unmarshal(payload, &head); err != nil {
		return nil, fmt.Errorf("webhooks: the payload is not JSON: %w", err)
	}
	if head.Type == nil {
		return nil, fmt.Errorf("webhooks: the payload is not an event ({ type, created_at, data })")
	}
	event := newEvent(isent.WebhookEventType(*head.Type))
	if err := json.Unmarshal(payload, event); err != nil {
		return nil, fmt.Errorf("webhooks: the %s event cannot be read: %w", *head.Type, err)
	}
	return event, nil
}
