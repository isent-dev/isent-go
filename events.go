package isent

import (
	"context"
	"net/http"
)

// AutomationRunStatus is the state of an automation run.
type AutomationRunStatus string

// The automation run statuses.
const (
	RunRunning   AutomationRunStatus = "running"
	RunWaiting   AutomationRunStatus = "waiting"
	RunCompleted AutomationRunStatus = "completed"
	RunFailed    AutomationRunStatus = "failed"
	RunCanceled  AutomationRunStatus = "canceled"
	RunExited    AutomationRunStatus = "exited"
)

// AutomationRun is one run of an automation, started by an event.
type AutomationRun struct {
	// Object is always "automation_run".
	Object string `json:"object"`
	// ID starts with run_.
	ID           string              `json:"id"`
	AutomationID string              `json:"automation_id"`
	Status       AutomationRunStatus `json:"status"`
}

// EventAccepted is the answer to Events.Send.
type EventAccepted struct {
	// Object is always "event".
	Object string `json:"object"`
	Event  string `json:"event"`
	// ContactID is the contact the event is about (created when the email was new).
	ContactID string `json:"contact_id"`
	// Runs are the automation runs the event started.
	Runs []AutomationRun `json:"runs"`
	// LimitReached is true when the monthly allowance blocked additional matching runs.
	LimitReached *bool `json:"limit_reached,omitempty"`
}

// SendEventParams is an event about a contact, which starts the automations listening for it. Give ContactID or
// Email (isent.String(...)); nil fields are left out.
type SendEventParams struct {
	// Event is the event's name, 2 to 64 characters, for example user.signed_up.
	Event string `json:"event"`
	// ContactID is the contact the event is about.
	ContactID *string `json:"contact_id,omitempty"`
	// Email is the contact's address instead; an unknown address becomes a new contact.
	Email *string `json:"email,omitempty"`
	// Payload is data for the automation's blocks, up to 16 KB; keys are sent as given.
	Payload map[string]any `json:"payload,omitzero"`
}

// EventsService sends events.
type EventsService struct{ client *Client }

// Send sends an event. It is idempotent, like Emails.Send: the SDK sends an Idempotency-Key.
// A partial 202 sets LimitReached. If the allowance blocks all matching runs, the API returns
// 429 monthly_quota_exceeded.
//
// POST /events
func (s *EventsService) Send(ctx context.Context, params SendEventParams, opts ...RequestOption) (*EventAccepted, error) {
	return call[EventAccepted](ctx, s.c(), operation{method: http.MethodPost, path: "/events", body: params, idempotent: true}, opts)
}
