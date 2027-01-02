package mcp

import (
	"github.com/Domktorymysli/vclu/pkg/config"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	lua "github.com/yuin/gopher-lua"
)

// SetMediaResolver gives drafts the media library, so "media:<name>" resolves as in production.
func (se *SandboxEngine) SetMediaResolver(r vclulua.MediaResolver) {
	se.media = r
}

// registerRuntime registers the production __go_* functions without side effects; time is the
// scenario's clock. Side effects are in registerBlockedStubs, the rest in sandboxExcluded.
func (run *sandboxRun) registerRuntime(L *lua.LState) {
	vclulua.RegisterStateChangeID(L)

	media := run.se.media
	if media == nil {
		media = func(string) (string, bool) { return "", false }
	}
	vclulua.RegisterMediaURL(L, media)

	// production reads the wall clock here; in the sandbox that is the scenario's
	L.SetGlobal("__go_cloud_now_ms", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(run.clock.now.UnixMilli()))
		return 1
	}))

	L.SetGlobal("__go_callback_seq", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LNumber(run.callbacks))
		return 1
	}))

	// grenton.gateAlarm.allowDisarm and exposeThermostats of .vclu.json, read on every load as a production reload does
	allow, thermostats := false, false
	if mc, err := config.ReadMasterConfig(run.se.serverDir); err == nil {
		allow, thermostats = mc.GateAlarmAllowDisarm(), mc.GrentonExposeThermostats()
	}
	L.SetGlobal("__go_gate_alarm_allow_disarm", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LBool(allow))
		return 1
	}))
	L.SetGlobal("__go_expose_thermostats", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LBool(thermostats))
		return 1
	}))
}

// pluginOnly: plugins are never loaded in the sandbox (only the Go plugin loader calls
// PluginSandbox:create), so the plugin I/O and budget bridges have no caller.
const pluginOnly = "plugin-only: the sandbox loads no plugins, PluginSandbox:create is called only by the Go plugin loader"

// sandboxExcluded are production __go_* functions the sandbox leaves out on purpose.
// TestSandboxGoFunctionsMatchProduction fails on any other production function it lacks.
var sandboxExcluded = map[string]string{
	"__go_notify_plan": "the routes and mutes the user set on the Powiadomienia page stay out of a draft: its " +
		"Notify follows the code's route or the default and reports the channels (__sandbox_notify), sending nothing",
	"__go_notify_registry": "tells the panel production's channels and code routes; a draft's must not show there",
	"__go_notify_count": "counts notifications for the Powiadomienia page: a draft's are never sent and must not " +
		"show in production's counters",
	"__go_clu_caller":             pluginOnly,
	"__go_core_frame":             pluginOnly,
	"__go_http_set_internet":      pluginOnly,
	"__go_http_set_lan":           pluginOnly,
	"__go_lan_subnets":            pluginOnly,
	"__go_plugin_budget_forget":   pluginOnly,
	"__go_plugin_budget_loading":  pluginOnly,
	"__go_plugin_budget_register": pluginOnly,
	"__go_plugin_hosts_allow":     pluginOnly,
	"__go_plugin_house_host":      pluginOnly,
	"__go_plugin_timed":           pluginOnly,
	"__go_pluginio_cipher":        pluginOnly,
	"__go_pluginio_close":         pluginOnly,
	"__go_pluginio_grant":         pluginOnly,
	"__go_pluginio_mqtt_open":     pluginOnly,
	"__go_pluginio_mqtt_pub":      pluginOnly,
	"__go_pluginio_mqtt_sub":      pluginOnly,
	"__go_pluginio_release":       pluginOnly,
	"__go_pluginio_serial_open":   pluginOnly,
	"__go_pluginio_serial_write":  pluginOnly,
	"__go_pluginio_tcp_open":      pluginOnly,
	"__go_pluginio_tcp_send":      pluginOnly,
	"__go_pluginio_tftp":          pluginOnly,
	"__go_pluginio_udp_open":      pluginOnly,
	"__go_pluginio_udp_send":      pluginOnly,
	"__go_pluginio_ws_close":      pluginOnly,
	"__go_pluginio_ws_open":       pluginOnly,
	"__go_pluginio_ws_send":       pluginOnly,
	"__go_proxy_read_method":      pluginOnly,

	"__go_gpio_poll": "without it bootstrap skips the 50 ms input poller, which would only burn timer callbacks",
	"__go_send_command_async": "CLU_REMOTE:executeAsync falls back to the no-reply send, recorded in clu_calls; " +
		"no CLU answers in the sandbox",
	"__go_automation_state": "feeds the automation engine, which runs in its own sandbox; a draft's changes " +
		"are reported in state_changes",
	"__go_camera_register": "Camera.lua skips it when absent; the sandbox serves no snapshots or streams, and " +
		"a recorded call would copy camera passwords into blocked_calls",
	"__go_camera_clear": "Go-side only (cleared on reload), no Lua caller",

	// the satel.* objects come from the live snapshot; with these Satel.setup would run without a panel
	"__go_satel_config":        satelState,
	"__go_satel_status":        satelState,
	"__go_satel_get_zone":      satelState,
	"__go_satel_get_partition": satelState,
	"__go_satel_get_output":    satelState,
	"__go_satel_get_temp":      satelState,
	"__go_satel_poll_event":    satelState,

	// the matter.* objects come from the live snapshot (describe); commands are blocked stubs
	"__go_matterctl_devices": matterState,
	"__go_matterctl_poll":    matterState,
}

const matterState = "Matter devices paired by vclu: the sandbox rebuilds matter.* objects from the live snapshot " +
	"(MatterDevices.fromDescriptor); no subscription runs, and __go_matterctl_cmd is a blocked stub (matter.command)"

const satelState = "Satel panel state: the sandbox rebuilds satel.* objects from the live snapshot; " +
	"Satel.isAvailable() stays false as without a panel (its commands are blocked stubs)"

// sandboxLoadSteps decides every step of production's load sequence (the Lua the engine,
// the server and cmd/vclu's hooks run, see TestSandboxLoadStepsMatchProduction): "mirrored"
// where load() does the same, otherwise why the sandbox leaves it out.
var sandboxLoadSteps = map[string]string{
	"package.path = %s .. package.path":      "mirrored: a/ for user.lua, then modules/ (drafts first, then production)",
	"loadUserLua":                            "mirrored: lua/load_user.lua",
	"SYSTEM.Init()":                          "mirrored",
	"RemoteFeatures.attach()":                "mirrored after the proxy files; the features come from the live snapshot",
	"OutputGuard.prune()":                    "mirrored after the drafts load (sandboxAfterModules)",
	"exposeRegistry()":                       "mirrored after the drafts load (sandboxAfterModules)",
	"global _FIRMWARE_VERSION":               "mirrored from the live snapshot",
	"global __vclu_ip":                       "no CLU is subscribed in the sandbox, so its address is never sent",
	"hook SetOnPreLuaLoad: accessSyncFunc()": "mirrored: the live snapshot's AccessControl rules and profiles",
	"hook SetOnPreLuaLoad: syncConfigFunc()": "mirrored: the user features from the live snapshot; Sync's on/off and " +
		"objects are for autoSubscribe, which the sandbox never runs",
	"hook SetOnPreLuaLoad: pluginLoader.LoadAllEnabled()": "plugins do not run in the sandbox: Plugin.getPlugin gives " +
		"stand-ins of the house's (lua/plugins.lua)",
	"hook SetOnPreLuaLoad: pluginsLoaded()": "panel notice of updated plugins, no Lua",
	"PluginBindings:start()":                "links from plugins' wizards: plugins do not run in the sandbox",
	"hook SetOnLuaReset: webSrv.DashboardsReloaded()": "tells open browsers to fetch again, no Lua; " +
		"the expect_dashboard step reads a draft's dashboard",
	"hook SetOnLuaReset: homekitSrv.InitGen()":                  "HomeKit bridge, Go side; __go_homekit_notify is a blocked stub",
	"hook SetOnLuaReset: cloudClient.ObjectsRelease()":          "cloud device list, Go side; no cloud in the sandbox",
	"HAIntegration.setup(MQTT)":                                 "MQTT is blocked; a mqtt step delivers to the drafts' subscriptions",
	"mqttClientScript()":                                        "MQTT is blocked",
	"brokerConnectScript()":                                     "MQTT is blocked",
	"brokerSetupScript()":                                       "MQTT is blocked",
	"if AccessControl then AccessControl.DEFAULT_MQTT = %q end": "mirrored: DEFAULT_MQTT from the live snapshot",
	"#Plugin.list()":                                            "stats for the panel, not a load step",
	"JSON:encode(Plugin.allStats())":                            "stats for the panel, not a load step",
}

// sandboxExcludedGlobals are production globals (and fields of global tables) a draft does not get in the
// sandbox; TestSandboxGlobalsMatchProduction fails on any other difference, either way.
var sandboxExcludedGlobals = map[string]string{
	"__vclu_without_limit:function": "lifts the per-callback limit for autoSubscribe; the sandbox has one limit " +
		"for the whole scenario and never subscribes",
	"Satel._config:table": satelState,
}
