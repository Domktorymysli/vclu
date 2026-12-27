package lua

import (
	"log"

	lua "github.com/yuin/gopher-lua"
)

// NotifyBridge connects Notify (runtime/core/Notify.lua) to the page's routes (pkg/notify).
type NotifyBridge struct {
	// Plan answers the page's word on one notification: the request and the plan as JSON
	// (notify.PlanRequest, notify.Plan).
	Plan func(reqJSON string) (string, error)
	// Registry is told the channels, plugin senders and code's routes after every change, as
	// JSON {channels, senders, code, labels}. It runs on the Lua loop: it must not call back into Lua.
	Registry func(registryJSON string) error
	// Count adds one event to the page's counters (notify.Event*): a sender's ("" for a
	// channel's test), with the channel and why of a delivery. It runs on the Lua loop.
	Count func(sender, event, channel, why string)
}

// SetNotify connects Notify to the page's routes. Without it a notification follows the code's
// route or the default, never muted.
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

// registerNotifyFunctions registers __go_notify_plan(json) -> json | nil, err,
// __go_notify_registry(json) and __go_notify_count(sender, event, channel, why).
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
	if b.Count != nil {
		L.SetGlobal("__go_notify_count", L.NewFunction(func(L *lua.LState) int {
			b.Count(L.CheckString(1), L.CheckString(2), L.OptString(3, ""), L.OptString(4, ""))
			return 0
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
