package lua

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeZWave records what Lua asks for and hands back queued events.
type fakeZWave struct {
	mu     sync.Mutex
	opens  []string
	calls  []string
	args   []map[string]any
	reqs   []string
	events [][]byte
}

func (f *fakeZWave) Open(network, kind, addr, region string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens = append(f.opens, strings.Join([]string{network, kind, addr, region}, " "))
	return nil
}

func (f *fakeZWave) Call(network, op string, args []byte, req string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var a map[string]any
	_ = json.Unmarshal(args, &a)
	f.calls = append(f.calls, network+" "+op)
	f.args = append(f.args, a)
	f.reqs = append(f.reqs, req)
	return nil
}

func (f *fakeZWave) PollEvent() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.events) == 0 {
		return nil
	}
	ev := f.events[0]
	f.events = f.events[1:]
	return ev
}

func (f *fakeZWave) push(ev string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, []byte(ev))
}

func newZWaveEngine(t *testing.T) (*LuaEngine, *fakeZWave) {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(func() { engine.Close() })
	fz := &fakeZWave{}
	engine.SetZWave(fz)
	engine.StartTimers()
	return engine, fz
}

func (f *fakeZWave) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls) + len(f.opens)
}

// runDeferred fires the 0 ms timers the chain scheduled until n calls or opens arrived.
func runDeferred(t *testing.T, engine *LuaEngine, fz *fakeZWave, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		engine.ProcessTimers()
		if fz.count() >= n {
			return
		}
	}
	t.Fatalf("deferred work did not run: %d of %d", fz.count(), n)
}

func runLua(t *testing.T, engine *LuaEngine, code string) string {
	t.Helper()
	out, err := engine.Execute(code)
	if err != nil {
		t.Fatalf("Lua failed: %v\n%s", err, code)
	}
	return out
}

// Contract: the chain configures, the connection opens once after it, with the last values.
func TestZWaveOpensAfterChain(t *testing.T) {
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `zw = ZWave.new("dom"):region("eu_lr"):serial("/dev/ttyACM0")`)
	if len(fz.opens) != 0 {
		t.Fatalf("opened before the chain ended: %v", fz.opens)
	}
	runDeferred(t, engine, fz, 1)
	if len(fz.opens) != 1 || fz.opens[0] != "dom serial /dev/ttyACM0 eu_lr" {
		t.Fatalf("opens = %v", fz.opens)
	}
	expectLua(t, engine, `return tostring(ZWave.new("dom") == zw and ZWave.get("dom") == zw)`, "true")
	if _, err := engine.Execute(`ZWave.new("dom"):region("mars")`); err == nil {
		t.Fatal("unknown region accepted")
	}
	if _, err := engine.Execute(`ZWave.new("dom"):tcp("192.168.0.70")`); err == nil {
		t.Fatal("tcp without a port accepted")
	}
}

// Contract: an object declared in code exists before the device reports, is in the registry,
// sends commands and follows the device's reports.
func TestZWaveObjectsCommandsAndReports(t *testing.T) {
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `
		zw = ZWave.new("dom"):serial("/dev/ttyACM0")
		zw:node(5):name("lampa")
		lamp = zw:node(5):dimmer()
		lamp:setBrightness(50)
	`)
	expectLua(t, engine, `return tostring(_registry["zwave.dom.n5.dimmer"] == lamp)`, "true")
	expectLua(t, engine, `return lamp._name`, "lampa")
	expectLua(t, engine, `return lamp._type`, "DIMMER")
	if len(fz.calls) != 1 || fz.calls[0] != "dom command" || fz.args[0]["fn"] != "dimmer" || fz.args[0]["value"] != 0.5 {
		t.Fatalf("calls = %v %v", fz.calls, fz.args)
	}

	fz.push(`{"net":"dom","type":"value","node":5,"ep":0,"fn":"dimmer","value":0.3}`)
	fz.push(`{"net":"dom","type":"value","node":5,"ep":0,"fn":"meter.power","value":12.5,"unit":"W"}`)
	fz.push(`{"net":"dom","type":"value","node":5,"ep":0,"fn":"scene.1","value":"double"}`)
	runLua(t, engine, `
		clicks = {}
		zw:node(5):scene(1):onEvent("OnDoubleClick", function() table.insert(clicks, "double") end)
		ZWave.pollEvents()
	`)
	expectLua(t, engine, `return tostring(lamp:getValue())`, "0.3")
	// no new command went out for the device's own report
	if len(fz.calls) != 1 {
		t.Fatalf("report sent a command: %v", fz.calls)
	}
	expectLua(t, engine, `local m = _registry["zwave.dom.n5.meter.power"]; return m:getValue() .. m:getUnit() .. m._type`, "12.5WZWAVE_SENSOR")
	expectLua(t, engine, `return tostring(#clicks)`, "1")
}

// Contract: the interview creates the node's objects; exclusion removes them from the registry.
func TestZWaveInterviewAndExclusion(t *testing.T) {
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `zw = ZWave.new("dom"); excluded = nil; zw:onExcluded(function(id) excluded = id end)`)
	fz.push(`{"net":"dom","type":"node","node":{"id":7,"manufacturer":"Shelly","functions":[{"ep":0,"fn":"switch"},{"ep":0,"fn":"meter.energy"},{"ep":2,"fn":"switch"}]}}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	expectLua(t, engine, `return tostring(_registry["zwave.dom.n7.switch"] ~= nil and _registry["zwave.dom.n7.e2.switch"] == zw:node(7):endpoint(2):switch())`, "true")
	expectLua(t, engine, `return zw:node(7):info().manufacturer`, "Shelly")

	fz.push(`{"net":"dom","type":"excluded","node":7}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	expectLua(t, engine, `return tostring(_registry["zwave.dom.n7.switch"] == nil and _registry["zwave.dom.n7.e2.switch"] == nil and excluded == 7)`, "true")
	expectLua(t, engine, `return tostring(#zw:nodes())`, "0")

	// included again under the same id: the module's objects are back in the registry
	runLua(t, engine, `sw7 = zw:node(7):switch()`)
	fz.push(`{"net":"dom","type":"value","node":7,"ep":0,"fn":"switch","value":1}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	expectLua(t, engine, `return tostring(_registry["zwave.dom.n7.switch"] == sw7 and sw7:getValue() == 1 and #zw:nodes() == 1)`, "true")
}

// Contract: inclusion modes, the S2 PIN answer and callbacks of queued calls.
func TestZWaveInclusionDskAndResults(t *testing.T) {
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `
		zw = ZWave.new("dom")
		zw:include():longRange()
		zw:onDsk(function(req) seen = req.dsk; req:pin("12345") end)
		zw:node(3):getParam(4, function(v, err) got = v; gotErr = err end)
	`)
	runDeferred(t, engine, fz, 2)
	if fz.calls[0] != "dom getParam" || fz.calls[1] != "dom include" || fz.args[1]["mode"] != "lr" {
		t.Fatalf("calls = %v %v", fz.calls, fz.args)
	}
	fz.push(`{"net":"dom","type":"dsk","req":"s2-1","dsk":"?????-12345-11111-22222-33333-44444-55555-66666"}`)
	fz.push(`{"net":"dom","type":"result","req":"` + fz.reqs[0] + `","ok":true,"value":10}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	if fz.calls[2] != "dom dsk" || fz.args[2]["pin"] != "12345" || fz.args[2]["req"] != "s2-1" {
		t.Fatalf("dsk answer = %v %v", fz.calls, fz.args)
	}
	expectLua(t, engine, `return tostring(got) .. tostring(gotErr) .. seen:sub(1, 5)`, "10nil?????")

	runLua(t, engine, `zw:onInclusion(function(state, info) inc = state .. " " .. tostring(info.node) .. " " .. tostring(info.reason) end)`)
	fz.push(`{"net":"dom","type":"inclusion","state":"s2_failed","node":6,"reason":"wrong PIN"}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	expectLua(t, engine, `return inc`, "s2_failed 6 wrong PIN")
}

// Contract: a raw frame from a node reaches onFrame, also for a class vclu does not know.
func TestZWaveRawFrames(t *testing.T) {
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `
		zw = ZWave.new("dom")
		frames = {}
		zw:node(9):onFrame(function(cc, cmd, payload, ep) table.insert(frames, cc .. ":" .. cmd .. ":" .. #payload .. ":" .. ep) end)
		zw:node(9):send(0x91, 0x01, {1, 2, 3})
	`)
	if fz.calls[0] != "dom send" || fz.args[0]["cc"] != float64(0x91) {
		t.Fatalf("send = %v %v", fz.calls, fz.args)
	}
	fz.push(`{"net":"dom","type":"frame","node":9,"ep":0,"cc":145,"cmd":2,"payload":[7,8]}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	expectLua(t, engine, `return frames[1]`, "145:2:2:0")
}

// Without the Go controller (MCP sandbox, tests) a module still loads and its objects work.
func TestZWaveWithoutController(t *testing.T) {
	engine := NewLuaEngine()
	t.Cleanup(func() { engine.Close() })
	runLua(t, engine, `
		local zw = ZWave.new("dom"):serial("/dev/ttyACM0")
		sw = zw:node(2):switch()
		sw:switchOn()
	`)
	expectLua(t, engine, `return tostring(sw:getValue())`, "1")
}
