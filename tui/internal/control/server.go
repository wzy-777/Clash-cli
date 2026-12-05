package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"core"

	"github.com/wzy-777/Clash-cli/tui/internal/app"
	"github.com/wzy-777/Clash-cli/tui/internal/catalog"
	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

const (
	maxInflightRequests = 8
	subscriberQueueSize = 256
	writerExitTimeout   = time.Second
	writeTimeout        = 10 * time.Second
)

type methodFunc func(*connState, Backend, json.RawMessage) (any, error)

type Server struct {
	backend Backend
	methods map[string]methodFunc

	mu        sync.RWMutex
	conns     map[*connState]struct{}
	shutdown  func()
	handlerMu sync.Mutex
	handlers  sync.WaitGroup
	draining  bool
}

func NewServer(backend Backend) *Server {
	server := &Server{backend: backend, conns: map[*connState]struct{}{}}
	server.methods = map[string]methodFunc{
		MethodDaemonHello:                 server.daemonHello,
		MethodDaemonPing:                  backendMethod(daemonPing),
		MethodDaemonStatus:                backendMethod(daemonStatus),
		MethodDaemonShutdown:              daemonShutdown,
		MethodAppState:                    backendMethod(appState),
		MethodAppSubscribe:                appSubscribe,
		MethodAppUnsubscribe:              appUnsubscribe,
		MethodAppStart:                    backendMethod(appStart),
		MethodAppStop:                     backendMethod(appStop),
		MethodAppAutoUpdate:               backendMethod(appAutoUpdateDue),
		MethodSettingsGet:                 backendMethod(settingsGet),
		MethodSettingsSet:                 backendMethod(settingsSet),
		MethodProfilesList:                backendMethod(profilesList),
		MethodProfilesImport:              backendMethod(profilesImport),
		MethodProfilesActivate:            backendMethod(profilesActivate),
		MethodProfilesUpdate:              backendMethod(profilesUpdate),
		MethodProfilesMove:                backendMethod(profilesMove),
		MethodProfilesDelete:              backendMethod(profilesDelete),
		MethodProfilesValidate:            backendMethod(profilesValidate),
		MethodProfilesReload:              backendMethod(profilesReload),
		MethodProfilesCreateCustom:        backendMethod(profilesCreateCustom),
		MethodProfilesDocument:            backendMethod(profilesDocument),
		MethodProfilesApplyDocument:       backendMethod(profilesApplyDocument),
		MethodProfilesSource:              backendMethod(profilesSource),
		MethodProfilesSourceApply:         backendMethod(profilesSourceApply),
		MethodProfilesOverrideDoc:         backendMethod(profilesOverrideDocument),
		MethodProfilesOverrideApply:       backendMethod(profilesOverrideApply),
		MethodProfilesOverrides:           backendMethod(profilesOverrides),
		MethodProfilesOverrideSet:         backendMethod(profilesOverrideSet),
		MethodProfilesOverrideUnset:       backendMethod(profilesOverrideUnset),
		MethodProfilesProviderOptions:     backendMethod(profilesProviderOptions),
		MethodProfilesProviderOptionSet:   backendMethod(profilesProviderOptionSet),
		MethodProfilesProviderOptionUnset: backendMethod(profilesProviderOptionUnset),
		MethodProfilesImportCustom:        backendMethod(profilesImportCustom),
		MethodProfilesExtend:              backendMethod(profilesExtend),
		MethodProfilesExtendSet:           backendMethod(profilesExtendSet),
		MethodProfilesScriptSet:           backendMethod(profilesScriptSet),
		MethodProfilesMatchTarget:         backendMethod(profilesMatchTarget),
		MethodProfilesRuleDisabled:        backendMethod(profilesRuleDisabled),
		MethodProfilesPreview:             backendMethod(profilesPreview),
		MethodProfilesDialers:             backendMethod(profilesDialers),
		MethodProfilesDialerSet:           backendMethod(profilesDialerSet),
		MethodProfilesDialerUnset:         backendMethod(profilesDialerUnset),
		MethodRulesList:                   backendMethod(rulesList),
		MethodRulesAdded:                  backendMethod(rulesAdded),
		MethodRulesAdd:                    backendMethod(rulesAdd),
		MethodRulesUpdate:                 backendMethod(rulesUpdate),
		MethodRulesDelete:                 backendMethod(rulesDelete),
		MethodRulesMove:                   backendMethod(rulesMove),
		MethodLogsRecent:                  backendMethod(logsRecent),
		MethodWebDAVBackupDue:             backendMethod(webDAVBackupDue),
		MethodWebDAVBackup:                backendMethod(webDAVBackup),
		MethodWebDAVSettings:              backendMethod(webDAVSettings),
		MethodWebDAVConfigure:             backendMethod(webDAVConfigure),
		MethodWebDAVCheck:                 backendMethod(webDAVCheck),
		MethodBackupCreate:                backendMethod(backupCreate),
		MethodBackupRestore:               backendMethod(backupRestore),
		MethodProxyList:                   backendMethod(proxyList),
		MethodProxySelect:                 backendMethod(proxySelect),
		MethodProxyTestDelay:              backendMethod(proxyTestDelay),
		MethodProxyAddLocal:               backendMethod(proxyAddLocal),
		MethodTrafficCurrent:              backendMethod(trafficCurrent),
		MethodTrafficTotal:                backendMethod(trafficTotal),
		MethodTrafficReset:                backendMethod(trafficReset),
		MethodNetworkChange:               backendMethod(networkChange),
		MethodRouteWatch:                  backendMethod(routeWatch),
		MethodRouteCheck:                  backendMethod(routeCheck),
		MethodConnectionsList:             backendMethod(connectionsList),
		MethodConnectionsClose:            backendMethod(connectionsClose),
		MethodConnectionsCloseAll:         backendMethod(connectionsCloseAll),
		MethodCoreMemory:                  backendMethod(coreMemory),
		MethodCoreGC:                      backendMethod(coreGC),
		MethodDNSClearCache:               backendMethod(dnsClearCache),
		MethodProbeOutboundIP:             backendMethod(probeOutboundIP),
		MethodProbeServices:               backendMethod(probeServices),
		MethodProvidersList:               backendMethod(providersList),
		MethodProvidersUpdate:             backendMethod(providersUpdate),
		MethodProvidersSideload:           backendMethod(providersSideload),
		MethodProvidersPreview:            backendMethod(providersPreview),
		MethodRuleProvidersList:           backendMethod(ruleProvidersList),
		MethodRuleProvidersAdd:            backendMethod(ruleProvidersAdd),
		MethodRuleProvidersUpdate:         backendMethod(ruleProvidersUpdate),
		MethodRuleProvidersDelete:         backendMethod(ruleProvidersDelete),
		MethodRuleProvidersMove:           backendMethod(ruleProvidersMove),
		MethodRuleProvidersSync:           backendMethod(ruleProvidersSync),
		MethodRuleProvidersPreview:        backendMethod(ruleProvidersPreview),
		MethodGeoUpdate:                   backendMethod(geoUpdate),
		MethodScriptsList:                 backendMethod(scriptsList),
		MethodScriptsAdd:                  backendMethod(scriptsAdd),
		MethodScriptsUpdate:               backendMethod(scriptsUpdate),
		MethodScriptsFetch:                backendMethod(scriptsFetch),
		MethodScriptsDelete:               backendMethod(scriptsDelete),
		MethodProfilesImportLink:          backendMethod(profilesImportLink),
		MethodProfilesAddLink:             backendMethod(profilesAddLink),
		MethodProxyLinks:                  backendMethod(proxyLinks),
	}
	return server
}

func backendMethod(handler func(Backend, json.RawMessage) (any, error)) methodFunc {
	return func(_ *connState, backend Backend, raw json.RawMessage) (any, error) {
		return handler(backend, raw)
	}
}

func appSubscribe(state *connState, _ Backend, _ json.RawMessage) (any, error) {
	state.subscribed.Store(true)
	return SubscribeResult{Subscribed: true}, nil
}

func daemonShutdown(state *connState, _ Backend, _ json.RawMessage) (any, error) {
	state.server.requestShutdown()
	return struct {
		ShuttingDown bool `json:"shutting_down"`
	}{ShuttingDown: true}, nil
}

func (s *Server) SetShutdown(handler func()) {
	s.mu.Lock()
	s.shutdown = handler
	s.mu.Unlock()
}

func (s *Server) requestShutdown() {
	s.mu.RLock()
	handler := s.shutdown
	s.mu.RUnlock()
	if handler != nil {
		go handler()
	}
}

func appUnsubscribe(state *connState, _ Backend, _ json.RawMessage) (any, error) {
	state.subscribed.Store(false)
	state.drainEvents()
	return nil, nil
}

// Broadcast fans an event out to every subscribed connection. Delivery is
// best-effort: a subscriber that cannot keep up loses events instead of
// blocking the caller or its own request loop.
func (s *Server) Broadcast(event coreclient.Event) {
	s.mu.RLock()
	states := make([]*connState, 0, len(s.conns))
	for state := range s.conns {
		states = append(states, state)
	}
	s.mu.RUnlock()
	for _, state := range states {
		state.deliver(event)
	}
}

func (s *Server) track(state *connState, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.conns[state] = struct{}{}
		return
	}
	delete(s.conns, state)
}

func (s *Server) ServeConn(conn io.ReadWriteCloser) error {
	state := newConnState(s, conn)
	s.track(state, true)
	defer func() {
		s.track(state, false)
		state.shutdown()
	}()
	for {
		payload, err := ReadFrame(conn)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) {
				return nil
			}
			return err
		}
		var request Request
		if err := json.Unmarshal(payload, &request); err != nil {
			return fmt.Errorf("control: decode request: %w", err)
		}
		if request.Method == "" {
			state.respond(Response{ID: request.ID, Error: Errorf(CodeInvalidRequest, "missing method")})
			continue
		}
		select {
		case state.slots <- struct{}{}:
			s.handlerMu.Lock()
			if s.draining {
				s.handlerMu.Unlock()
				<-state.slots
				state.respond(Response{ID: request.ID, Error: Errorf(CodeBusy, "server is shutting down")})
				continue
			}
			s.handlers.Add(1)
			s.handlerMu.Unlock()
			go func(request Request) {
				defer s.handlers.Done()
				defer func() { <-state.slots }()
				state.handle(request)
			}(request)
		default:
			state.respond(Response{ID: request.ID, Error: Errorf(CodeBusy, "too many in-flight requests")})
		}
	}
}

func (s *Server) Resume() {
	s.handlerMu.Lock()
	s.draining = false
	s.handlerMu.Unlock()
}

func (s *Server) Wait() {
	s.handlerMu.Lock()
	s.draining = true
	s.handlerMu.Unlock()
	s.handlers.Wait()
}

func newConnState(server *Server, conn io.ReadWriteCloser) *connState {
	state := &connState{
		server:     server,
		conn:       conn,
		slots:      make(chan struct{}, maxInflightRequests),
		events:     make(chan coreclient.Event, subscriberQueueSize),
		done:       make(chan struct{}),
		writerDone: make(chan struct{}),
	}
	go state.writeEvents()
	return state
}

type connState struct {
	server  *Server
	conn    io.ReadWriteCloser
	slots   chan struct{}
	writeMu sync.Mutex

	subscribed atomic.Bool
	events     chan coreclient.Event
	done       chan struct{}
	writerDone chan struct{}
	closeOnce  sync.Once
}

func (c *connState) deliver(event coreclient.Event) {
	if !c.subscribed.Load() {
		return
	}
	select {
	case c.events <- event:
	default:
	}
}

func (c *connState) drainEvents() {
	for {
		select {
		case <-c.events:
		default:
			return
		}
	}
}

func (c *connState) writeEvents() {
	defer close(c.writerDone)
	for {
		select {
		case <-c.done:
			return
		case event := <-c.events:
			if !c.subscribed.Load() {
				continue
			}
			payload, err := json.Marshal(EventBatch{Method: EventMethod, Arguments: []coreclient.Event{event}})
			if err != nil {
				continue
			}
			c.writeMu.Lock()
			if !c.subscribed.Load() {
				c.writeMu.Unlock()
				continue
			}
			clearDeadline := setWriteDeadline(c.conn)
			err = WriteFrame(c.conn, payload)
			clearDeadline()
			c.writeMu.Unlock()
			if err != nil {
				_ = c.conn.Close()
				return
			}
		}
	}
}

func (c *connState) shutdown() {
	c.closeOnce.Do(func() { close(c.done) })
	_ = c.conn.Close()
	select {
	case <-c.writerDone:
	case <-time.After(writerExitTimeout):
	}
}

func (c *connState) handle(request Request) {
	defer func() {
		if recovered := recover(); recovered != nil {
			c.respond(Response{
				ID:    request.ID,
				Error: Errorf(CodeInternal, "internal panic: %v", recovered),
			})
		}
	}()
	handler, ok := c.server.methods[request.Method]
	if !ok {
		c.respond(Response{
			ID:    request.ID,
			Error: Errorf(CodeNotImplemented, "unknown method: %s", request.Method),
		})
		return
	}
	result, err := handler(c, c.server.backend, request.Arguments)
	if err != nil {
		c.respond(Response{ID: request.ID, Error: asError(err)})
		return
	}
	data, err := json.Marshal(result)
	if err != nil {
		c.respond(Response{ID: request.ID, Error: Errorf(CodeInternal, "encode result: %v", err)})
		return
	}
	c.respond(Response{ID: request.ID, Result: data})
}

func (c *connState) respond(response Response) {
	data, err := json.Marshal(response)
	if err != nil {
		return
	}
	if len(data) > MaxFrameSize {
		fallback, marshalErr := json.Marshal(Response{
			ID:    response.ID,
			Error: Errorf(CodeInternal, "response exceeds %d bytes", MaxFrameSize),
		})
		if marshalErr != nil {
			return
		}
		data = fallback
	}
	c.writeMu.Lock()
	clearDeadline := setWriteDeadline(c.conn)
	err = WriteFrame(c.conn, data)
	clearDeadline()
	c.writeMu.Unlock()
	if err != nil {
		_ = c.conn.Close()
	}
}

func setWriteDeadline(conn io.ReadWriteCloser) func() {
	deadline, ok := conn.(interface{ SetWriteDeadline(time.Time) error })
	if !ok {
		return func() {}
	}
	_ = deadline.SetWriteDeadline(time.Now().Add(writeTimeout))
	return func() { _ = deadline.SetWriteDeadline(time.Time{}) }
}

func decodeArguments(raw json.RawMessage, target any) error {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return &Error{Code: CodeInvalidRequest, Message: err.Error()}
	}
	return nil
}

type statusResult struct {
	State app.Status `json:"state"`
}

type settingsResult struct {
	Settings app.Settings `json:"settings"`
}

type profilesResult struct {
	Profiles []app.Profile `json:"profiles"`
	Active   string        `json:"active"`
}

type profileResult struct {
	Profile app.Profile `json:"profile"`
}

type providerResult struct {
	Provider catalog.RuleProvider `json:"provider"`
}

type selectResult struct {
	Changed bool       `json:"changed"`
	Message string     `json:"message"`
	State   app.Status `json:"state"`
}

func daemonPing(Backend, json.RawMessage) (any, error) {
	return struct {
		Pong bool `json:"pong"`
	}{Pong: true}, nil
}

func (s *Server) daemonHello(_ *connState, _ Backend, _ json.RawMessage) (any, error) {
	methods := make([]string, 0, len(s.methods))
	for name := range s.methods {
		methods = append(methods, name)
	}
	sort.Strings(methods)
	return HelloResult{ProtocolVersion: ProtocolVersion, Methods: methods}, nil
}

func daemonStatus(backend Backend, _ json.RawMessage) (any, error) {
	return backend.Status(), nil
}

func appState(backend Backend, _ json.RawMessage) (any, error) {
	return backend.Status(), nil
}

func appStart(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.Start(); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func appAutoUpdateDue(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Now time.Time `json:"now"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if args.Now.IsZero() {
		args.Now = time.Now()
	}
	profiles := backend.DueProfiles(args.Now)
	if profiles == nil {
		profiles = []app.Profile{}
	}
	return struct {
		Profiles []app.Profile `json:"profiles"`
	}{Profiles: profiles}, nil
}

func appStop(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.Stop(); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func settingsGet(backend Backend, _ json.RawMessage) (any, error) {
	return backend.GetSettings(), nil
}

func settingsSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	updated, err := backend.ModifySetting(args.Key, args.Value)
	if err != nil {
		return nil, err
	}
	return settingsResult{Settings: updated}, nil
}

func profilesList(backend Backend, _ json.RawMessage) (any, error) {
	profiles, err := backend.ListProfiles()
	if err != nil {
		return nil, err
	}
	if profiles == nil {
		profiles = []app.Profile{}
	}
	return profilesResult{Profiles: profiles, Active: backend.GetSettings().ActiveProfile}, nil
}

func profilesImport(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Source string `json:"source"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	profile, err := backend.ImportProfile(args.Source)
	if err != nil {
		return nil, err
	}
	return profileResult{Profile: profile}, nil
}

func profilesActivate(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	if err := backend.Activate(name); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesUpdate(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	profile, err := backend.UpdateProfile(name)
	if err != nil {
		return nil, err
	}
	return profileResult{Profile: profile}, nil
}

func profilesMove(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.MoveProfile(args.From, args.To); err != nil {
		return nil, err
	}
	return profilesList(backend, nil)
}

func profilesDelete(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
		Yes  bool   `json:"yes"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if !args.Yes {
		return nil, Errorf(CodeConfirmationRequired, "deleting a profile requires yes")
	}
	if err := backend.DeleteProfile(args.Name); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesValidate(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	if err := backend.ValidateProfile(name); err != nil {
		return nil, err
	}
	return nil, nil
}

func profilesReload(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.Reload(); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesCreateCustom(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Label string `json:"label"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	profile, err := backend.CreateCustomProfile(args.Label)
	if err != nil {
		return nil, err
	}
	return profileResult{Profile: profile}, nil
}

func profilesDocument(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	document, err := backend.CustomProfileDocument(name)
	if err != nil {
		return nil, err
	}
	return struct {
		Document string `json:"document"`
	}{Document: string(document)}, nil
}

func profilesApplyDocument(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string `json:"name"`
		Document string `json:"document"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.ApplyCustomProfileDocument(args.Name, []byte(args.Document)); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesSource(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	document, err := backend.ProfileSource(name)
	if err != nil {
		return nil, err
	}
	return struct {
		Document string `json:"document"`
	}{Document: string(document)}, nil
}

func profilesSourceApply(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string `json:"name"`
		Document string `json:"document"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.ApplyProfileSource(args.Name, []byte(args.Document)); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesOverrideDocument(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name    string `json:"name"`
		Section string `json:"section"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	document, err := backend.OverrideDocument(args.Name, args.Section)
	if err != nil {
		return nil, err
	}
	return struct {
		Document string `json:"document"`
	}{Document: string(document)}, nil
}

func profilesOverrideApply(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string `json:"name"`
		Section  string `json:"section"`
		Document string `json:"document"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.ApplyOverrideDocument(args.Name, args.Section, []byte(args.Document)); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesOverrides(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.ProfileOverrides(name)
}

func profilesOverrideSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name    string          `json:"name"`
		Section string          `json:"section"`
		Key     string          `json:"key"`
		Value   json.RawMessage `json:"value"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	value, err := decodeValue(args.Value)
	if err != nil {
		return nil, err
	}
	if err := backend.SetProfileOverride(args.Name, args.Section, args.Key, value); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesOverrideUnset(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name    string `json:"name"`
		Section string `json:"section"`
		Key     string `json:"key"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.UnsetProfileOverride(args.Name, args.Section, args.Key); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesProviderOptions(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.ProfileProviderOptions(name)
}

func profilesProviderOptionSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string          `json:"name"`
		Provider string          `json:"provider"`
		Field    string          `json:"field"`
		Value    json.RawMessage `json:"value"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	value, err := decodeValue(args.Value)
	if err != nil {
		return nil, err
	}
	if err := backend.SetProfileProviderOption(args.Name, args.Provider, args.Field, value); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesProviderOptionUnset(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string `json:"name"`
		Provider string `json:"provider"`
		Field    string `json:"field"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.UnsetProfileProviderOption(args.Name, args.Provider, args.Field); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesImportCustom(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Source  string `json:"source"`
		Label   string `json:"label"`
		Replace bool   `json:"replace"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	result, err := backend.ImportCustomProfile(args.Source, args.Label, args.Replace)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func profilesExtend(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.ProfileExtension(name)
}

func profilesExtendSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name       string `json:"name"`
		ExtendType string `json:"extend_type"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SetProfileExtend(args.Name, args.ExtendType); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesMatchTarget(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name   string `json:"name"`
		Target string `json:"target"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SetProfileMatchTarget(args.Name, args.Target); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesScriptSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name   string `json:"name"`
		Script string `json:"script"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SetProfileScript(args.Name, args.Script); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func scriptsList(backend Backend, _ json.RawMessage) (any, error) {
	scripts, err := backend.Scripts()
	if err != nil {
		return nil, err
	}
	if scripts == nil {
		scripts = []catalog.Script{}
	}
	return scripts, nil
}

func scriptsAdd(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Label   string `json:"label"`
		Content string `json:"content"`
		URL     string `json:"url"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.AddScript(app.ScriptRequest{Label: args.Label, Content: args.Content, URL: args.URL})
}

func scriptsUpdate(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name    string `json:"name"`
		Label   string `json:"label"`
		Content string `json:"content"`
		URL     string `json:"url"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.UpdateScript(args.Name, app.ScriptRequest{Label: args.Label, Content: args.Content, URL: args.URL})
}

func scriptsFetch(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.FetchScript(name)
}

func scriptsDelete(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
		Yes  bool   `json:"yes"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if !args.Yes {
		return nil, Errorf(CodeConfirmationRequired, "deleting a script requires yes")
	}
	if err := backend.DeleteScript(args.Name); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesRuleDisabled(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name     string `json:"name"`
		RuleID   string `json:"rule_id"`
		Disabled bool   `json:"disabled"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SetProfileRuleDisabled(args.Name, args.RuleID, args.Disabled); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesPreview(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.PreviewProfileRuntime(name)
}

func profilesDialers(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.ProfileDialers(name)
}

func profilesDialerSet(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name   string `json:"name"`
		Proxy  string `json:"proxy"`
		Target string `json:"target"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SetProfileDialer(args.Name, args.Proxy, args.Target); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func profilesDialerUnset(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name  string `json:"name"`
		Proxy string `json:"proxy"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.UnsetProfileDialer(args.Name, args.Proxy); err != nil {
		return nil, err
	}
	return statusResult{State: backend.Status()}, nil
}

func rulesList(backend Backend, _ json.RawMessage) (any, error) {
	rules, err := backend.Rules()
	if err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []app.Rule{}
	}
	return rules, nil
}

func rulesAdded(backend Backend, _ json.RawMessage) (any, error) {
	rules, err := backend.AddedRules()
	if err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []catalog.Rule{}
	}
	return rules, nil
}

func rulesAdd(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Raw string `json:"raw"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.AddAddedRule(args.Raw)
}

func rulesUpdate(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		ID  string `json:"id"`
		Raw string `json:"raw"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.UpdateAddedRule(args.ID, args.Raw); err != nil {
		return nil, err
	}
	return rulesAdded(backend, nil)
}

func rulesDelete(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		ID  string `json:"id"`
		Yes bool   `json:"yes"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if !args.Yes {
		return nil, Errorf(CodeConfirmationRequired, "deleting an added rule requires yes")
	}
	if err := backend.DeleteAddedRule(args.ID); err != nil {
		return nil, err
	}
	return rulesAdded(backend, nil)
}

func rulesMove(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.MoveAddedRule(args.From, args.To); err != nil {
		return nil, err
	}
	return rulesAdded(backend, nil)
}

func logsRecent(backend Backend, _ json.RawMessage) (any, error) {
	logs := backend.RecentLogs()
	if logs == nil {
		logs = []coreclient.Event{}
	}
	return logs, nil
}

func webDAVBackupDue(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Now time.Time `json:"now"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if args.Now.IsZero() {
		args.Now = time.Now()
	}
	return struct {
		Due bool `json:"due"`
	}{Due: backend.WebDAVBackupDue(args.Now)}, nil
}

func webDAVBackup(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		ArchivePath string `json:"archive_path"`
		Remote      string `json:"remote"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return backend.WebDAVBackup(ctx, args.ArchivePath, args.Remote)
}

func webDAVSettings(backend Backend, _ json.RawMessage) (any, error) {
	return backend.WebDAVSettings()
}

func webDAVConfigure(backend Backend, raw json.RawMessage) (any, error) {
	var settings app.WebDAVSettings
	if err := decodeArguments(raw, &settings); err != nil {
		return nil, err
	}
	if err := backend.SaveWebDAVSettings(settings); err != nil {
		return nil, err
	}
	return backend.WebDAVSettings()
}

func webDAVCheck(backend Backend, _ json.RawMessage) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := backend.CheckWebDAV(ctx); err != nil {
		return nil, err
	}
	return nil, nil
}

func backupCreate(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Path) == "" {
		return nil, Errorf(CodeInvalidRequest, "backup path is required")
	}
	return backend.CreateBackup(args.Path)
}

func backupRestore(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Path         string `json:"path"`
		Yes          bool   `json:"yes"`
		ProfilesOnly bool   `json:"profiles_only"`
		Strategy     string `json:"strategy"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if !args.Yes {
		return nil, Errorf(CodeConfirmationRequired, "restoring a backup requires yes")
	}
	options := app.RestoreOptions{ProfilesOnly: args.ProfilesOnly}
	if args.Strategy != "" {
		strategy, err := app.ParseRestoreStrategy(args.Strategy)
		if err != nil {
			return nil, Errorf(CodeInvalidRequest, "%v", err)
		}
		options.Strategy = strategy
	}
	return backend.RestoreBackupWithOptions(args.Path, options)
}

func proxyList(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.EnsureInspection(); err != nil {
		return nil, err
	}
	return backend.Proxies()
}

func proxySelect(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Group string `json:"group"`
		Proxy string `json:"proxy"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	result, err := backend.Select(args.Group, args.Proxy)
	if err != nil {
		return nil, err
	}
	return selectResult{Changed: result.Changed, Message: result.Message, State: backend.Status()}, nil
}

func proxyTestDelay(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.TestDelay(args.Name, args.URL)
}

func proxyAddLocal(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	return backend.AddProxyToLocal(name)
}

func trafficCurrent(backend Backend, _ json.RawMessage) (any, error) {
	return backend.Traffic()
}

func trafficTotal(backend Backend, _ json.RawMessage) (any, error) {
	return backend.TotalTraffic()
}

func trafficReset(backend Backend, _ json.RawMessage) (any, error) {
	return nil, backend.ResetTraffic()
}

func networkChange(backend Backend, _ json.RawMessage) (any, error) {
	return nil, backend.NetworkChanged()
}

func routeWatch(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Watch bool `json:"watch"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.WatchRoute(args.Watch)
}

func routeCheck(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Routes [][]core.RouteHit `json:"routes"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	return backend.CheckRoutes(args.Routes)
}

func connectionsList(backend Backend, _ json.RawMessage) (any, error) {
	return backend.Connections()
}

func connectionsClose(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.CloseConnection(args.ID); err != nil {
		return nil, err
	}
	return nil, nil
}

func connectionsCloseAll(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.CloseAllConnections(); err != nil {
		return nil, err
	}
	return nil, nil
}

func coreMemory(backend Backend, _ json.RawMessage) (any, error) {
	return backend.Memory()
}

func coreGC(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.GC(); err != nil {
		return nil, err
	}
	return nil, nil
}

func dnsClearCache(backend Backend, _ json.RawMessage) (any, error) {
	if err := backend.ClearDNSCache(); err != nil {
		return nil, err
	}
	return nil, nil
}

func probeOutboundIP(backend Backend, raw json.RawMessage) (any, error) {
	var params core.OutboundIpParams
	if err := decodeArguments(raw, &params); err != nil {
		return nil, err
	}
	if err := backend.EnsureInspection(); err != nil {
		return nil, err
	}
	return backend.OutboundIP(params.ProxyName, params.Urls, params.Timeout)
}

func probeServices(backend Backend, raw json.RawMessage) (any, error) {
	var params core.ServiceCheckParams
	if err := decodeArguments(raw, &params); err != nil {
		return nil, err
	}
	if err := backend.EnsureInspection(); err != nil {
		return nil, err
	}
	return backend.ServiceCheck(params.ProxyName, params.Names, params.Timeout)
}

func providersList(backend Backend, _ json.RawMessage) (any, error) {
	providers, err := backend.Providers()
	if err != nil {
		return nil, err
	}
	if providers == nil {
		providers = []core.ExternalProvider{}
	}
	return providers, nil
}

func providersUpdate(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	if err := backend.UpdateProvider(name); err != nil {
		return nil, err
	}
	return nil, nil
}

func providersSideload(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.SideLoadProvider(args.Name, []byte(args.Data)); err != nil {
		return nil, err
	}
	return nil, nil
}

func providersPreview(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	document, err := backend.PreviewProvider(name)
	if err != nil {
		return nil, err
	}
	return struct {
		Document string `json:"document"`
	}{Document: document}, nil
}

func ruleProvidersList(backend Backend, _ json.RawMessage) (any, error) {
	providers, err := backend.RuleProviders()
	if err != nil {
		return nil, err
	}
	if providers == nil {
		providers = []catalog.RuleProvider{}
	}
	return providers, nil
}

func ruleProvidersAdd(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Label    string `json:"label"`
		URL      string `json:"url"`
		Behavior string `json:"behavior"`
		Format   string `json:"format"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	provider, err := backend.AddRuleProvider(args.Label, args.URL, args.Behavior, args.Format)
	if err != nil {
		return nil, err
	}
	return providerResult{Provider: provider}, nil
}

func ruleProvidersUpdate(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Reference string `json:"reference"`
		Label     string `json:"label"`
		URL       string `json:"url"`
		Behavior  string `json:"behavior"`
		Format    string `json:"format"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	provider, err := backend.UpdateRuleProvider(args.Reference, args.Label, args.URL, args.Behavior, args.Format)
	if err != nil {
		return nil, err
	}
	return providerResult{Provider: provider}, nil
}

func ruleProvidersDelete(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	if err := backend.DeleteRuleProvider(name); err != nil {
		return nil, err
	}
	return nil, nil
}

func ruleProvidersMove(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name  string `json:"name"`
		Delta int    `json:"delta"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.MoveRuleProvider(args.Name, args.Delta); err != nil {
		return nil, err
	}
	return nil, nil
}

func ruleProvidersSync(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	provider, err := backend.SyncRuleProvider(name)
	if err != nil {
		return nil, err
	}
	return providerResult{Provider: provider}, nil
}

func ruleProvidersPreview(backend Backend, raw json.RawMessage) (any, error) {
	name, err := decodeName(raw)
	if err != nil {
		return nil, err
	}
	document, err := backend.PreviewRuleProvider(name)
	if err != nil {
		return nil, err
	}
	return struct {
		Document string `json:"document"`
	}{Document: document}, nil
}

func geoUpdate(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Type string `json:"type"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if err := backend.UpdateGeo(args.Type); err != nil {
		return nil, err
	}
	return nil, nil
}

func profilesImportLink(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Source string `json:"source"`
		Label  string `json:"label"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	profile, err := backend.ImportShareLinks(args.Source, args.Label)
	if err != nil {
		return nil, err
	}
	return profileResult{Profile: profile}, nil
}

func profilesAddLink(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Name   string `json:"name"`
		Source string `json:"source"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	profile, err := backend.AddShareLinksToProfile(args.Name, args.Source)
	if err != nil {
		return nil, err
	}
	return profileResult{Profile: profile}, nil
}

func proxyLinks(backend Backend, raw json.RawMessage) (any, error) {
	var args struct {
		Names []string `json:"names"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	links, err := backend.ProxyShareLinks(args.Names)
	if err != nil {
		return nil, err
	}
	if links == nil {
		links = []string{}
	}
	return links, nil
}

func decodeName(raw json.RawMessage) (string, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return "", err
	}
	return args.Name, nil
}

func decodeValue(raw json.RawMessage) (any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, &Error{Code: CodeInvalidRequest, Message: err.Error()}
	}
	return normalizeDecodedValue(value), nil
}

func normalizeDecodedValue(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return int(integer)
		}
		if decimal, err := typed.Float64(); err == nil {
			return decimal
		}
		return typed.String()
	case []any:
		for index := range typed {
			typed[index] = normalizeDecodedValue(typed[index])
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeDecodedValue(item)
		}
		return typed
	default:
		return value
	}
}
