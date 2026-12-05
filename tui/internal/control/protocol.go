package control

import (
	"encoding/json"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

const (
	ProtocolVersion = 1
	MaxFrameSize    = 64 << 20
	EventMethod     = "event"
)

const (
	MethodDaemonHello    = "daemon.hello"
	MethodDaemonPing     = "daemon.ping"
	MethodDaemonStatus   = "daemon.status"
	MethodDaemonShutdown = "daemon.shutdown"

	MethodAppState       = "app.state"
	MethodAppSubscribe   = "app.subscribe"
	MethodAppUnsubscribe = "app.unsubscribe"
	MethodAppStart       = "app.start"
	MethodAppStop        = "app.stop"
	MethodAppAutoUpdate  = "app.autoUpdateDue"

	MethodSettingsGet = "settings.get"
	MethodSettingsSet = "settings.set"

	MethodProfilesList                = "profiles.list"
	MethodProfilesImport              = "profiles.import"
	MethodProfilesActivate            = "profiles.activate"
	MethodProfilesUpdate              = "profiles.update"
	MethodProfilesMove                = "profiles.move"
	MethodProfilesDelete              = "profiles.delete"
	MethodProfilesValidate            = "profiles.validate"
	MethodProfilesReload              = "profiles.reload"
	MethodProfilesCreateCustom        = "profiles.createCustom"
	MethodProfilesDocument            = "profiles.document"
	MethodProfilesApplyDocument       = "profiles.applyDocument"
	MethodProfilesSource              = "profiles.source"
	MethodProfilesSourceApply         = "profiles.sourceApply"
	MethodProfilesOverrideDoc         = "profiles.overridesDocument"
	MethodProfilesOverrideApply       = "profiles.overridesApply"
	MethodProfilesOverrides           = "profiles.overrides"
	MethodProfilesOverrideSet         = "profiles.overrideSet"
	MethodProfilesOverrideUnset       = "profiles.overrideUnset"
	MethodProfilesProviderOptions     = "profiles.providerOptions"
	MethodProfilesProviderOptionSet   = "profiles.providerOptionSet"
	MethodProfilesProviderOptionUnset = "profiles.providerOptionUnset"
	MethodProfilesImportCustom        = "profiles.importCustom"
	MethodProfilesExtend              = "profiles.extend"
	MethodProfilesExtendSet           = "profiles.extendSet"
	MethodProfilesScriptSet           = "profiles.scriptSet"
	MethodProfilesMatchTarget         = "profiles.matchTarget"
	MethodProfilesRuleDisabled        = "profiles.ruleDisabled"
	MethodProfilesPreview             = "profiles.preview"
	MethodProfilesDialers             = "profiles.dialers"
	MethodProfilesDialerSet           = "profiles.dialerSet"
	MethodProfilesDialerUnset         = "profiles.dialerUnset"

	MethodRulesList   = "rules.list"
	MethodRulesAdded  = "rules.added"
	MethodRulesAdd    = "rules.add"
	MethodRulesUpdate = "rules.update"
	MethodRulesDelete = "rules.delete"
	MethodRulesMove   = "rules.move"
	MethodLogsRecent  = "logs.recent"

	MethodWebDAVBackupDue = "webdav.backupDue"
	MethodWebDAVBackup    = "webdav.backup"
	MethodWebDAVSettings  = "webdav.settings"
	MethodWebDAVConfigure = "webdav.configure"
	MethodWebDAVCheck     = "webdav.check"
	MethodBackupCreate    = "backup.create"
	MethodBackupRestore   = "backup.restore"

	MethodProxyList      = "proxy.list"
	MethodProxySelect    = "proxy.select"
	MethodProxyTestDelay = "proxy.testDelay"
	MethodProxyAddLocal  = "proxy.addLocal"

	MethodConnectionsList     = "connections.list"
	MethodConnectionsClose    = "connections.close"
	MethodConnectionsCloseAll = "connections.closeAll"

	MethodTrafficCurrent = "traffic.current"
	MethodTrafficTotal   = "traffic.total"
	MethodTrafficReset   = "traffic.reset"

	MethodCoreMemory    = "core.memory"
	MethodCoreGC        = "core.gc"
	MethodDNSClearCache = "dns.clearCache"
	MethodNetworkChange = "network.changed"

	MethodRouteWatch = "route.watch"
	MethodRouteCheck = "route.check"

	MethodProbeOutboundIP = "probe.outboundIp"
	MethodProbeServices   = "probe.services"

	MethodProvidersList     = "providers.list"
	MethodProvidersUpdate   = "providers.update"
	MethodProvidersSideload = "providers.sideload"
	MethodProvidersPreview  = "providers.preview"

	MethodRuleProvidersList    = "ruleProviders.list"
	MethodRuleProvidersAdd     = "ruleProviders.add"
	MethodRuleProvidersUpdate  = "ruleProviders.update"
	MethodRuleProvidersDelete  = "ruleProviders.delete"
	MethodRuleProvidersMove    = "ruleProviders.move"
	MethodRuleProvidersSync    = "ruleProviders.sync"
	MethodRuleProvidersPreview = "ruleProviders.preview"

	MethodGeoUpdate = "geo.update"

	MethodScriptsList   = "scripts.list"
	MethodScriptsAdd    = "scripts.add"
	MethodScriptsUpdate = "scripts.update"
	MethodScriptsFetch  = "scripts.fetch"
	MethodScriptsDelete = "scripts.delete"

	MethodProfilesImportLink = "profiles.importLink"
	MethodProfilesAddLink    = "profiles.addLink"
	MethodProxyLinks         = "proxy.links"
)

type HelloResult struct {
	ProtocolVersion int      `json:"protocol_version"`
	Methods         []string `json:"methods"`
}

type Request struct {
	ID        string          `json:"id"`
	Method    string          `json:"method"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type Response struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
	File   string          `json:"file,omitempty"`
}

type EventBatch struct {
	Method    string             `json:"method"`
	Arguments []coreclient.Event `json:"arguments"`
}

type SubscribeResult struct {
	Subscribed bool `json:"subscribed"`
}
