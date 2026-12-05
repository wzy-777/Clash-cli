package coreclient

import (
	"testing"
	"time"
)

func TestRequestEventDecodesDetails(t *testing.T) {
	event := Event{
		Type: "request",
		Data: []byte(`{"id":"conn-1","upload":12,"download":34,` +
			`"start":"2026-01-02T03:04:05Z","chains":["Proxy","Node"],` +
			`"providerChains":["airport"],"rule":"GEOIP","rulePayload":"CN",` +
			`"metadata":{"network":"tcp","type":"HTTP","host":"example.com",` +
			`"destinationIP":"93.184.216.34","destinationPort":"443",` +
			`"sourceIP":"127.0.0.1","sourcePort":"51000","uid":1000,` +
			`"process":"chrome","processPath":"/usr/bin/chrome",` +
			`"dnsMode":"fake-ip","destinationGeoIP":["US","CA"],` +
			`"sourceGeoIP":["CN"],"destinationIPASN":"AS15133",` +
			`"sourceIPASN":"AS4134","specialProxy":"DIRECT",` +
			`"specialRules":"SRC-PORT","remoteDestination":"198.51.100.7:8443"}}`),
	}
	info, ok := event.Request()
	if !ok {
		t.Fatal("request event was rejected")
	}
	if info.ID != "conn-1" || info.Upload != 12 || info.Download != 34 {
		t.Fatalf("unexpected info: %+v", info)
	}
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if !info.Start.Equal(want) {
		t.Fatalf("start = %v, want %v", info.Start, want)
	}
	metadata := info.Metadata
	if metadata.UID != 1000 || metadata.Process != "chrome" || metadata.ProcessPath != "/usr/bin/chrome" {
		t.Fatalf("process metadata = %+v", metadata)
	}
	if metadata.DNSMode != "fake-ip" || metadata.SpecialProxy != "DIRECT" || metadata.SpecialRules != "SRC-PORT" {
		t.Fatalf("dns/special metadata = %+v", metadata)
	}
	if len(metadata.DestinationGeoIP) != 2 || metadata.DestinationIPASN != "AS15133" {
		t.Fatalf("geo metadata = %+v", metadata)
	}
	if metadata.RemoteDestination != "198.51.100.7:8443" || metadata.Type != "HTTP" {
		t.Fatalf("destination metadata = %+v", metadata)
	}
	if len(info.ProviderChains) != 1 || info.ProviderChains[0] != "airport" {
		t.Fatalf("provider chains = %+v", info.ProviderChains)
	}
}

func TestRequestTrafficEventDecodesTotals(t *testing.T) {
	event := Event{
		Type: "requestTraffic",
		Data: []byte(`[{"id":"a","upload":10,"download":20},{"id":"b","upload":1,"download":2}]`),
	}
	traffic, ok := event.RequestTraffic()
	if !ok {
		t.Fatal("requestTraffic event was rejected")
	}
	if len(traffic) != 2 || traffic[0].ID != "a" || traffic[0].Upload != 10 || traffic[1].Download != 2 {
		t.Fatalf("traffic = %+v", traffic)
	}
}

func TestRequestEventsRejectOtherTypesAndBadPayloads(t *testing.T) {
	if _, ok := (Event{Type: "log", Data: []byte(`{}`)}).Request(); ok {
		t.Fatal("log event accepted as request")
	}
	if _, ok := (Event{Type: "request", Data: []byte(`not json`)}).Request(); ok {
		t.Fatal("invalid request accepted")
	}
	if _, ok := (Event{Type: "request"}).RequestTraffic(); ok {
		t.Fatal("request event accepted as traffic")
	}
	if _, ok := (Event{Type: "requestTraffic", Data: []byte(`nope`)}).RequestTraffic(); ok {
		t.Fatal("invalid traffic accepted")
	}
}
