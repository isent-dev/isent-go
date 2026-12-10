package isent_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	isent "isent.dev/go"
)

// Send an email. The key comes from WithAPIKey, or from the ISENT_API_KEY environment variable.
func Example() {
	client := isent.NewClient(isent.WithAPIKey("is_live_..."))

	sent, err := client.Emails.Send(context.Background(), isent.SendEmailParams{
		From:    "Acme <hello@mail.acme.com>",
		To:      []string{"amira@example.com"},
		Subject: isent.String("Welcome to Acme"),
		HTML:    isent.String("<p>Thanks for signing up.</p>"),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(sent.ID)
}

func ExampleNewClient() {
	client := isent.NewClient(
		isent.WithAPIKey("is_live_..."),      // default: ISENT_API_KEY
		isent.WithTimeout(10*time.Second),    // per attempt; default 30 s
		isent.WithMaxRetries(3),              // default 2
		isent.WithHeader("X-Team", "growth"), // sent with every request
	)
	_ = client
}

// Branch on the error's Name; StatusCode is the HTTP status (0 when no answer arrived).
func ExampleError() {
	client := isent.NewClient()
	_, err := client.Domains.Get(context.Background(), "dom_123")
	var apiErr *isent.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Name {
		case isent.ErrorNameNotFound:
			fmt.Println("no such domain")
		case isent.ErrorNameRateLimitExceeded:
			fmt.Println("retry after", apiErr.Header.Get("Retry-After"))
		default:
			fmt.Println(apiErr.Name, apiErr.StatusCode, apiErr.Message, apiErr.RequestID)
		}
	}
}

// All fetches the pages as the loop goes; break to stop early.
func ExampleContactsService_All() {
	client := isent.NewClient()
	for contact, err := range client.Contacts.All(context.Background(), isent.ListContactsParams{Limit: 100}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(contact.Email)
	}
}

// Files, readers and URLs are read when the email is sent, within the call's context and timeout.
func ExampleAttachmentFromFile() {
	client := isent.NewClient()
	_, err := client.Emails.Send(context.Background(), isent.SendEmailParams{
		From:    "Acme <billing@mail.acme.com>",
		To:      []string{"amira@example.com", "finance@example.com"},
		Subject: isent.String("Your invoice"),
		Text:    isent.String("Attached."),
		Attachments: []isent.Attachment{
			isent.AttachmentFromFile("invoices/2026-12.pdf"),
			isent.AttachmentFromURL("https://acme.com/terms.pdf"),
			isent.AttachmentFromBytes("note.txt", []byte("Thanks!")),
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// The SDK sends a UUID v7 Idempotency-Key on every send; pass your own to make a retry from a queue or a later
// process return the first answer instead of sending again.
func ExampleWithIdempotencyKey() {
	client := isent.NewClient()
	var resp isent.Response
	_, err := client.Emails.Send(context.Background(), isent.SendEmailParams{
		From:     "Acme <hello@mail.acme.com>",
		To:       []string{"amira@example.com"},
		Template: &isent.TemplateRef{ID: "order-confirmation", Variables: map[string]any{"order_id": "o_42"}},
	}, isent.WithIdempotencyKey("order-42-confirmation"), isent.WithResponse(&resp))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("replayed:", resp.IdempotentReplayed(), "remaining:", resp.RateLimit().Remaining)
}

// Null clears a field; Value sets it; a zero Nullable leaves it as it is.
func ExampleNullable() {
	client := isent.NewClient()
	_, err := client.Contacts.Update(context.Background(), "amira@example.com", isent.UpdateContactParams{
		FirstName:    isent.Value("Amira"),
		LastName:     isent.Null[string](),
		Unsubscribed: isent.Bool(false),
	})
	if err != nil {
		log.Fatal(err)
	}
}
