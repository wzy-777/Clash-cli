package tui

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/coreclient"
)

func connectionInfo(
	id, host, process, network, rule, payload string,
	upload, download int64,
	start time.Time,
	chains ...string,
) coreclient.TrackerInfo {
	return coreclient.TrackerInfo{
		ID:          id,
		Upload:      upload,
		Download:    download,
		Start:       start,
		Chains:      chains,
		Rule:        rule,
		RulePayload: payload,
		Metadata: coreclient.Metadata{
			Network:         network,
			Host:            host,
			DestinationIP:   "203.0.113.10",
			DestinationPort: "443",
			SourceIP:        "127.0.0.1",
			SourcePort:      "50000",
			Process:         process,
			UID:             1000,
			DNSMode:         "fake-ip",
			DestinationGeoIP: []string{
				"US", "CA",
			},
			DestinationIPASN:  "AS15133",
			SpecialProxy:      "DIRECT",
			SpecialRules:      "SRC-PORT",
			RemoteDestination: "198.51.100.7:8443",
		},
	}
}

func fixtureConnections() []coreclient.TrackerInfo {
	base := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	return []coreclient.TrackerInfo{
		connectionInfo("a", "a.example", "curl", "tcp", "MATCH", "", 100, 10, base.Add(1*time.Second), "Proxy"),
		connectionInfo("b", "b.example", "chrome", "udp", "GEOIP", "CN", 300, 30, base.Add(2*time.Second), "DIRECT"),
		connectionInfo("c", "c.example", "curl", "tcp", "MATCH", "", 200, 20, base.Add(3*time.Second), "Node"),
	}
}

func connectionIDs(entries []connEntry) string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.Info.ID)
	}
	return strings.Join(ids, ",")
}

func TestConnectionFilterSearchSort(t *testing.T) {
	model := testModel(t)
	model.connections = fixtureConnections()

	if got := connectionIDs(model.connectionEntries()); got != "c,b,a" {
		t.Fatalf("default newest-first order = %q, want c,b,a", got)
	}

	model.connFilter.Network = "tcp"
	if got := connectionIDs(model.connectionEntries()); got != "c,a" {
		t.Fatalf("network filter = %q, want c,a", got)
	}
	model.connFilter.Network = ""
	model.connFilter.App = "curl"
	if got := connectionIDs(model.connectionEntries()); got != "c,a" {
		t.Fatalf("app filter = %q, want c,a", got)
	}
	model.connFilter.App = ""
	model.connFilter.Rule = "GEOIP(CN)"
	if got := connectionIDs(model.connectionEntries()); got != "b" {
		t.Fatalf("rule filter = %q, want b", got)
	}
	model.connFilter.Rule = ""
	model.connFilter.Proxy = "DIRECT"
	if got := connectionIDs(model.connectionEntries()); got != "b" {
		t.Fatalf("proxy filter = %q, want b", got)
	}
	model.connFilter = connFilterState{}

	model.connSearch = "curl a.example"
	if got := connectionIDs(model.connectionEntries()); got != "a" {
		t.Fatalf("search = %q, want a", got)
	}
	model.connSearch = "fake-ip"
	if got := connectionIDs(model.connectionEntries()); got != "c,b,a" {
		t.Fatalf("metadata search = %q, want all", got)
	}
	model.connSearch = ""

	model.connSort = connSortHost
	model.connSortAsc = true
	if got := connectionIDs(model.connectionEntries()); got != "a,b,c" {
		t.Fatalf("host ascending = %q, want a,b,c", got)
	}
	model.connSort = connSortUpload
	model.connSortAsc = false
	if got := connectionIDs(model.connectionEntries()); got != "b,c,a" {
		t.Fatalf("upload descending = %q, want b,c,a", got)
	}
	model.connSort = connSortProcess
	model.connSortAsc = true
	if got := connectionIDs(model.connectionEntries()); got != "b,a,c" {
		t.Fatalf("process ascending = %q, want b,a,c", got)
	}
}

func TestConnectionGrouping(t *testing.T) {
	model := testModel(t)
	model.connections = fixtureConnections()
	model.connGroup = connGroupApp
	entries := model.connectionEntries()
	if got := connectionIDs(entries); got != "b,c,a" {
		t.Fatalf("grouped order = %q, want chrome first then curl rows", got)
	}
	if key := connGroupKey(entries[0].Info, connGroupApp); key != "chrome(1000)" {
		t.Fatalf("app group key = %q", key)
	}
	if key := connGroupKey(entries[0].Info, connGroupExit); key != "DIRECT" {
		t.Fatalf("exit group key = %q", key)
	}

	model.page = PageConnections
	model.menuFocus = false
	model.connGroup = connGroupApp
	view := model.View()
	for _, want := range []string{"▸ chrome(1000)", "▸ curl(1000)", "group: App"} {
		if !strings.Contains(view, want) {
			t.Fatalf("grouped view missing %q:\n%s", want, view)
		}
	}
}

func TestRecentRequestsRing(t *testing.T) {
	ring := newRecentRequests(3)
	now := time.Now()
	ring.Set(coreclient.TrackerInfo{ID: "a", Start: now.Add(-3 * time.Second)}, now)
	ring.Set(coreclient.TrackerInfo{ID: "b", Start: now.Add(-2 * time.Second)}, now)
	ring.Set(coreclient.TrackerInfo{ID: "c", Start: now.Add(-time.Second)}, now)
	ring.Traffic("b", 50, 60, now.Add(time.Second))
	ring.Observe([]coreclient.TrackerInfo{
		{ID: "a", Start: now.Add(-3 * time.Second)},
		{ID: "b", Start: now.Add(-2 * time.Second)},
		{ID: "c", Start: now.Add(-time.Second)},
	}, now.Add(2*time.Second))
	ring.Observe([]coreclient.TrackerInfo{
		{ID: "b", Start: now.Add(-2 * time.Second)},
		{ID: "c", Start: now.Add(-time.Second)},
	}, now.Add(3*time.Second))

	if ring.Len() != 3 {
		t.Fatalf("len = %d, want 3", ring.Len())
	}
	closed := ring.At(0)
	if closed.Info.ID != "a" || closed.Open || closed.End.IsZero() {
		t.Fatalf("closed entry = %+v", closed)
	}
	updated := ring.At(1)
	if updated.Info.ID != "b" || updated.Info.Upload != 50 || updated.Info.Download != 60 {
		t.Fatalf("traffic totals = %+v", updated)
	}

	ring.Set(coreclient.TrackerInfo{ID: "d", Start: now}, now.Add(4*time.Second))
	if ring.Len() != 3 {
		t.Fatalf("len after eviction = %d, want 3", ring.Len())
	}
	if got := ring.At(0).Info.ID; got != "b" {
		t.Fatalf("oldest after eviction = %q, want b", got)
	}
	if _, ok := ring.index["a"]; ok {
		t.Fatal("evicted id stayed in the index")
	}
}

func TestRecentRequestEventsAndFeedSwitch(t *testing.T) {
	model := testModel(t)
	model.page = PageConnections
	model.menuFocus = false
	base := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)

	updated, _ := model.Update(eventMsg(coreclient.Event{
		Type: "request",
		Data: []byte(`{"id":"conn-1","upload":0,"download":0,"start":"2026-01-02T03:00:00Z",` +
			`"chains":["Proxy"],"rule":"MATCH","rulePayload":"","metadata":{"host":"recent.example",` +
			`"network":"tcp","process":"curl","destinationPort":"443"}}`),
	}))
	next := updated.(*Model)
	updated, _ = next.Update(eventMsg(coreclient.Event{
		Type: "requestTraffic",
		Data: []byte(`[{"id":"conn-1","upload":1024,"download":2048}]`),
	}))
	next = updated.(*Model)
	if next.recent.Len() != 1 {
		t.Fatalf("recent len = %d, want 1", next.recent.Len())
	}
	entry := next.recent.At(0)
	if !strings.EqualFold(entry.Info.Metadata.Host, "recent.example") || entry.Info.Upload != 1024 {
		t.Fatalf("recent entry = %+v", entry)
	}

	model.applyRefresh(refreshMsg{snapshot: &coreclient.Snapshot{Connections: []coreclient.TrackerInfo{{
		ID:       "conn-1",
		Start:    base,
		Metadata: coreclient.Metadata{Host: "recent.example", Network: "tcp", Process: "curl"},
	}}}})
	model.applyRefresh(refreshMsg{snapshot: &coreclient.Snapshot{Connections: []coreclient.TrackerInfo{}}})
	closed := model.recent.At(0)
	if closed.Open || closed.End.IsZero() {
		t.Fatalf("closed request = %+v", closed)
	}

	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	next = updated.(*Model)
	if next.connFeed != connFeedRecent {
		t.Fatalf("feed = %v, want recent", next.connFeed)
	}
	view := next.View()
	for _, want := range []string{"Recent", "recent.example", "1.0 KB", "2.0 KB"} {
		if !strings.Contains(view, want) {
			t.Fatalf("recent view missing %q:\n%s", want, view)
		}
	}
}

func TestConnectionSpeedSampling(t *testing.T) {
	start := time.Unix(100, 0)
	speeds, samples := sampleConnectionSpeeds(
		map[string]connSample{"a": {Upload: 1000, Download: 2000, At: start}},
		[]coreclient.TrackerInfo{{ID: "a", Upload: 3048, Download: 6096}},
		start.Add(2*time.Second),
	)
	speed := speeds["a"]
	if speed.Up != 1024 || speed.Down != 2048 {
		t.Fatalf("speeds = %+v, want 1024/2048", speed)
	}
	if samples["a"].Upload != 3048 {
		t.Fatalf("sample = %+v", samples["a"])
	}
	speeds, _ = sampleConnectionSpeeds(nil, []coreclient.TrackerInfo{{ID: "b"}}, start)
	if speeds["b"] != (connSpeed{}) {
		t.Fatalf("first sample speed = %+v, want zero", speeds["b"])
	}
}

func TestConnectionMenus(t *testing.T) {
	model := testModel(t)
	model.page = PageConnections
	model.menuFocus = false
	model.connections = fixtureConnections()

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("S")})
	next := updated.(*Model)
	if next.connMenu != connMenuSort {
		t.Fatalf("S opened menu %v, want sort", next.connMenu)
	}
	next.connValue = int(connSortHost)
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.connSort != connSortHost || !next.connSortAsc || next.connMenu != connMenuNone {
		t.Fatalf("sort menu applied %v asc=%v menu=%v", next.connSort, next.connSortAsc, next.connMenu)
	}

	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	next = updated.(*Model)
	next.connFacet = 2
	next.connValue = 1
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.connFilter.App != "chrome" {
		t.Fatalf("filter app = %q, want chrome", next.connFilter.App)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	next = updated.(*Model)
	if next.connFilter != (connFilterState{}) {
		t.Fatalf("filter was not cleared: %+v", next.connFilter)
	}
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next = updated.(*Model)

	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	next = updated.(*Model)
	next.connValue = int(connGroupExit)
	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next = updated.(*Model)
	if next.connGroup != connGroupExit {
		t.Fatalf("group = %v, want exit", next.connGroup)
	}
}

func TestConnectionDetailOverlayAndCopy(t *testing.T) {
	model := testModel(t)
	model.page = PageConnections
	model.menuFocus = false
	model.connections = fixtureConnections()
	model.connSort = connSortHost
	model.connSortAsc = true
	model.connIndex = 0

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next := updated.(*Model)
	if next.connDetail == nil {
		t.Fatal("enter did not open connection details")
	}
	view := next.View()
	for _, want := range []string{
		"Connection details",
		"curl(1000)",
		"127.0.0.1:50000",
		"203.0.113.10:443",
		"US CA",
		"AS15133",
		"fake-ip",
		"DIRECT",
		"SRC-PORT",
		"198.51.100.7:8443",
		"198.51.100.7:8443",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "CHAIN") {
		t.Fatalf("detail view duplicates the chain column:\n%s", view)
	}

	updated, cmd := next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")})
	next = updated.(*Model)
	if cmd == nil {
		t.Fatal("h returned no copy command")
	}
	if next.notice == "" {
		t.Fatal("copy did not set a notice")
	}
	if msg, ok := cmd().(copiedMsg); !ok || msg.text != "a.example" {
		t.Fatalf("copy command returned %#v", msg)
	}
	sequence := osc52Sequence("a.example")
	prefix := "\x1b]52;c;"
	if !strings.HasPrefix(sequence, prefix) || !strings.HasSuffix(sequence, "\x07") {
		t.Fatalf("copy sequence = %q", sequence)
	}
	encoded := strings.TrimSuffix(strings.TrimPrefix(sequence, prefix), "\x07")
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || string(decoded) != "a.example" {
		t.Fatalf("decoded clipboard = %q, %v", decoded, err)
	}

	updated, _ = next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if updated.(*Model).connDetail != nil {
		t.Fatal("esc did not close the detail overlay")
	}
}
