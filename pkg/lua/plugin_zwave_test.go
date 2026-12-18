package lua

import (
	"strings"
	"testing"
	"time"
)

// zwavePluginEngine: a fake controller, a module's network "dom" and a plugin sandbox.
func zwavePluginEngine(t *testing.T, id, perms string) (*LuaEngine, *fakeZWave) {
	t.Helper()
	engine, fz := newZWaveEngine(t)
	runLua(t, engine, `zw = ZWave.new("dom"); ZWave.new("garage")`)
	if _, err := engine.Execute(`PluginSandbox:create("` + id + `", ` + perms + `)`); err != nil {
		t.Fatalf("sandbox create: %v", err)
	}
	return engine, fz
}

// Contract: without "zwave" a plugin gets no Z-Wave API, only an error saying what it needs.
func TestPluginZWaveNeedsPermission(t *testing.T) {
	engine, fz := zwavePluginEngine(t, "@t/zw", `{api = 2, modbus = true}`)
	r, e := runPlugin(t, engine, "@t/zw", `
		local ok, err = pcall(function() return ZWave.get("dom") end)
		return tostring(ok) .. "|" .. tostring(err)
	`)
	if e != "nil" || !strings.HasPrefix(r, "false|") || !strings.Contains(r, `ZWave needs "zwave"`) {
		t.Fatalf("without the permission: %q %s", r, e)
	}
	if r, _ := runPlugin(t, engine, "@t/zw", `return tostring(pcall(function() ZWave.x = 1 end))`); r != "false" {
		t.Errorf("ZWave writable: %s", r)
	}
	if fz.count() != 0 {
		t.Errorf("calls reached the controller: %v", fz.calls)
	}
}

// Contract: with "zwave" a plugin reaches networks through ZWave.get only, never the
// constructor, the transport, the region or internal fields; a network outside the grant is nil.
func TestPluginZWaveSubset(t *testing.T) {
	engine, _ := zwavePluginEngine(t, "@t/zw", `{api = 2, zwave = true, limits = {zwaveNetworks = {"dom"}}}`)
	runLua(t, engine, `zw:node(5)`)
	r, e := runPlugin(t, engine, "@t/zw", `
		local out = {}
		local function add(k, v) table.insert(out, k .. "=" .. tostring(v)) end
		add("new", pcall(function() return ZWave.new("x") end))
		add("_nets", pcall(function() return ZWave._nets end))
		local net = ZWave.get("dom")
		add("serial", net.serial)
		add("tcp", net.tcp)
		add("region", net.region)
		add("_nodes", net._nodes)
		add("_handlers", net._handlers)
		add("_pending", net._pending)
		add("name", net.name)
		add("same", ZWave.get("dom") == net)
		add("write", pcall(function() net.serial = function() end end))
		local node = net:node(5)
		add("node.net", node.net)
		add("node._frame", node._frame)
		add("node.id", node.id)
		add("dot", pcall(function() return net.node(5) end))
		add("garage", ZWave.get("garage"))
		add("missing", ZWave.get("nowhere"))
		return table.concat(out, " ")
	`)
	want := "new=false _nets=false serial=nil tcp=nil region=nil _nodes=nil _handlers=nil _pending=nil name=dom same=true " +
		"write=false node.net=nil node._frame=nil node.id=5 dot=false garage=nil missing=nil"
	if e != "nil" || r != want {
		t.Fatalf("plugin sees\n%s (%s)\nwant\n%s", r, e, want)
	}
	// every network without a list
	engine2, _ := zwavePluginEngine(t, "@t/all", `{api = 2, zwave = true}`)
	if r, e := runPlugin(t, engine2, "@t/all", `return tostring(ZWave.get("garage") ~= nil)`); r != "true" {
		t.Errorf("no list: %s %s", r, e)
	}
}

// Contract: send, include, parameters and the S2 PIN go through; bad bytes are refused in Lua.
func TestPluginZWaveCommands(t *testing.T) {
	engine, fz := zwavePluginEngine(t, "@t/zw", `{api = 2, zwave = true}`)
	runLua(t, engine, `zw:node(5)`) // the module knows the node
	if r, _ := runPlugin(t, engine, "@t/zw", `return tostring(ZWave.get("dom"):node(77))`); r != "nil" {
		t.Fatalf("plugin made node 77: %s", r)
	}
	mustLua(t, engine, `tostring(zw._nodes[77])`, "nil")
	if r, e := runPlugin(t, engine, "@t/zw", `
		local p = Plugin:new("zw")
		local net = ZWave.get("dom")
		p.log = {}
		net:node(5):send(0x25, 0x01, {0xFF}, function(v, err) table.insert(p.log, "sent " .. tostring(v) .. " " .. tostring(err)) end)
		net:node(5):getParam(3, function(v) table.insert(p.log, "param " .. tostring(v)) end)
		net:include():insecure()
		net:onDsk(function(req) table.insert(p.log, "dsk " .. req.dsk:sub(1, 5)); req:pin("12345") end)
		net:onIncluded(function(node) table.insert(p.log, "included " .. node.id .. " " .. tostring(node.net)) end)
		local bad = {}
		for _, payload in ipairs({ {256}, {"x"}, {1.5}, "ff" }) do
			table.insert(bad, tostring(pcall(function() net:node(5):send(1, 1, payload) end)))
		end
		table.insert(bad, tostring(pcall(function() net:node(5):send(0x100, 1) end)))
		table.insert(bad, tostring(pcall(function() net:node(5):send(1, 1, {}, "cb") end)))
		return table.concat(bad, ",")
	`); e != "nil" || r != "false,false,false,false,false,false" {
		t.Fatalf("plugin: %q %s", r, e)
	}
	runDeferred(t, engine, fz, 3)
	if strings.Join(fz.calls, ",") != "dom send,dom getParam,dom include" || fz.args[2]["mode"] != "insecure" {
		t.Fatalf("calls %v %v", fz.calls, fz.args)
	}
	if p := fz.args[0]["payload"].([]any); len(p) != 1 || p[0] != float64(0xFF) || fz.args[0]["cc"] != float64(0x25) {
		t.Fatalf("send args %v", fz.args[0])
	}
	fz.push(`{"net":"dom","type":"result","req":"` + fz.reqs[0] + `","ok":true}`)
	fz.push(`{"net":"dom","type":"result","req":"` + fz.reqs[1] + `","ok":true,"value":10}`)
	fz.push(`{"net":"dom","type":"dsk","req":"s2-1","dsk":"12345-11111"}`)
	fz.push(`{"net":"dom","type":"included","node":6}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	mustLua(t, engine, `table.concat(Plugin._lookup("@t/zw").log, ";")`, "sent nil nil;param 10;dsk 12345;included 6 nil")
	if fz.calls[3] != "dom dsk" || fz.args[3]["pin"] != "12345" {
		t.Errorf("pin: %v %v", fz.calls, fz.args)
	}
}

// Contract: a node's objects reach a plugin read-only (decision 0004), and a plugin creates none.
func TestPluginZWaveObjectsReadOnly(t *testing.T) {
	engine, fz := zwavePluginEngine(t, "@t/zw", `{api = 2, zwave = true}`)
	runLua(t, engine, `lamp = zw:node(5):switch(); lamp:switchOn(); zw:node(5):endpoint(2):switch()`)
	calls := fz.count()
	r, e := runPlugin(t, engine, "@t/zw", `
		local node = ZWave.get("dom"):node(5)
		local sw = node:switch()
		local out = { tostring(sw:getValue()) }
		table.insert(out, tostring(pcall(function() sw:switchOff() end)))
		table.insert(out, tostring(pcall(function() sw._state = 0 end)))
		table.insert(out, tostring(node:sensor("temperature")))
		table.insert(out, tostring(node:endpoint(2):switch() ~= nil))
		table.insert(out, tostring(node:battery()))
		return table.concat(out, " ")
	`)
	if e != "nil" || r != "1 false false nil true nil" {
		t.Fatalf("plugin: %q %s", r, e)
	}
	mustLua(t, engine, `tostring(lamp:getValue()) .. tostring(_registry["zwave.dom.n5.sensor.temperature"])`, "1nil")
	if fz.count() != calls {
		t.Errorf("the plugin sent a command through an object: %v", fz.calls)
	}
}

// Contract: a stopped plugin's handlers and pending callbacks are dropped and never run;
// its handles refuse.
func TestPluginZWaveStoppedPlugin(t *testing.T) {
	engine, fz := zwavePluginEngine(t, "@t/zw", `{api = 2, zwave = true}`)
	runLua(t, engine, `seen = {}; zw:node(9):onFrame(function(cc) table.insert(seen, "module " .. cc) end)`)
	if _, e := runPlugin(t, engine, "@t/zw", `
		__zw = ZWave.get("dom")
		__zw:node(9):onFrame(function(cc) seen_by_plugin = true end)
		__zw:onIncluded(function() seen_by_plugin = true end)
		__zw:node(9):getParam(1, function() seen_by_plugin = true end)
	`); e != "nil" {
		t.Fatal(e)
	}
	r, _ := runPlugin(t, engine, "@t/zw", `return tostring(__zw ~= nil)`)
	if r != "true" {
		t.Fatal("handle not kept")
	}
	runLua(t, engine, `__env = PluginSandbox.sandboxes["@t/zw"].environment; __old = __env.__zw; PluginSandbox:cleanup("@t/zw")`)
	mustLua(t, engine, `#zw:node(9)._frame .. " " .. #(zw._handlers.included or {}) .. " " .. tostring(next(zw._pending))`, "1 0 nil")
	fz.push(`{"net":"dom","type":"frame","node":9,"ep":0,"cc":145,"cmd":2,"payload":[]}`)
	fz.push(`{"net":"dom","type":"included","node":10}`)
	fz.push(`{"net":"dom","type":"result","req":"` + fz.reqs[0] + `","ok":true,"value":1}`)
	runLua(t, engine, `ZWave.pollEvents()`)
	mustLua(t, engine, `table.concat(seen, ",") .. " " .. tostring(__env.seen_by_plugin)`, "module 145 nil")
	got, err := engine.Execute(`local ok, e = pcall(function() __old:node(9):send(1, 1) end) return tostring(ok) .. " " .. tostring(e)`)
	if err != nil || !strings.Contains(got, "false") || !strings.Contains(got, "disabled") {
		t.Errorf("a stopped plugin's handle: %q %v", got, err)
	}
}

// A plugin's Z-Wave handler runs on the plugin's budget: a loop stops there and the module's
// handler after it still runs.
func TestPluginZWaveHandlerOnBudget(t *testing.T) {
	engine, fz := zwavePluginEngine(t, "@t/zw", `{api = 2, zwave = true}`)
	engine.SetPluginTimeBudget(300*time.Millisecond, time.Second)
	runLua(t, engine, `zw:node(9)`)
	if _, e := runPlugin(t, engine, "@t/zw", `ZWave.get("dom"):node(9):onFrame(function() while true do end end)`); e != "nil" {
		t.Fatal(e)
	}
	runLua(t, engine, `after = 0; zw:node(9):onFrame(function() after = after + 1 end)`)
	fz.push(`{"net":"dom","type":"frame","node":9,"ep":0,"cc":1,"cmd":1,"payload":[]}`)
	start := time.Now()
	runLua(t, engine, `ZWave.pollEvents()`)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("stopped after %v", d)
	}
	mustLua(t, engine, `tostring(after)`, "1")
	if u := engine.PluginUsage()["@t/zw"]; u.Overruns != 1 {
		t.Errorf("usage %+v, want one overrun", u)
	}
}
