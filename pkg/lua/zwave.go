package lua

import (
	"log"

	lua "github.com/yuin/gopher-lua"
)

// ZWaveBridge is the Go side of ZWave.lua (pkg/zwave.Manager). Every call returns at once:
// work is queued and its outcome comes back through PollEvent as a JSON event.
type ZWaveBridge interface {
	Open(network, kind, addr, region string) error
	Call(network, op string, args []byte, req string) error
	PollEvent() []byte
}

// registerZWaveFunctions registers the __go_zwave_* bridge in Lua.
func registerZWaveFunctions(L *lua.LState, zb ZWaveBridge) {
	if zb == nil {
		return
	}
	pushResult := func(L *lua.LState, err error) int {
		if err != nil {
			L.Push(lua.LFalse)
			L.Push(lua.LString(err.Error()))
			return 2
		}
		L.Push(lua.LTrue)
		return 1
	}

	// __go_zwave_open(network, kind, addr, region) -> ok, err
	L.SetGlobal("__go_zwave_open", L.NewFunction(func(L *lua.LState) int {
		return pushResult(L, zb.Open(L.CheckString(1), L.CheckString(2), L.CheckString(3), L.CheckString(4)))
	}))

	// __go_zwave_call(network, op, argsJson, req) -> ok, err
	L.SetGlobal("__go_zwave_call", L.NewFunction(func(L *lua.LState) int {
		return pushResult(L, zb.Call(L.CheckString(1), L.CheckString(2), []byte(L.CheckString(3)), L.CheckString(4)))
	}))

	// __go_zwave_poll_event() -> JSON event, or nothing when the queue is empty
	L.SetGlobal("__go_zwave_poll_event", L.NewFunction(func(L *lua.LState) int {
		ev := zb.PollEvent()
		if ev == nil {
			return 0
		}
		L.Push(lua.LString(ev))
		return 1
	}))
}

// SetZWave injects the Z-Wave controller manager and starts the Lua event polling.
// The manager outlives Reinitialize; the bootstrap guard restarts polling there.
func (le *LuaEngine) SetZWave(zb ZWaveBridge) {
	le.executeFast("SetZWave", func(L *lua.LState) (string, error) {
		le.zwave = zb
		registerZWaveFunctions(L, zb)
		if err := L.DoString(zwaveSetupLua); err != nil {
			log.Printf("[ZWAVE] failed to start Lua integration: %v", err)
		}
		return "", nil
	})
}
