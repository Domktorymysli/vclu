package lua

import (
	"log"

	lua "github.com/yuin/gopher-lua"
)

// MatterControllerBridge connects MatterDevices.lua to vclu's Matter controller
// (pkg/matter/controller). Every function runs on the Lua loop and returns at once: commands are
// queued, values arrive as events. Nothing here pairs or removes a device, nor sees a code.
type MatterControllerBridge struct {
	Devices func() string                                   // JSON list for MatterDevices.setup
	Poll    func() (string, bool)                           // next event as JSON
	Command func(id, key, op string, args ...float64) error // queue a command
}

// SetMatterController connects the Matter devices and creates their objects; on a reload the
// bootstrap does it (the functions are registered again with the new state).
func (le *LuaEngine) SetMatterController(b MatterControllerBridge) {
	_, err := le.executeFast("SetMatterController", func(L *lua.LState) (string, error) {
		le.matterCtl = &b
		registerMatterControllerFunctions(L, &b)
		return "", L.DoString(matterDevicesSetupLua)
	})
	if err != nil {
		log.Printf("[Matter controller] Lua objects not made: %v", err)
	}
}

// registerMatterControllerFunctions registers __go_matterctl_devices() -> json,
// __go_matterctl_poll() -> json | nothing and __go_matterctl_cmd(id, key, op, ...) -> true | false, err.
func registerMatterControllerFunctions(L *lua.LState, b *MatterControllerBridge) {
	if b == nil || b.Devices == nil || b.Poll == nil || b.Command == nil {
		return
	}
	L.SetGlobal("__go_matterctl_devices", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString(b.Devices()))
		return 1
	}))
	L.SetGlobal("__go_matterctl_poll", L.NewFunction(func(L *lua.LState) int {
		s, ok := b.Poll()
		if !ok {
			return 0
		}
		L.Push(lua.LString(s))
		return 1
	}))
	L.SetGlobal("__go_matterctl_cmd", L.NewFunction(func(L *lua.LState) int {
		var args []float64
		for i := 4; i <= L.GetTop() && i <= 6; i++ {
			args = append(args, float64(L.CheckNumber(i)))
		}
		if err := b.Command(L.CheckString(1), L.CheckString(2), L.CheckString(3), args...); err != nil {
			L.Push(lua.LFalse)
			L.Push(lua.LString(err.Error()))
			return 2
		}
		L.Push(lua.LTrue)
		return 1
	}))
}
