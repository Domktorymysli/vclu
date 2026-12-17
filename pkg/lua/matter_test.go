package lua

import (
	"strconv"
	"strings"
	"sync"
	"testing"
)

// matterSeen records what the StateBus hooks hand to the Matter bridge.
type matterSeen struct {
	mu   sync.Mutex
	got  []string
	name []string
}

func (m *matterSeen) notify(path string, v float64, typ string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.got = append(m.got, path+"="+strconv.FormatFloat(v, 'g', -1, 64)+":"+typ)
}

// State changes and clicks of exposed objects reach the Matter bridge; a value that is no
// number does not arrive as 0, and Matter.bridge() works without the bridge connected.
func TestMatterHooks(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	if out := luaOut(t, engine, `local s = Matter.bridge():status(); return tostring(s.enabled) .. tostring(s.running)`); out != "falsefalse" {
		t.Fatalf("status without the bridge: %q", out)
	}
	if out := luaOut(t, engine, `local p, err = Matter.bridge():pairing(); return tostring(p) .. " " .. err`); out != "nil Matter is not available" {
		t.Fatalf("pairing without the bridge: %q", out)
	}
	luaOK(t, engine, `assert(#Matter.bridge():fabrics() == 0); assert(Matter.bridge():name("vclu") == Matter.bridge())`)

	var seen matterSeen
	engine.SetMatter(MatterBridge{Notify: seen.notify, Enable: func(n string) {
		seen.mu.Lock()
		seen.name = append(seen.name, n)
		seen.mu.Unlock()
	}})
	luaOK(t, engine, `
		local sw = VirtualSwitch:new("lampa")
		expose(sw, "light", { path = "CLU212345678.DOU0001" })
		sw:setValue(1)
		local t = VirtualText:new("napis")
		expose(t, "text", { path = "CLU212345678.TXT0001" })
		t:setValue("abc")
		local b = VirtualClick:new("dzwonek")
		expose(b, "click", { path = "CLU212345678.DIN0001" })
		b:click("double")
		Matter.bridge():name("Dom")
	`)
	seen.mu.Lock()
	defer seen.mu.Unlock()
	got := strings.Join(seen.got, " ")
	if !strings.Contains(got, "CLU212345678.DOU0001=1:light") || !strings.Contains(got, "CLU212345678.DIN0001=1:click") {
		t.Errorf("Matter got %q", got)
	}
	if strings.Contains(got, "TXT0001") {
		t.Errorf("a text reached Matter as a number: %q", got)
	}
	if len(seen.name) != 1 || seen.name[0] != "Dom" {
		t.Errorf("name %v", seen.name)
	}
	if _, err := engine.Execute(`Matter.bridge():name("")`); err == nil {
		t.Error("an empty name accepted")
	}
}

// status() hands Lua the bridge's monitoring fields as the bridge reports them.
func TestMatterStatusCounters(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	engine.SetMatter(MatterBridge{Status: func() string {
		return `{"enabled":true,"running":true,"devices":4,"fabrics":2,"sessions":3,"commands":17,"failures":2,"lastCommand":1797500000}`
	}})
	if out := luaOut(t, engine, `local s = Matter.bridge():status()
		return string.format("%d %d %d %d %d", s.devices, s.sessions, s.commands, s.failures, s.lastCommand)`); out != "4 3 17 2 1797500000" {
		t.Fatalf("status() = %q", out)
	}
}

// A cover and a thermostat reach the Matter bridge whole, also when only the movement, the
// slats or the target change; toJSON carries the same fields for the start.
func TestMatterStateHooks(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	var mu sync.Mutex
	var got []string
	engine.SetMatter(MatterBridge{Notify: func(path string, v float64, typ string) {
		mu.Lock()
		got = append(got, path+"="+strconv.FormatFloat(v, 'g', -1, 64))
		mu.Unlock()
	}, State: func(path, st string) {
		mu.Lock()
		got = append(got, path+" "+st)
		mu.Unlock()
	}})
	luaOK(t, engine, `
		local clu = { executeNoReply = function() end }
		ROL = RemoteCover:new(clu, "ROL0001", "roleta")
		ROL._hasPosition, ROL._hasTilt, ROL._lastState, ROL._movement = true, true, 40, 0
		expose(ROL, "cover", { path = "CLU212345678.ROL0001" })
		TH = VirtualThermostat:new("salon", { source = VirtualNumber:new("t"), output = VirtualSwitch:new("o"), setpoint = 21 })
		expose(TH, "climate", { path = "CLU212345678.THE0001", min = 10, max = 28 })
		ROL:_setMovement(2)
		ROL:_setTilt(30)
		ROL:updateState(35)
		TH:setSetpoint(23)
	`)
	mu.Lock()
	all := strings.Join(got, "\n")
	mu.Unlock()
	for _, want := range []string{
		`CLU212345678.ROL0001 {"hasPosition":true,"position":40,"movement":2,"hasTilt":true}`,
		`CLU212345678.ROL0001 {"hasPosition":true,"position":40,"movement":2,"hasTilt":true,"tilt":30}`,
		`CLU212345678.ROL0001 {"hasPosition":true,"position":35,"movement":2,"hasTilt":true,"tilt":30}`,
		`CLU212345678.THE0001 {"climate":{"min":10,"max":28,`,
		`"target":23}`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("Matter did not get %s in\n%s", want, all)
		}
	}
	if strings.Contains(all, "ROL0001=") || strings.Contains(all, "THE0001=") {
		t.Errorf("a cover or a thermostat went as a bare value:\n%s", all)
	}
	js := luaOut(t, engine, `return ExposedObjects:toJSON({})`)
	if !strings.Contains(js, `"hasPosition":true,"position":35,"movement":2,"hasTilt":true,"tilt":30`) {
		t.Errorf("toJSON: %s", js)
	}
}
