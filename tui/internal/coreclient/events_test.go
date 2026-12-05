package coreclient

import (
	"testing"
	"time"
)

func TestDNSEvent(t *testing.T) {
	event := Event{
		Type: "dns",
		Data: []byte(`{"domain":"example.com","type":"A","initiator":"tcp",` +
			`"upstream":"1.1.1.1","cached":true,"answers":["93.184.216.34"],` +
			`"rcode":"NOERROR","delay":12,"time":"2026-01-02T03:04:05Z"}`),
	}
	query, ok := event.DNS()
	if !ok {
		t.Fatal("dns event was rejected")
	}
	if query.Domain != "example.com" || query.Type != "A" || query.Initiator != "tcp" {
		t.Fatalf("unexpected query: %+v", query)
	}
	if query.Upstream != "1.1.1.1" || !query.Cached || query.Delay != 12 {
		t.Fatalf("unexpected query: %+v", query)
	}
	if len(query.Answers) != 1 || query.Answers[0] != "93.184.216.34" {
		t.Fatalf("unexpected answers: %+v", query.Answers)
	}
	if query.Rcode != "NOERROR" {
		t.Fatalf("rcode = %q, want NOERROR", query.Rcode)
	}
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if !query.Time.Equal(want) {
		t.Fatalf("time = %v, want %v", query.Time, want)
	}
}

func TestDNSEventErrorAndMissingTime(t *testing.T) {
	event := Event{
		Type: "dns",
		Data: []byte(`{"domain":"broken.test","type":"AAAA","error":"i/o timeout"}`),
	}
	query, ok := event.DNS()
	if !ok {
		t.Fatal("dns event was rejected")
	}
	if query.Error != "i/o timeout" {
		t.Fatalf("error = %q, want i/o timeout", query.Error)
	}
	if query.Time.IsZero() {
		t.Fatal("missing time was not filled in")
	}
}

func TestDNSEventRejectsOtherTypesAndBadPayload(t *testing.T) {
	if _, ok := (Event{Type: "log", Data: []byte(`{}`)}).DNS(); ok {
		t.Fatal("log event accepted as dns")
	}
	if _, ok := (Event{Type: "dns", Data: []byte(`not json`)}).DNS(); ok {
		t.Fatal("invalid payload accepted as dns")
	}
}
