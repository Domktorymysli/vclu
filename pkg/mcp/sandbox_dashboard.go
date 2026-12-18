package mcp

import (
	"encoding/json"
	"fmt"
	"sort"

	lua "github.com/yuin/gopher-lua"
)

// checkDashboard is the expect_dashboard step: what the panel would get for the dashboard.
func (run *sandboxRun) checkDashboard(L *lua.LState, want DashboardExpect) []string {
	read := func(fn string) (map[string]any, error) {
		api, _ := L.GetField(L.GetGlobal("Dashboard"), "API").(*lua.LTable)
		if api == nil {
			return nil, fmt.Errorf("the Dashboard module is not loaded")
		}
		if err := L.CallByParam(lua.P{Fn: L.GetField(api, fn), NRet: 1, Protect: true}, lua.LString(want.ID)); err != nil {
			return nil, fmt.Errorf("%s: %v", fn, err)
		}
		raw := L.Get(-1).String()
		L.Pop(1)
		var out map[string]any
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("%s: %v", fn, err)
		}
		if msg, ok := out["error"].(string); ok {
			return nil, fmt.Errorf("%s: %s", want.ID, msg)
		}
		return out, nil
	}
	if _, err := read("getDefinition"); err != nil {
		return []string{err.Error()}
	}
	values, err := read("getValues")
	if err != nil {
		return []string{err.Error()}
	}
	var msgs []string
	ids := make([]string, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if v, ok := values[id].(map[string]any); ok {
			if e, ok := v["error"].(string); ok {
				msgs = append(msgs, fmt.Sprintf("tile %s: %s", id, e))
			}
		}
	}
	ids = ids[:0]
	for id := range want.Values {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		got, ok := values[id]
		switch {
		case !ok:
			msgs = append(msgs, fmt.Sprintf("no widget %q in the values (hidden, or another id)", id))
		case !partialEqual(got, want.Values[id]):
			msgs = append(msgs, fmt.Sprintf("widget %s = %s, want %s", id, jsonText(got), jsonText(want.Values[id])))
		}
	}
	return msgs
}

// partialEqual compares want with got; an object in want checks only the fields it names.
func partialEqual(got, want any) bool {
	w, ok := want.(map[string]any)
	if !ok {
		return stateEqual(got, want)
	}
	g, ok := got.(map[string]any)
	if !ok {
		return false
	}
	for k, v := range w {
		if gv, present := g[k]; !present || !partialEqual(gv, v) {
			return false
		}
	}
	return true
}
