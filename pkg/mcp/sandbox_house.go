package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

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
	// Calendars are Calendar._export(): definitions and saved state, copied read-only
	Calendars      []map[string]any
	CalendarsError string // the export failed on the house
	// CLU is each CLU object's last value and readings (SandboxObjects._cluValues), by path
	CLU            map[string]map[string]any
	calendarsKnown bool // the house sent its calendars (also none)
	known          bool // the live runtime answered
}

// UnmarshalJSON takes {} for an empty list: the Lua encoder cannot tell them apart.
func (h *sandboxHouse) UnmarshalJSON(b []byte) error {
	var raw struct {
		Features       json.RawMessage `json:"features"`
		Offline        json.RawMessage `json:"offline"`
		Plugins        json.RawMessage `json:"plugins"`
		Firmware       string          `json:"firmware"`
		Access         map[string]any  `json:"access"`
		Calendars      json.RawMessage `json:"calendars"`
		CalendarsError string          `json:"calendarsError"`
		CLU            json.RawMessage `json:"clu"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	h.Firmware, h.Access, h.CalendarsError = raw.Firmware, raw.Access, raw.CalendarsError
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
	h.readCalendars(raw.Calendars)
	if len(raw.CLU) > 0 && json.Unmarshal(raw.CLU, &h.CLU) != nil {
		h.CLU = nil // values of another shape: the objects start empty, as before
	}
	h.known = true
	return nil
}

// readCalendars keeps the calendars of a well-formed id; one of another shape does not cost
// the sandbox the rest of the house.
func (h *sandboxHouse) readCalendars(src json.RawMessage) {
	if len(src) == 0 || string(src) == "null" {
		return
	}
	h.calendarsKnown = true
	if string(src) == "{}" {
		return
	}
	var list []map[string]any
	if err := json.Unmarshal(src, &list); err != nil {
		h.CalendarsError = "calendars unreadable: " + err.Error()
		return
	}
	for _, c := range list {
		if id, _ := c["id"].(string); calendarIDRe.MatchString(id) {
			h.Calendars = append(h.Calendars, c)
		}
	}
}

// hideObjects drops the plugin objects and the CLU values the bot may not read.
func (h *sandboxHouse) hideObjects(canRead func(string) bool) {
	if canRead == nil {
		return
	}
	for path := range h.CLU {
		if !canRead(path) {
			delete(h.CLU, path)
		}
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

// seedCLU gives the sandbox's CLU objects the house's last values once the modules loaded,
// as production's first reports after a load: values only, no events or CLU calls.
func (run *sandboxRun) seedCLU(L *lua.LState) error {
	if len(run.house.CLU) == 0 {
		return nil
	}
	values := L.CreateTable(0, len(run.house.CLU))
	for path, fields := range run.house.CLU {
		values.RawSetString(path, goToLua(L, map[string]any(fields)))
	}
	fn := L.GetField(L.GetGlobal("SandboxObjects"), "seedClu")
	if err := L.CallByParam(lua.P{Fn: fn, NRet: 1, Protect: true}, values); err != nil {
		return err
	}
	seeded, _ := L.Get(-1).(*lua.LTable)
	L.Pop(1)
	if run.loads != 1 || seeded == nil || seeded.Len() == 0 {
		return nil
	}
	// the house's values are where the test starts, not a change of the draft
	now := run.se.takeStateSnapshot(L)
	seeded.ForEach(func(_, p lua.LValue) {
		if v, ok := now[p.String()]; ok {
			run.snapshot[p.String()] = v
		}
	})
	return nil
}

// seedCalendars puts the saved state of the house's calendars where persist() finds it, once
// per scenario: a reload step keeps what the draft changed, as on the house.
func (run *sandboxRun) seedCalendars() {
	for _, c := range run.house.Calendars {
		id, _ := c["id"].(string)
		if st, ok := c["state"].(map[string]any); ok {
			run.kv.store("module:" + strings.ToLower("calendar."+id))["state"] = st
		}
		delete(c, "state")
	}
}

// installCalendars builds read-only copies of the house's calendars (lua/calendars.lua) before
// the drafts load.
func (run *sandboxRun) installCalendars(L *lua.LState) error {
	if err := L.DoString(sandboxCalendarsLua); err != nil {
		return err
	}
	list := make([]any, len(run.house.Calendars))
	for i, c := range run.house.Calendars {
		list[i] = c
	}
	fn := L.GetGlobal("__sandbox_calendars")
	return L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, goToLua(L, list),
		lua.LBool(run.house.calendarsKnown), lua.LString(run.house.CalendarsError))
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
