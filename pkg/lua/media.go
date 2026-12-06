package lua

import lua "github.com/yuin/gopher-lua"

// MediaResolver gives the /media/ address of a picture of the library by its name (#372).
type MediaResolver func(name string) (string, bool)

// SetMediaResolver sets what "media:<name>" in a dashboard turns into; without one every
// name is missing.
func (le *LuaEngine) SetMediaResolver(r MediaResolver) {
	le.mediaResolver.Store(&r)
}

// registerMediaFunction: __go_media_url(name) -> the picture's address, or nil.
func (le *LuaEngine) registerMediaFunction(L *lua.LState) {
	L.SetGlobal("__go_media_url", L.NewFunction(func(L *lua.LState) int {
		name := L.CheckString(1)
		if r := le.mediaResolver.Load(); r != nil && *r != nil {
			if url, ok := (*r)(name); ok {
				L.Push(lua.LString(url))
				return 1
			}
		}
		L.Push(lua.LNil)
		return 1
	}))
}
