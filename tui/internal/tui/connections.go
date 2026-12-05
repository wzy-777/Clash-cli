package tui

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/chen08209/flclash-tui/internal/coreclient"
)

const maxRecentRequests = 2000

type connFeedKind int

const (
	connFeedLive connFeedKind = iota
	connFeedRecent
)

type connSortKey int

const (
	connSortStart connSortKey = iota
	connSortHost
	connSortProcess
	connSortNetwork
	connSortChain
	connSortUpload
	connSortDownload
	connSortUploadSpeed
	connSortDownloadSpeed
	connSortDuration
	connSortRule
	connSortCount
)

var connSortLabels = []string{
	"Start", "Host", "Process", "Network", "Chain", "Upload", "Download",
	"Upload/s", "Download/s", "Duration", "Rule",
}

type connGroupKind int

const (
	connGroupNone connGroupKind = iota
	connGroupApp
	connGroupHost
	connGroupRule
	connGroupExit
	connGroupCount
)

var connGroupLabels = []string{"None", "App", "Host", "Rule", "Exit"}

type connMenuKind int

const (
	connMenuNone connMenuKind = iota
	connMenuFilter
	connMenuSort
	connMenuGroup
)

type connFilterState struct {
	Network string
	Rule    string
	App     string
	Proxy   string
}

type connFacet struct {
	label string
	value func(connFilterState) string
	set   func(*connFilterState, string)
}

var connFacets = []connFacet{
	{
		label: "Network",
		value: func(filter connFilterState) string { return filter.Network },
		set:   func(filter *connFilterState, value string) { filter.Network = value },
	},
	{
		label: "Rule",
		value: func(filter connFilterState) string { return filter.Rule },
		set:   func(filter *connFilterState, value string) { filter.Rule = value },
	},
	{
		label: "App",
		value: func(filter connFilterState) string { return filter.App },
		set:   func(filter *connFilterState, value string) { filter.App = value },
	},
	{
		label: "Proxy",
		value: func(filter connFilterState) string { return filter.Proxy },
		set:   func(filter *connFilterState, value string) { filter.Proxy = value },
	},
}

type connSpeed struct {
	Up   int64
	Down int64
}

type connSample struct {
	Upload   int64
	Download int64
	At       time.Time
}

type connEntry struct {
	Info      coreclient.TrackerInfo
	Open      bool
	FirstSeen time.Time
	LastSeen  time.Time
	End       time.Time
	UpSpeed   int64
	DownSpeed int64
}

type recentRequest struct {
	Info      coreclient.TrackerInfo
	Open      bool
	Observed  bool
	FirstSeen time.Time
	LastSeen  time.Time
	End       time.Time
}

// recentRequests keeps a bounded, insertion-ordered window of opened requests;
// closed ones stay until the window evicts them.
type recentRequests struct {
	entries []recentRequest
	start   int
	count   int
	index   map[string]int
}

func newRecentRequests(capacity int) *recentRequests {
	if capacity <= 0 {
		capacity = 1
	}
	return &recentRequests{
		entries: make([]recentRequest, capacity),
		index:   map[string]int{},
	}
}

func (r *recentRequests) Len() int {
	return r.count
}

func (r *recentRequests) At(index int) recentRequest {
	capacity := cap(r.entries)
	return r.entries[(r.start+index)%capacity]
}

func (r *recentRequests) slot(index int) *recentRequest {
	capacity := cap(r.entries)
	return &r.entries[(r.start+index)%capacity]
}

func (r *recentRequests) Set(info coreclient.TrackerInfo, now time.Time) *recentRequest {
	if index, ok := r.index[info.ID]; ok {
		entry := &r.entries[index]
		upload := max(entry.Info.Upload, info.Upload)
		download := max(entry.Info.Download, info.Download)
		entry.Info = info
		entry.Info.Upload = upload
		entry.Info.Download = download
		entry.Open = true
		entry.LastSeen = now
		if entry.FirstSeen.IsZero() {
			entry.FirstSeen = firstSeen(info, now)
		}
		return entry
	}
	capacity := cap(r.entries)
	var index int
	if r.count == capacity {
		index = r.start
		delete(r.index, r.entries[index].Info.ID)
		r.start = (r.start + 1) % capacity
	} else {
		index = (r.start + r.count) % capacity
		r.count++
	}
	r.entries[index] = recentRequest{
		Info:      info,
		Open:      true,
		FirstSeen: firstSeen(info, now),
		LastSeen:  now,
	}
	r.index[info.ID] = index
	return &r.entries[index]
}

func firstSeen(info coreclient.TrackerInfo, now time.Time) time.Time {
	if info.Start.IsZero() {
		return now
	}
	return info.Start
}

func (r *recentRequests) Traffic(id string, upload, download int64, now time.Time) {
	entry := r.find(id)
	if entry == nil {
		entry = r.Set(coreclient.TrackerInfo{ID: id}, now)
	}
	entry.Info.Upload = upload
	entry.Info.Download = download
	entry.LastSeen = now
}

func (r *recentRequests) find(id string) *recentRequest {
	index, ok := r.index[id]
	if !ok {
		return nil
	}
	return &r.entries[index]
}

// Observe reconciles the ring with a live snapshot: an entry that was seen in
// an earlier snapshot and is now gone is closed, while new connections join.
func (r *recentRequests) Observe(infos []coreclient.TrackerInfo, now time.Time) {
	present := make(map[string]coreclient.TrackerInfo, len(infos))
	for _, info := range infos {
		present[info.ID] = info
	}
	for index := 0; index < r.count; index++ {
		entry := r.slot(index)
		if entry.Observed && entry.Open {
			if _, ok := present[entry.Info.ID]; !ok {
				entry.Open = false
				entry.End = now
			}
		}
	}
	for _, info := range infos {
		entry := r.Set(info, now)
		entry.Observed = true
	}
}

func (r *recentRequests) Clear() {
	for index := 0; index < r.count; index++ {
		r.slot(index).Info.ID = ""
	}
	clear(r.index)
	r.start = 0
	r.count = 0
}

func sampleConnectionSpeeds(
	previous map[string]connSample,
	connections []coreclient.TrackerInfo,
	now time.Time,
) (map[string]connSpeed, map[string]connSample) {
	speeds := make(map[string]connSpeed, len(connections))
	samples := make(map[string]connSample, len(connections))
	for _, connection := range connections {
		sample := connSample{
			Upload:   connection.Upload,
			Download: connection.Download,
			At:       now,
		}
		samples[connection.ID] = sample
		if before, ok := previous[connection.ID]; ok && now.After(before.At) {
			seconds := now.Sub(before.At).Seconds()
			up := int64(float64(max(int64(0), connection.Upload-before.Upload)) / seconds)
			down := int64(float64(max(int64(0), connection.Download-before.Download)) / seconds)
			speeds[connection.ID] = connSpeed{Up: up, Down: down}
		}
	}
	return speeds, samples
}

func (m *Model) connectionEntries() []connEntry {
	var entries []connEntry
	if m.connFeed == connFeedRecent {
		for index := 0; index < m.recent.Len(); index++ {
			request := m.recent.At(index)
			entries = append(entries, connEntry{
				Info:      request.Info,
				Open:      request.Open,
				FirstSeen: request.FirstSeen,
				LastSeen:  request.LastSeen,
				End:       request.End,
			})
		}
	} else {
		now := time.Now()
		for _, info := range m.connections {
			entry := connEntry{Info: info, Open: true, FirstSeen: firstSeen(info, now), LastSeen: now}
			if speed, ok := m.connSpeeds[info.ID]; ok {
				entry.UpSpeed = speed.Up
				entry.DownSpeed = speed.Down
			}
			entries = append(entries, entry)
		}
	}
	filtered := entries[:0]
	for _, entry := range entries {
		if connMatchesFilter(entry.Info, m.connFilter) && connMatchesSearch(m.connSearch, connSearchFields(entry.Info)...) {
			filtered = append(filtered, entry)
		}
	}
	entries = filtered
	sort.SliceStable(entries, func(i, j int) bool {
		return m.connLess(entries[i], entries[j])
	})
	if m.connGroup != connGroupNone {
		sort.SliceStable(entries, func(i, j int) bool {
			return strings.ToLower(connGroupKey(entries[i].Info, m.connGroup)) <
				strings.ToLower(connGroupKey(entries[j].Info, m.connGroup))
		})
	}
	return entries
}

func (m *Model) connLess(left, right connEntry) bool {
	comparison := 0
	switch m.connSort {
	case connSortHost:
		comparison = strings.Compare(strings.ToLower(connHost(left.Info)), strings.ToLower(connHost(right.Info)))
	case connSortProcess:
		comparison = strings.Compare(strings.ToLower(connProcess(left.Info)), strings.ToLower(connProcess(right.Info)))
	case connSortNetwork:
		comparison = strings.Compare(strings.ToLower(left.Info.Metadata.Network), strings.ToLower(right.Info.Metadata.Network))
	case connSortChain:
		comparison = strings.Compare(strings.ToLower(connExit(left.Info)), strings.ToLower(connExit(right.Info)))
	case connSortUpload:
		comparison = compareInt64(left.Info.Upload, right.Info.Upload)
	case connSortDownload:
		comparison = compareInt64(left.Info.Download, right.Info.Download)
	case connSortUploadSpeed:
		comparison = compareInt64(left.UpSpeed, right.UpSpeed)
	case connSortDownloadSpeed:
		comparison = compareInt64(left.DownSpeed, right.DownSpeed)
	case connSortDuration:
		comparison = left.FirstSeen.Compare(right.FirstSeen)
	case connSortRule:
		comparison = strings.Compare(
			strings.ToLower(ruleText(left.Info.Rule, left.Info.RulePayload)),
			strings.ToLower(ruleText(right.Info.Rule, right.Info.RulePayload)),
		)
	default:
		comparison = left.FirstSeen.Compare(right.FirstSeen)
	}
	if comparison == 0 {
		return false
	}
	if m.connSortAsc {
		return comparison < 0
	}
	return comparison > 0
}

func compareInt64(left, right int64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func connMatchesFilter(info coreclient.TrackerInfo, filter connFilterState) bool {
	if filter.Network != "" && !strings.EqualFold(info.Metadata.Network, filter.Network) {
		return false
	}
	if filter.Rule != "" && !strings.EqualFold(ruleText(info.Rule, info.RulePayload), filter.Rule) {
		return false
	}
	if filter.App != "" && !strings.EqualFold(info.Metadata.Process, filter.App) {
		return false
	}
	if filter.Proxy != "" && !strings.EqualFold(connExit(info), filter.Proxy) {
		return false
	}
	return true
}

func connSearchFields(info coreclient.TrackerInfo) []string {
	metadata := info.Metadata
	fields := []string{
		metadata.Network,
		metadata.Type,
		metadata.Host,
		metadata.DestinationIP,
		metadata.DestinationPort,
		metadata.SourceIP,
		metadata.SourcePort,
		metadata.Process,
		metadata.ProcessPath,
		metadata.DNSMode,
		metadata.RemoteDestination,
		metadata.DestinationIPASN,
		metadata.SourceIPASN,
		metadata.SpecialProxy,
		metadata.SpecialRules,
		info.Rule,
		info.RulePayload,
	}
	fields = append(fields, metadata.DestinationGeoIP...)
	fields = append(fields, metadata.SourceGeoIP...)
	fields = append(fields, info.Chains...)
	return fields
}

func connMatchesSearch(query string, fields ...string) bool {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return true
	}
	text := strings.ToLower(strings.Join(fields, "\x00"))
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

func connFacetValues(facet int, entries []connEntry) []string {
	seen := map[string]bool{}
	values := make([]string, 0, len(entries))
	for _, entry := range entries {
		var value string
		switch facet {
		case 0:
			value = entry.Info.Metadata.Network
		case 1:
			value = ruleText(entry.Info.Rule, entry.Info.RulePayload)
		case 2:
			value = entry.Info.Metadata.Process
		case 3:
			value = connExit(entry.Info)
		}
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}

func (m *Model) allConnectionEntries() []connEntry {
	entries := m.connectionEntries()
	if m.connSearch == "" && m.connFilter == (connFilterState{}) {
		return entries
	}
	// Facet menus offer every value in the feed, not only the ones the
	// current filters leave visible.
	filter, search := m.connFilter, m.connSearch
	m.connFilter, m.connSearch = connFilterState{}, ""
	entries = m.connectionEntries()
	m.connFilter, m.connSearch = filter, search
	return entries
}

func connGroupKey(info coreclient.TrackerInfo, group connGroupKind) string {
	switch group {
	case connGroupApp:
		return connProcess(info)
	case connGroupHost:
		return connHost(info)
	case connGroupRule:
		return ruleText(info.Rule, info.RulePayload)
	case connGroupExit:
		return connExit(info)
	default:
		return ""
	}
}

func connHost(info coreclient.TrackerInfo) string {
	host := info.Metadata.Host
	if host == "" {
		host = info.Metadata.DestinationIP
	}
	if host == "" {
		return "-"
	}
	if port := info.Metadata.DestinationPort; port != "" {
		return host + ":" + port
	}
	return host
}

func connProcess(info coreclient.TrackerInfo) string {
	process := info.Metadata.Process
	if process == "" {
		process = info.Metadata.ProcessPath
	}
	if process == "" {
		return "-"
	}
	if info.Metadata.UID != 0 {
		return fmt.Sprintf("%s(%d)", process, info.Metadata.UID)
	}
	return process
}

func connExit(info coreclient.TrackerInfo) string {
	if len(info.Chains) == 0 {
		return "-"
	}
	return info.Chains[0]
}

func connEndpoints(info coreclient.TrackerInfo) (source, destination string) {
	metadata := info.Metadata
	return connEndpoint(metadata.SourceIP, metadata.SourcePort),
		connEndpoint(metadata.DestinationIP, metadata.DestinationPort)
}

func connEndpoint(ip, port string) string {
	if ip == "" {
		return ""
	}
	if port == "" {
		return ip
	}
	return net.JoinHostPort(ip, port)
}

func connDuration(entry connEntry, now time.Time) time.Duration {
	end := entry.End
	if entry.Open || end.IsZero() {
		end = now
	}
	duration := end.Sub(entry.FirstSeen)
	if duration < 0 {
		return 0
	}
	return duration
}

func formatDuration(duration time.Duration) string {
	seconds := int64(duration.Seconds())
	if seconds < 60 {
		return fmt.Sprintf("%ds", max(int64(0), seconds))
	}
	minutes := float64(seconds) / 60
	if minutes < 60 {
		if minutes < 10 {
			return fmt.Sprintf("%.1fm", minutes)
		}
		return fmt.Sprintf("%.0fm", minutes)
	}
	return fmt.Sprintf("%.1fh", minutes/60)
}

func (m *Model) clampConnIndex() {
	length := len(m.connectionEntries())
	if m.connIndex >= length {
		m.connIndex = max(0, length-1)
	}
	if m.connIndex < 0 {
		m.connIndex = 0
	}
}

func (m *Model) selectedConnection() (connEntry, bool) {
	entries := m.connectionEntries()
	if m.connIndex < 0 || m.connIndex >= len(entries) {
		return connEntry{}, false
	}
	return entries[m.connIndex], true
}

func (m *Model) handleConnectionsKey(key string) (tea.Model, tea.Cmd) {
	entries := m.connectionEntries()
	switch key {
	case "up", "k":
		if m.connIndex > 0 {
			m.connIndex--
		}
	case "down", "j":
		if m.connIndex < len(entries)-1 {
			m.connIndex++
		}
	case "left", "h":
		m.menuFocus = true
	case "g":
		m.connIndex = 0
	case "G":
		m.connIndex = max(0, len(entries)-1)
	case "enter":
		if entry, ok := m.selectedConnection(); ok {
			info := entry.Info
			m.connDetail = &info
		}
	case "x":
		if m.connFeed != connFeedLive {
			m.err = "close is only available in the live feed"
			return m, nil
		}
		if entry, ok := m.selectedConnection(); ok {
			m.busy = "closing connection"
			return m, m.closeConnectionCmd(entry.Info.ID)
		}
	case "X":
		if m.connFeed != connFeedLive {
			m.err = "closing all is only available in the live feed"
			return m, nil
		}
		if len(entries) > 0 {
			m.busy = "closing all connections"
			return m, m.closeAllConnectionsCmd()
		}
	case "/":
		m.startSearch("connections", m.connSearch)
		return m, textinput.Blink
	case "f":
		m.connMenu = connMenuFilter
		m.connFacet, m.connValue = 0, 0
	case "S":
		m.connMenu = connMenuSort
		m.connFacet, m.connValue = 0, int(m.connSort)
	case "v":
		m.connMenu = connMenuGroup
		m.connFacet, m.connValue = 0, int(m.connGroup)
	case "R":
		if m.connFeed == connFeedLive {
			m.connFeed = connFeedRecent
		} else {
			m.connFeed = connFeedLive
		}
		m.connIndex = 0
		m.connDetail = nil
		m.clampConnIndex()
	case "c":
		m.connSearch = ""
		m.connFilter = connFilterState{}
		m.connIndex = 0
	}
	return m, nil
}

func (m *Model) handleConnMenuKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "ctrl+d", "q", "Q":
		return m, tea.Quit
	case "esc":
		m.connMenu = connMenuNone
	case "up", "k":
		if m.connValue > 0 {
			m.connValue--
		}
	case "down", "j":
		limit := len(m.connFacetValues())
		if m.connMenu == connMenuSort {
			limit = int(connSortCount)
		} else if m.connMenu == connMenuGroup {
			limit = int(connGroupCount)
		}
		if m.connValue < limit-1 {
			m.connValue++
		}
	case "left", "h", "tab":
		if m.connMenu == connMenuFilter {
			m.connFacet = (m.connFacet + len(connFacets) - 1) % len(connFacets)
			m.connValue = 0
		}
	case "right", "l", "shift+tab":
		if m.connMenu == connMenuFilter {
			m.connFacet = (m.connFacet + 1) % len(connFacets)
			m.connValue = 0
		}
	case "enter":
		m.applyConnMenu()
	case "c":
		if m.connMenu == connMenuFilter {
			m.connFilter = connFilterState{}
			m.connValue = 0
		}
	}
	return m, nil
}

func (m *Model) connFacetValues() []string {
	values := []string{"(all)"}
	values = append(values, connFacetValues(m.connFacet, m.allConnectionEntries())...)
	return values
}

func (m *Model) applyConnMenu() {
	switch m.connMenu {
	case connMenuFilter:
		values := m.connFacetValues()
		if len(values) == 0 {
			return
		}
		value := ""
		if m.connValue > 0 && m.connValue < len(values) {
			value = values[m.connValue]
		}
		connFacets[m.connFacet].set(&m.connFilter, value)
		m.connIndex = 0
		m.clampConnIndex()
	case connMenuSort:
		selected := connSortKey(m.connValue)
		if selected == m.connSort {
			m.connSortAsc = !m.connSortAsc
		} else {
			m.connSort = selected
			m.connSortAsc = selected == connSortHost || selected == connSortProcess ||
				selected == connSortNetwork || selected == connSortChain || selected == connSortRule
		}
		m.connIndex = 0
		m.connMenu = connMenuNone
	case connMenuGroup:
		m.connGroup = connGroupKind(m.connValue)
		m.connIndex = 0
		m.connMenu = connMenuNone
	}
}

func (m *Model) handleConnectionDetailKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "ctrl+d", "q", "Q":
		return m, tea.Quit
	case "esc", "enter":
		m.connDetail = nil
	case "h":
		if m.connDetail.Metadata.Host != "" {
			m.notice = "copied host (OSC52): " + m.connDetail.Metadata.Host
			m.noticeAt = time.Now()
			return m, copyToClipboardCmd(m.connDetail.Metadata.Host)
		}
		m.err = "connection has no host"
	case "d":
		_, destination := connEndpoints(*m.connDetail)
		if destination != "" && destination != ":" {
			m.notice = "copied destination (OSC52): " + destination
			m.noticeAt = time.Now()
			return m, copyToClipboardCmd(destination)
		}
		m.err = "connection has no destination address"
	}
	return m, nil
}
