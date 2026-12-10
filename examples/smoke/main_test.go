package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type mailboxVector struct {
	Input    string `json:"input"`
	Expected string `json:"expected"`
}

type recipientListVector struct {
	Recipients []string `json:"recipients"`
	To         string   `json:"to"`
	Expected   bool     `json:"expected"`
}

func TestSmokeMailboxConformanceVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "tests", "contract", "smoke-mailbox-vectors.json"))
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("tests/contract fixtures are excluded from the published Go module")
		}
		t.Fatalf("read smoke-mailbox-vectors.json: %v", err)
	}
	var vectors []mailboxVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse smoke-mailbox-vectors.json: %v", err)
	}
	if len(vectors) == 0 {
		t.Fatal("expected non-empty mailbox vectors")
	}
	for _, tc := range vectors {
		if got := extractMailbox(tc.Input); got != tc.Expected {
			t.Errorf("extractMailbox(%q) = %q, want %q", tc.Input, got, tc.Expected)
		}
	}
	listRaw, err := os.ReadFile(filepath.Join("..", "..", "tests", "contract", "smoke-recipient-list-vectors.json"))
	if err != nil {
		if os.IsNotExist(err) && os.Getenv("CI") == "" {
			t.Skip("tests/contract fixtures are excluded from the published Go module")
		}
		t.Fatalf("read smoke-recipient-list-vectors.json: %v", err)
	}
	var listVectors []recipientListVector
	if err := json.Unmarshal(listRaw, &listVectors); err != nil {
		t.Fatalf("parse smoke-recipient-list-vectors.json: %v", err)
	}
	if len(listVectors) == 0 {
		t.Fatal("expected non-empty recipient list vectors")
	}
	for _, tc := range listVectors {
		if got := hasExpectedRecipient(tc.Recipients, tc.To); got != tc.Expected {
			t.Errorf("hasExpectedRecipient(%v, %q) = %v, want %v", tc.Recipients, tc.To, got, tc.Expected)
		}
	}
}
