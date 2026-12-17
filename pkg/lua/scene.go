package lua

import (
	"errors"

	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/scene"
)

// registerSceneFunctions: what Draw.lua asks pkg/scene, so a scene is checked by the same code
// the contract's tests run (#228).
//   - __go_scene_check(json) -> draw, problems: the vocabulary version the scene needs and its
//     problems as {path, msg, code}; draw is nil when the JSON is too big or not an object.
//   - __go_scene_max_nodes: scene.MaxNodes, so a runaway loop in a drawing stops early.
//   - __go_scene_color(s) -> nil or why s is no colour (an unknown theme token included).
//
// RegisterSceneFunctions is registerSceneFunctions for other Lua states (the MCP sandbox).
func RegisterSceneFunctions(L *lua.LState) { registerSceneFunctions(L) }

func registerSceneFunctions(L *lua.LState) {
	L.SetGlobal("__go_scene_max_nodes", lua.LNumber(scene.MaxNodes))
	L.SetGlobal("__go_scene_color", L.NewFunction(func(L *lua.LState) int {
		if err := scene.CheckColor(L.CheckString(1)); err != nil {
			L.Push(lua.LString(err.Error()))
			return 1
		}
		L.Push(lua.LNil)
		return 1
	}))
	L.SetGlobal("__go_scene_check", L.NewFunction(func(L *lua.LState) int {
		sc, err := scene.Parse([]byte(L.CheckString(1)))
		problems := L.NewTable()
		if err != nil {
			problems.Append(sceneProblem(L, err))
			L.Push(lua.LNil)
			L.Push(problems)
			return 2
		}
		draw := scene.NeededVersion(sc)
		sc["draw"] = draw
		for _, e := range scene.Validate(sc) {
			problems.Append(sceneProblem(L, e))
		}
		L.Push(lua.LNumber(draw))
		L.Push(problems)
		return 2
	}))
}

func sceneProblem(L *lua.LState, err error) *lua.LTable {
	t := L.NewTable()
	var e scene.Error
	if errors.As(err, &e) {
		t.RawSetString("path", lua.LString(e.Path))
		t.RawSetString("msg", lua.LString(e.Msg))
		if e.Code != "" {
			t.RawSetString("code", lua.LString(e.Code))
		}
	} else {
		t.RawSetString("path", lua.LString("scene"))
		t.RawSetString("msg", lua.LString(err.Error()))
	}
	return t
}
