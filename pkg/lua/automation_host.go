package lua

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/automation"
)

// AutomationStateHandler receives every state change, from the Lua loop: it must not block.
type AutomationStateHandler func(path string, value any)

// SetAutomationStateHandler feeds state changes to sandboxed automations.
func (le *LuaEngine) SetAutomationStateHandler(handler AutomationStateHandler) {
	_, err := le.executeFast("SetAutomationStateHandler", func(L *lua.LState) (string, error) {
		le.automationStateHandler = handler
		registerAutomationState(L, handler)
		return "", nil
	})
	if err != nil {
		log.Printf("[Automations] state handler not set: %v", err)
	}
}

func registerAutomationState(L *lua.LState, handler AutomationStateHandler) {
	L.SetGlobal("__go_automation_state", L.NewFunction(func(L *lua.LState) int {
		var v any
		switch x := L.Get(2).(type) {
		case lua.LBool:
			v = bool(x)
		case lua.LNumber:
			v = float64(x)
		case lua.LString:
			if len(x) <= 256 {
				v = string(x)
			}
		}
		handler(L.CheckString(1), v)
		return 0
	}))
}

// AutomationHost is the house as pkg/automation reaches it: exposed devices, through the
// Automations Lua module, as the automation's actor.
type AutomationHost struct {
	Engine *LuaEngine
}

func (h AutomationHost) Describe(paths []string) map[string]automation.DeviceInfo {
	out := map[string]automation.DeviceInfo{}
	raw, _ := json.Marshal(paths)
	res, err := h.Engine.Call("Automations.describe", string(raw))
	if err != nil || res == "[]" || res == "" {
		return out
	}
	var decoded map[string]struct {
		Name    string   `json:"name"`
		Value   any      `json:"value"`
		Methods []string `json:"methods"`
		App     []string `json:"app"`
		AppSet  float64  `json:"app_set"`
		AppOn   bool     `json:"app_switch"`
		Blocked bool     `json:"blocked"`
	}
	if err := json.Unmarshal([]byte(res), &decoded); err != nil {
		return out
	}
	for path, d := range decoded {
		switch d.Value.(type) {
		case bool, float64, string:
		default:
			d.Value = nil
		}
		out[path] = automation.DeviceInfo{Name: d.Name, Value: d.Value, Methods: d.Methods, AppMethods: d.App, AppSetMax: d.AppSet, AppSwitch: d.AppOn, Blocked: d.Blocked}
	}
	return out
}

func (h AutomationHost) Apply(actor string, in automation.Intent) error {
	var res string
	var err error
	switch in.Kind {
	case "set":
		v, _ := json.Marshal(map[string]any{"v": in.Value})
		res, err = h.Engine.CallAs("automation", actor, "", "Automations.set", in.Path, string(v))
	case "execute":
		args := in.Args
		if args == nil {
			args = []any{}
		}
		a, _ := json.Marshal(args)
		res, err = h.Engine.CallAs("automation", actor, "", "Automations.execute", in.Path, in.Method, string(a))
	case "notify":
		res, err = h.Engine.Call("Automations.notify", strings.TrimPrefix(actor, "automation:"), in.Text, in.Author, in.Title)
	default:
		return fmt.Errorf("unknown action %q", in.Kind)
	}
	if err != nil {
		return err
	}
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(res), &r); err != nil {
		return err
	}
	if !r.OK {
		return errors.New(r.Error)
	}
	return nil
}
