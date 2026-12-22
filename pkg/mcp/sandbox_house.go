package mcp

import (
	"encoding/json"
	"fmt"

	lua "github.com/yuin/gopher-lua"
)

// sandboxHouse is what the live runtime tells the sandbox besides objects
// (SandboxObjects._house): read once per scenario, never written back.
type sandboxHouse struct {
	Features []map[string]any
	Offline  []string
	Plugins  []map[string]any
	Firmware string
	Access   map[string]any // AccessControl's rules, profiles and assignments
	known    bool           // the live runtime answered
}

// UnmarshalJSON takes {} for an empty list: the Lua encoder cannot tell them apart.
func (h *sandboxHouse) UnmarshalJSON(b []byte) error {
	var raw struct {
		Features json.RawMessage `json:"features"`
		Offline  json.RawMessage `json:"offline"`
		Plugins  json.RawMessage `json:"plugins"`
		Firmware string          `json:"firmware"`
		Access   map[string]any  `json:"access"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	h.Firmware, h.Access = raw.Firmware, raw.Access
	for _, f := range []struct {
		src json.RawMessage
		dst any
	}{{raw.Features, &h.Features}, {raw.Offline, &h.Offline}, {raw.Plugins, &h.Plugins}} {
		if len(f.src) == 0 || string(f.src) == "{}" || string(f.src) == "null" {
			continue
		}
		if err := json.Unmarshal(f.src, f.dst); err != nil {
			return err
		}
	}
	h.known = true
	return nil
}

// hideObjects drops the plugin objects the bot may not read: their paths would name them.
func (h *sandboxHouse) hideObjects(canRead func(string) bool) {
	if canRead == nil {
		return
	}
	for _, p := range h.Plugins {
		list, _ := p["objects"].([]any)
		var keep []any
		for _, path := range list {
			if s, ok := path.(string); ok && canRead(s) {
				keep = append(keep, s)
			}
		}
		p["objects"] = keep
	}
}

// applyHouseBeforeOM does what production does before LoadCLUData: the firmware string
// (CLU:get(17)), the access profiles (accessSyncFunc) and the user features of the Grenton
// page (syncConfigFunc).
func (run *sandboxRun) applyHouseBeforeOM(L *lua.LState) error {
	if run.house.Firmware != "" {
		L.SetGlobal("_FIRMWARE_VERSION", lua.LString(run.house.Firmware))
	}
	if a := run.house.Access; a != nil {
		if err := callGlobal(L, "AccessControl", "load", goToLua(L, a["map"])); err != nil {
			return err
		}
		if err := callGlobal(L, "AccessControl", "loadProfiles", goToLua(L, a["profiles"]), goToLua(L, a["assignments"])); err != nil {
			return err
		}
		if m, ok := a["mqtt"].(string); ok {
			L.SetField(L.GetGlobal("AccessControl"), "DEFAULT_MQTT", lua.LString(m))
		}
	}
	if len(run.house.Features) == 0 {
		return nil
	}
	list := make([]any, len(run.house.Features))
	for i, f := range run.house.Features {
		list[i] = f
	}
	return callGlobal(L, "RemoteFeatures", "configure", goToLua(L, list))
}

// applyHouseAfterProxies does what LoadProxyFiles does once the CLUs exist, and marks the
// CLUs that do not answer on the house.
func (run *sandboxRun) applyHouseAfterProxies(L *lua.LState) error {
	if err := callGlobal(L, "RemoteFeatures", "attach"); err != nil {
		return err
	}
	for _, name := range run.house.Offline {
		clu, ok := L.GetGlobal(name).(*lua.LTable)
		if !ok {
			continue
		}
		set := L.GetField(clu, "_setAvailable")
		if err := L.CallByParam(lua.P{Fn: set, NRet: 0, Protect: true}, clu, lua.LFalse); err != nil {
			return fmt.Errorf("%s offline: %w", name, err)
		}
	}
	return nil
}

// installPlugins gives Plugin.getPlugin stand-ins of the plugins installed on the house.
func (run *sandboxRun) installPlugins(L *lua.LState) error {
	if err := L.DoString(sandboxPluginsLua); err != nil {
		return err
	}
	list := make([]any, len(run.house.Plugins))
	for i, p := range run.house.Plugins {
		list[i] = p
	}
	fn := L.GetGlobal("__sandbox_plugins")
	return L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, goToLua(L, list), lua.LBool(run.house.known))
}

func callGlobal(L *lua.LState, table, name string, args ...lua.LValue) error {
	t, ok := L.GetGlobal(table).(*lua.LTable)
	if !ok {
		return fmt.Errorf("%s is not loaded", table)
	}
	fn := L.GetField(t, name)
	if fn == lua.LNil {
		return fmt.Errorf("%s.%s is not defined", table, name)
	}
	if err := L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, args...); err != nil {
		return fmt.Errorf("%s.%s: %w", table, name, err)
	}
	return nil
}
