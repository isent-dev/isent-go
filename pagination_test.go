package isent_test

import (
	"errors"
	"net/url"
	"testing"

	isent "isent.dev/go"
)

func TestAllWalksEveryPage(t *testing.T) {
	s := newStub(t,
		reply{Body: `{"object":"list","has_more":true,"data":[{"id":"ct_1"},{"id":"ct_2"}]}`},
		reply{Body: `{"object":"list","has_more":true,"data":[{"id":"ct_3"}]}`},
		reply{Body: `{"object":"list","has_more":false,"data":[{"id":"ct_4"}]}`},
	)
	var ids []string
	for c, err := range s.client().Contacts.All(ctx, isent.ListContactsParams{Search: "a", Limit: 2}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	if len(ids) != 4 || ids[3] != "ct_4" {
		t.Fatalf("ids %v", ids)
	}
	reqs := s.all()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, want := range []string{"", "ct_2", "ct_3"} {
		q, _ := url.ParseQuery(reqs[i].Query)
		if q.Get("after") != want || q.Get("limit") != "2" || q.Get("search") != "a" {
			t.Errorf("request %d: query %q", i, reqs[i].Query)
		}
	}
}

func TestAllStartsAfterTheGivenCursor(t *testing.T) {
	s := newStub(t, reply{Body: `{"object":"list","has_more":false,"data":[{"id":"em_9"}]}`})
	for _, err := range s.client().Emails.All(ctx, isent.ListEmailsParams{After: "em_8"}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if q, _ := url.ParseQuery(s.last(t).Query); q.Get("after") != "em_8" {
		t.Errorf("query %q", s.last(t).Query)
	}
}

func TestAllStopsWhenTheLoopBreaks(t *testing.T) {
	s := newStub(t, reply{Body: `{"object":"list","has_more":true,"data":[{"id":"bc_1"},{"id":"bc_2"}]}`},
		reply{Body: `{"object":"list","has_more":true,"data":[{"id":"bc_3"}]}`})
	for b, err := range s.client().Broadcasts.All(ctx, isent.ListBroadcastsParams{}) {
		if err != nil {
			t.Fatal(err)
		}
		if b.ID == "bc_1" {
			break
		}
	}
	if n := len(s.all()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestAllEndsOnEmptyPageOrStuckCursor(t *testing.T) {
	s := newStub(t, reply{Body: `{"object":"list","has_more":true,"data":[]}`})
	n := 0
	for _, err := range s.client().Suppressions.All(ctx, isent.ListSuppressionsParams{Reason: isent.SuppressionManual}) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 0 || len(s.all()) != 1 {
		t.Errorf("%d items, %d requests", n, len(s.all()))
	}

	// A server that answers the same page forever is not followed forever.
	s = newStub(t, reply{Body: `{"object":"list","has_more":true,"data":[{"id":"whd_1"}]}`})
	n = 0
	for _, err := range s.client().Webhooks.Deliveries.All(ctx, "wh_1", isent.ListWebhookDeliveriesParams{Limit: 1}) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 || len(s.all()) != 2 || s.last(t).Path != "/webhooks/wh_1/deliveries" {
		t.Errorf("%d items, %d requests", n, len(s.all()))
	}
}

func TestAllYieldsTheError(t *testing.T) {
	s := newStub(t,
		reply{Body: `{"object":"list","has_more":true,"data":[{"id":"em_1"}]}`},
		reply{Status: 403, Body: `{"name":"forbidden","message":"No."}`},
	)
	var ids []string
	var got error
	for e, err := range s.client().Emails.All(ctx, isent.ListEmailsParams{}) {
		if err != nil {
			got = err
			break
		}
		ids = append(ids, e.ID)
	}
	var apiErr *isent.Error
	if len(ids) != 1 || !errors.As(got, &apiErr) || apiErr.Name != isent.ErrorNameForbidden {
		t.Errorf("ids %v, err %v", ids, got)
	}

	// Ranging on after an error stops too.
	n := 0
	for _, err := range s.client().Emails.All(ctx, isent.ListEmailsParams{After: "em_1"}) {
		n++
		if err == nil {
			t.Error("want only the error")
		}
	}
	if n != 1 {
		t.Errorf("%d yields", n)
	}
}
