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

	// grenton.gateAlarm.allowDisarm of .vclu.json, read on every load as a production reload does
	allow := false
	if mc, err := config.ReadMasterConfig(run.se.serverDir); err == nil {
		allow = mc.GateAlarmAllowDisarm()
	}
	L.SetGlobal("__go_gate_alarm_allow_disarm", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LBool(allow))
		return 1
	}))
}

// pluginOnly: plugins are never loaded in the sandbox (only the Go plugin loader calls
// PluginSandbox:create), so the plugin I/O and budget bridges have no caller.
const pluginOnly = "plugin-only: the sandbox loads no plugins, PluginSandbox:create is called only by the Go plugin loader"

// sandboxExcluded are production __go_* functions the sandbox leaves out on purpose.
// TestSandboxGoFunctionsMatchProduction fails on any other production function it lacks.
var sandboxExcluded = map[string]string{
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
}

const satelState = "Satel panel state: the sandbox rebuilds satel.* objects from the live snapshot; " +
	"Satel.isAvailable() stays false as without a panel (its commands are blocked stubs)"
