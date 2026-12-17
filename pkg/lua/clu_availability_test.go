package lua

import (
	"encoding/json"
	"strings"
	"testing"
)

// A CLU with a synced light and a lamp not synced (its value never known), both exposed;
// CLU_DOWN makes it stop answering (commands fail, renewals get no answer).
const cluAvailabilitySetup = `
	__vclu_ip = "192.168.0.100"
	CLU_DOWN = false
	NOW = 1000
	CLU_REMOTE._now = function() return NOW end
	_avail = {}
	StateBus:getShared():on("availability_changed", function(d)
		table.insert(_avail, d.clu .. "=" .. tostring(d.available))
	end)
	__go_send_command = function(ip, script)
		if CLU_DOWN then return nil, "timeout" end
		local sid = script:match("clientRegister%('.-', %d+, (%d+),")
		if sid then
			return "clientReport:" .. sid .. ":{1}"
		end
		return "0"
	end
	__go_send_command_noreply = function(ip, script)
		if CLU_DOWN and script:match("^SYSTEM:clientRegister") then return false, "unreachable" end
		return true
	end
	CLU221000777 = CLU_REMOTE:new(221000777, "192.168.0.5", EventBus:getShared())
	LIGHT = RemoteSwitch:new(CLU221000777, "DOU0001", "light")
	LAMP = RemoteSwitch:new(CLU221000777, "DOU0002", "lamp")
	registerObject("CLU221000777.DOU0001", LIGHT)
	registerObject("CLU221000777.DOU0002", LAMP)
	RemoteSubscription.config.enabled = true
	RemoteSubscription.config.batchDelay = 0
	RemoteSubscription.config.whitelist = { ["CLU221000777.DOU0001"] = true }
	RemoteSubscription.activeSubscriptions = {}
	H = expose(LIGHT, "light", { path = "t:light" })
	expose(LAMP, "light", { path = "t:lamp" })
	EventBus:getShared().setTimeout = function(self, fn) fn() return 1 end
	function avail() local s = table.concat(_avail, ",") _avail = {} return s end
`

func cluAvailabilityEngine(t *testing.T) *LuaEngine {
	t.Helper()
	engine := NewLuaEngine()
	t.Cleanup(engine.Close)
	mustExec(t, engine, cluAvailabilitySetup)
	mustExec(t, engine, `RemoteSubscription.autoSubscribe()`)
	return engine
}

// A refresh the CLU does not take marks it offline and its objects unavailable, with one
// availability_changed; its next answer marks them available again.
func TestCluOfflineMarksUnavailable(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "true " {
		t.Fatalf("after subscribe: %q, want available and no event", got)
	}

	mustExec(t, engine, `CLU_DOWN = true RemoteSubscription.refreshAll()`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "false CLU221000777=false" {
		t.Errorf("after a failed refresh: %q", got)
	}

	// a report is an answer
	mustExec(t, engine, `CLU_DOWN = false
		for _, sub in pairs(RemoteSubscription.activeSubscriptions) do
			RemoteSubscription.handleReport(sub.cluIP, sub.sessionID, "{0}")
		end
		RemoteSubscription.autoSubscribe()`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "true CLU221000777=true" {
		t.Errorf("after the next answer: %q", got)
	}
}

// renew runs one renewal round at NOW (s), the CLU answering it or not.
const renewRound = `
	function renew(at, answered)
		NOW = at
		RemoteSubscription.refreshAll()
		if answered then
			for _, sub in pairs(RemoteSubscription.activeSubscriptions) do
				RemoteSubscription.applyRenewAnswer(sub.cluIP, sub.sessionID, {1})
			end
		end
	end`

// A renewal goes out without waiting: renewals still unanswered at the next one mark the CLU
// offline after OFFLINE_MISSES of them and OFFLINE_SECONDS without an answer. An answer brings it back.
func TestCluUnansweredRenewalMarksUnavailable(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	mustExec(t, engine, renewRound)
	mustExec(t, engine, `renew(1000) renew(1030) renew(1060)`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "true " {
		t.Fatalf("after two unanswered renewals: %q, want still available", got)
	}
	mustExec(t, engine, `renew(1090)`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "false CLU221000777=false" {
		t.Errorf("after three unanswered renewals in 90 s: %q", got)
	}
	mustExec(t, engine, `renew(1120, true)`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "true CLU221000777=true" {
		t.Errorf("after a renewal answer: %q", got)
	}
}

// A lost answer now and then (a renewal, a poll, a firmware check) never flips availability.
func TestCluSingleLostAnswerKeepsAvailable(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	mustExec(t, engine, renewRound)
	mustExec(t, engine, `
		renew(1000, true)
		for i = 1, 20 do
			renew(1000 + 60 * i)            -- lost
			renew(1030 + 60 * i, true)      -- answered
		end
		NOW = 3000
		CLU_DOWN = true
		CLU221000777:_checkFirmware(0)     -- lost firmware check
		CLU221000777:_unreachable()        -- lost poll
		CLU_DOWN = false
		CLU221000777:execute(0, "1")`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "true " {
		t.Errorf("single lost answers: %q, want available and no event", got)
	}
}

// Firmware checks the CLU does not answer mark it offline too, the same way.
func TestCluFailedFirmwareCheckMarksUnavailable(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	mustExec(t, engine, `CLU_DOWN = true
		for i = 0, 2 do NOW = 1100 + 30 * i CLU221000777:_checkFirmware(0) end`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable()) .. " " .. avail()`); got != "false CLU221000777=false" {
		t.Errorf("after failed firmware checks: %q", got)
	}
	mustExec(t, engine, `CLU_DOWN = false CLU221000777:execute(0, "1")`)
	if got := mustExec(t, engine, `return tostring(H:isAvailable())`); got != "true" {
		t.Errorf("after a command reply: %s", got)
	}
}

// Home Assistant: each CLU's availability is retained on vclu/clu/<serial>/availability and
// listed with vclu/status in the discovery of its objects (availability_mode all).
func TestHAPerCluAvailability(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	mustExec(t, engine, `
		_pub = {}
		_onConnect = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload, qos, retain)
				table.insert(_pub, { topic = topic, payload = payload, retain = retain })
			end,
			subscribe = function() end, unsubscribe = function() end,
			onConnect = function(self, fn) table.insert(_onConnect, fn) end,
		})
		function last(topic)
			local found
			for _, p in ipairs(_pub) do if p.topic == topic then found = p end end
			if not found then return "none" end
			return found.payload .. " " .. tostring(found.retain)
		end
		function discovery(id)
			for i = #_pub, 1, -1 do
				local p = _pub[i]
				if p.topic:match("^homeassistant/.*/" .. id .. "/config$") and p.payload ~= "" then return p.payload end
			end
		end`)
	const topic = "vclu/clu/CLU221000777/availability"
	if got := mustExec(t, engine, `return last("`+topic+`")`); got != "online true" {
		t.Errorf("at setup: %q, want online retained", got)
	}
	var d struct {
		AvailabilityTopic string              `json:"availability_topic"`
		Availability      []map[string]string `json:"availability"`
		Mode              string              `json:"availability_mode"`
	}
	if err := json.Unmarshal([]byte(mustExec(t, engine, `return discovery("t_light")`)), &d); err != nil {
		t.Fatal(err)
	}
	if d.AvailabilityTopic != "" || d.Mode != "all" || len(d.Availability) != 2 ||
		d.Availability[0]["topic"] != "vclu/status" || d.Availability[1]["topic"] != topic {
		t.Errorf("discovery availability: %+v", d)
	}

	mustExec(t, engine, `CLU_DOWN = true RemoteSubscription.refreshAll()`)
	if got := mustExec(t, engine, `return last("`+topic+`")`); got != "offline true" {
		t.Errorf("CLU down: %q, want offline retained", got)
	}
	mustExec(t, engine, `CLU_DOWN = false RemoteSubscription.autoSubscribe()`)
	if got := mustExec(t, engine, `return last("`+topic+`")`); got != "online true" {
		t.Errorf("CLU back: %q, want online retained", got)
	}

	// a reconnect publishes every CLU's availability again (a broker may have lost it)
	mustExec(t, engine, `_pub = {} for _, fn in ipairs(_onConnect) do fn() end`)
	if got := mustExec(t, engine, `return last("`+topic+`")`); got != "online true" {
		t.Errorf("after a reconnect: %q, want online retained", got)
	}

	// an object on no CLU keeps vclu/status alone
	mustExec(t, engine, `expose(VirtualSwitch:new("v"), "switch", { path = "t:virtual" })`)
	if got := mustExec(t, engine, `return discovery("t_virtual")`); !strings.Contains(got, `"availability_topic":"vclu/status"`) || strings.Contains(got, "availability_mode") {
		t.Errorf("virtual object discovery: %s", got)
	}
}

// Home Assistant: a value below 0 is unknown ("None") for every on/off type, never OFF.
func TestHAUnknownNotOff(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `
		_pub = {}
		HAStatePublisher.setup({
			publish = function(self, topic, payload) table.insert(_pub, { topic = topic, payload = payload }) end,
			subscribe = function() end, unsubscribe = function() end,
		})
		function state(id)
			local found
			for _, p in ipairs(_pub) do
				if p.topic:find("/" .. id .. "/state", 1, true) then found = p.payload end
			end
			return tostring(found)
		end`)
	for _, typ := range []string{"light", "dimmer", "fan", "switch", "binary_sensor"} {
		mustExec(t, engine, `local o = VirtualNumber:new("`+typ+`", { initial = 1 })
			expose(o, "`+typ+`", { path = "u:`+typ+`" })
			o:setValue(-1)`)
		if got := mustExec(t, engine, `return state("`+typ+`")`); got != "None" {
			t.Errorf("%s at -1: %q, want None", typ, got)
		}
	}
	// a temperature below 0 is a reading
	mustExec(t, engine, `local o = VirtualNumber:new("t", { initial = 1 })
		expose(o, "temperature", { path = "u:temp" })
		o:setValue(-4.5)`)
	if got := mustExec(t, engine, `return state("temp")`); got != "-4.5" {
		t.Errorf("temperature at -4.5: %q", got)
	}
}

// MCP: an object never reported has state null; every device says whether its CLU answers
// and when it last reported.
func TestMCPDeviceUnknownAndAvailable(t *testing.T) {
	engine := cluAvailabilityEngine(t)
	var lamp map[string]any
	if err := json.Unmarshal([]byte(mustExec(t, engine, `return MCP.get_device("t:lamp")`)), &lamp); err != nil {
		t.Fatal(err)
	}
	if v, ok := lamp["state"]; (ok && v != nil) || lamp["available"] != true {
		t.Errorf("unknown lamp: %v", lamp)
	}
	if _, ok := lamp["last_seen"]; ok {
		t.Errorf("never reported lamp has last_seen: %v", lamp)
	}

	mustExec(t, engine, `CLU_DOWN = true RemoteSubscription.refreshAll()`)
	var list []map[string]any
	if err := json.Unmarshal([]byte(mustExec(t, engine, `return MCP.list_devices("{}")`)), &list); err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if d["available"] != false {
			t.Errorf("CLU down: %v", d)
		}
		if d["path"] == "t:light" && (d["state"] != float64(1) || d["last_seen"] == nil) {
			t.Errorf("light keeps its last value and when it was seen: %v", d)
		}
	}
}
