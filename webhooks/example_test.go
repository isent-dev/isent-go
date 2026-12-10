package webhooks_test

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"

	"isent.dev/go/webhooks"
)

// Verify a request by hand: read the raw body, verify it, then switch on the event's type.
func ExampleVerifier_Verify() {
	verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	http.HandleFunc("POST /webhooks/isent", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}
		event, err := verifier.Verify(body, r.Header)
		var verr *webhooks.VerificationError
		if errors.As(err, &verr) {
			http.Error(w, string(verr.Reason), http.StatusBadRequest)
			return
		}
		switch e := event.(type) {
		case *webhooks.EmailBouncedEvent:
			log.Printf("bounced: %v (%s)", e.Data.To, e.Data.Event.Diagnostic)
		case *webhooks.ContactUpdatedEvent:
			log.Printf("contact %s changed", e.Data.Email)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// Handler verifies every request and hands your function the typed event; failures get 400 before it runs.
func ExampleVerifier_Handler() {
	verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /webhooks/isent", verifier.Handler(func(w http.ResponseWriter, r *http.Request, event webhooks.Event) {
		if e, ok := event.(*webhooks.EmailDeliveredEvent); ok {
			log.Printf("delivered %s to %v", e.Data.EmailID, e.Data.To)
		}
	}))
	log.Fatal(http.ListenAndServe(":8080", mux))
}

// Middleware fits any router that takes func(http.Handler) http.Handler; the event is in the request's context.
func ExampleVerifier_Middleware() {
	verifier, err := webhooks.NewVerifier(os.Getenv("ISENT_WEBHOOK_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event, _ := webhooks.EventFromContext(r.Context())
		log.Printf("%s at %s", event.EventType(), event.EventTime())
	})
	http.Handle("POST /webhooks/isent", verifier.Middleware(next))
}
