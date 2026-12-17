package lua

import (
	"log"
	"math"

	lua "github.com/yuin/gopher-lua"
)

// MatterBridge connects the Matter module (runtime/core/Matter.lua) and the state hooks of
// bootstrap_go.lua to the bridge (pkg/matter). Every function runs on the Lua loop: none may
// wait for it, and none hands out keys or the passcode verifier.
type MatterBridge struct {
	// Notify queues a state change, NaN when the value is unknown (or a click: objType "click", value its code).
	Notify func(path string, value float64, objType string)
	// State queues a cover's or a thermostat's whole state: JSON fields as ExposedObjects:toJSON gives them.
	State func(path, state string)
	// Enable turns the bridge on with a name; it returns at once, the start follows.
	Enable func(name string)
	// Reset: a new Lua state is made (a reload); what code asked for before is forgotten.
	Reset func()
	// Status, Pairing and Fabrics return JSON (pkg/matter's Status, Pairing, []Fabric).
	Status  func() string
	Pairing func() (string, error)
	Fabrics func() (string, error)
}

// SetMatter connects the Matter module to the bridge. Without it Matter.bridge() reports the
// bridge as off and :name() does nothing.
func (le *LuaEngine) SetMatter(b MatterBridge) {
	_, err := le.executeFast("SetMatter", func(L *lua.LState) (string, error) {
		le.matter = &b
		registerMatterFunctions(L, &b)
		return "", nil
	})
	if err != nil {
		log.Printf("[Matter] Matter module not connected: %v", err)
	}
}

// registerMatterFunctions registers __go_matter_notify(path, value|nil, type), __go_matter_state(path, json),
// __go_matter_enable(name),
// __go_matter_status() -> json, __go_matter_pairing() -> json | nil, err and
// __go_matter_fabrics() -> json | nil, err.
func registerMatterFunctions(L *lua.LState, b *MatterBridge) {
	if b == nil {
		return
	}
	if b.Reset != nil {
		b.Reset()
	}
	pushResult := func(L *lua.LState, s string, err error) int {
		if err != nil {
			L.Push(lua.LNil)
			L.Push(lua.LString(err.Error()))
			return 2
		}
		L.Push(lua.LString(s))
		return 1
	}
	if b.Notify != nil {
		L.SetGlobal("__go_matter_notify", L.NewFunction(func(L *lua.LState) int {
			b.Notify(L.CheckString(1), float64(L.OptNumber(2, lua.LNumber(math.NaN()))), L.OptString(3, "")) // nil: unknown
			return 0
		}))
	}
	if b.State != nil {
		L.SetGlobal("__go_matter_state", L.NewFunction(func(L *lua.LState) int {
			b.State(L.CheckString(1), L.CheckString(2))
			return 0
		}))
	}
	if b.Enable != nil {
		L.SetGlobal("__go_matter_enable", L.NewFunction(func(L *lua.LState) int {
			b.Enable(L.CheckString(1))
			return 0
		}))
	}
	if b.Status != nil {
		L.SetGlobal("__go_matter_status", L.NewFunction(func(L *lua.LState) int {
			L.Push(lua.LString(b.Status()))
			return 1
		}))
	}
	if b.Pairing != nil {
		L.SetGlobal("__go_matter_pairing", L.NewFunction(func(L *lua.LState) int {
			s, err := b.Pairing()
			return pushResult(L, s, err)
		}))
	}
	if b.Fabrics != nil {
		L.SetGlobal("__go_matter_fabrics", L.NewFunction(func(L *lua.LState) int {
			s, err := b.Fabrics()
			return pushResult(L, s, err)
		}))
	}
}
