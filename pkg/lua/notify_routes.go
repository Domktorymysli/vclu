package lua

import (
	"log"

	lua "github.com/yuin/gopher-lua"
)

// NotifyBridge connects Notify (runtime/core/Notify.lua) to the user's routes (pkg/notify).
type NotifyBridge struct {
	// Plan answers where one notification goes: the request and the plan as JSON
	// (notify.PlanRequest, notify.Plan).
	Plan func(reqJSON string) (string, error)
	// Registry is told the channels and plugin senders after every change, as JSON
	// {channels, senders}. It runs on the Lua loop: it must not call back into Lua.
	Registry func(registryJSON string) error
}

// SetNotify connects Notify to the routes. Without it every notification goes the default
// way: a push to whom the sender names (the cloud picks), no plugin channels.
func (le *LuaEngine) SetNotify(b NotifyBridge) {
	_, err := le.executeFast("SetNotify", func(L *lua.LState) (string, error) {
		le.notify = &b
		registerNotifyFunctions(L, &b)
		return "", nil
	})
	if err != nil {
		log.Printf("[Notify] routes not connected: %v", err)
	}
}

// registerNotifyFunctions registers __go_notify_plan(json) -> json | nil, err and
// __go_notify_registry(json).
func registerNotifyFunctions(L *lua.LState, b *NotifyBridge) {
	if b == nil {
		return
	}
	if b.Plan != nil {
		L.SetGlobal("__go_notify_plan", L.NewFunction(func(L *lua.LState) int {
			out, err := b.Plan(L.CheckString(1))
			if err != nil {
				L.Push(lua.LNil)
				L.Push(lua.LString(err.Error()))
				return 2
			}
			L.Push(lua.LString(out))
			return 1
		}))
	}
	if b.Registry != nil {
		L.SetGlobal("__go_notify_registry", L.NewFunction(func(L *lua.LState) int {
			if err := b.Registry(L.CheckString(1)); err != nil {
				log.Printf("[Notify] channels not listed: %v", err)
			}
			return 0
		}))
	}
}
