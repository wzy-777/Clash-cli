package coreclient

import (
	"encoding/json"
	"time"

	"core"
)

type Event struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

const EventTypeLog = "log"

type LogEvent struct {
	LogLevel string `json:"LogLevel"`
	Payload  string `json:"Payload"`
	Time     time.Time
}

type GeoUpdateEvent struct {
	Type     string `json:"type"`
	Updating bool   `json:"updating"`
	Skipped  bool   `json:"skipped"`
	Error    string `json:"error"`
}

// RequestTraffic is one connection's running totals, reported after it opens.
type RequestTraffic struct {
	ID       string `json:"id"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

type DNSEvent struct {
	Domain    string    `json:"domain"`
	Type      string    `json:"type"`
	Initiator string    `json:"initiator"`
	Upstream  string    `json:"upstream"`
	Cached    bool      `json:"cached"`
	Answers   []string  `json:"answers"`
	Rcode     string    `json:"rcode"`
	Error     string    `json:"error"`
	Delay     int64     `json:"delay"`
	Time      time.Time `json:"time"`
}

func ParseEvents(data []byte) []Event {
	var envelope struct {
		Method    string  `json:"method"`
		Arguments []Event `json:"arguments"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil
	}
	return envelope.Arguments
}

func (e Event) Log() (LogEvent, bool) {
	if e.Type != "log" {
		return LogEvent{}, false
	}
	var event LogEvent
	if err := json.Unmarshal(e.Data, &event); err != nil {
		return LogEvent{}, false
	}
	event.Time = time.Now()
	return event, true
}

func (e Event) Delay() (core.Delay, bool) {
	if e.Type != "delay" {
		return core.Delay{}, false
	}
	var delay core.Delay
	if err := json.Unmarshal(e.Data, &delay); err != nil {
		return core.Delay{}, false
	}
	return delay, true
}

func (e Event) StringData() (string, bool) {
	if e.Type != "loaded" && e.Type != "dialerLoop" && e.Type != "crash" {
		return "", false
	}
	var value string
	if err := json.Unmarshal(e.Data, &value); err != nil {
		return "", false
	}
	return value, true
}

func (e Event) Request() (TrackerInfo, bool) {
	if e.Type != "request" {
		return TrackerInfo{}, false
	}
	var info TrackerInfo
	if err := json.Unmarshal(e.Data, &info); err != nil {
		return TrackerInfo{}, false
	}
	if info.Start.IsZero() {
		info.Start = time.Now()
	}
	return info, true
}

func (e Event) RequestTraffic() ([]RequestTraffic, bool) {
	if e.Type != "requestTraffic" {
		return nil, false
	}
	var traffic []RequestTraffic
	if err := json.Unmarshal(e.Data, &traffic); err != nil {
		return nil, false
	}
	return traffic, true
}

func (e Event) DNS() (DNSEvent, bool) {
	if e.Type != "dns" {
		return DNSEvent{}, false
	}
	var event DNSEvent
	if err := json.Unmarshal(e.Data, &event); err != nil {
		return DNSEvent{}, false
	}
	if event.Time.IsZero() {
		event.Time = time.Now()
	}
	return event, true
}

func (e Event) RouteChanged() (core.RouteState, bool) {
	if e.Type != "routeChanged" {
		return core.RouteState{}, false
	}
	var state core.RouteState
	if err := json.Unmarshal(e.Data, &state); err != nil {
		return core.RouteState{}, false
	}
	return state, true
}

func (e Event) GeoUpdate() (GeoUpdateEvent, bool) {
	if e.Type != "geoUpdate" {
		return GeoUpdateEvent{}, false
	}
	var event GeoUpdateEvent
	if err := json.Unmarshal(e.Data, &event); err != nil {
		return GeoUpdateEvent{}, false
	}
	return event, true
}
