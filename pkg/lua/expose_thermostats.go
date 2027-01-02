package lua

import lua "github.com/yuin/gopher-lua"

// SetExposeThermostats sets whether exposeRegistry() exposes the CLUs' thermostats
// (grenton.exposeThermostats in .vclu.json, default false). It holds across reloads.
func (le *LuaEngine) SetExposeThermostats(on bool) {
	le.exposeThermostats.Store(on)
}

// registerExposeFunctions gives Lua __go_expose_thermostats() -> boolean.
func (le *LuaEngine) registerExposeFunctions(L *lua.LState) {
	L.SetGlobal("__go_expose_thermostats", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LBool(le.exposeThermostats.Load()))
		return 1
	}))
}
