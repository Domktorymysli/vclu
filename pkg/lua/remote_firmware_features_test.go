package lua

import (
	"strings"
	"testing"
)

// The CLU object's features by firmware: a 4.08 CLU stops at 23 (no BusVoltage 27), 5.15 at 35;
// the reported firmware goes before om.lua, an unknown one gets only what every firmware has.
func TestCLUFeaturesByFirmware(t *testing.T) {
	engine := newFirmwareEngine(t)
	for _, c := range []struct{ om, fw, want string }{
		{`{ type = "00000004", version = "00000198" }`, "nil", "0 17 23 -24 -27 -4 -14"},
		{"nil", `"04.08.05"`, "0 17 23 -24 -27 -4 -14"},
		{`{ type = "00000004", version = "00000198" }`, `"04.10.01"`, "0 17 23 24 -27 -4 -14"},
		{"nil", `"05.15.12-2607"`, "0 17 23 24 27 -36 -4 -14"},
		{"nil", `"05.04.01"`, "0 17 23 -24 -27"},
		{"nil", `"05.16.00"`, "0 17 23 24 27 -36"},
		{"nil", `"04.05.00"`, "0 17 -18"},
		{"nil", `"06.01.00"`, "0 17 -18"},
		{"nil", "nil", "0 17 -18 -27"},
	} {
		got := mustExec(t, engine, `
			local c = CLU_REMOTE:new(220000592, "192.168.0.5", EventBus:getShared())
			c._omFirmware = `+c.om+`
			c._firmware = `+c.fw+`
			local out = {}
			for _, i in ipairs({0, 17, 18, 23, 24, 27, 36, 4, 14}) do
				out[#out + 1] = (c:_lacksFeature(i) and "-" or "") .. i
			end
			return table.concat(out, " ")`)
		for _, w := range strings.Fields(c.want) {
			if !strings.Contains(" "+got+" ", " "+w+" ") {
				t.Errorf("om %s fw %s: %q lacks %q", c.om, c.fw, got, w)
			}
		}
	}
}

// A dashboard read of a feature the CLU's firmware lacks is never sent: 27 on a 4.x CLU
// (it reset the CLU on every read), while 23 and the uptime are asked.
func TestWireCLUFeatureOnFirmware4(t *testing.T) {
	engine := newFirmwareEngine(t)
	got := mustExec(t, engine, `
		for _, i in ipairs({27, 4, 23, 0}) do Wire.feature("CLU220000592", i)() end
		return sentLike("^CLU220000592:get")`)
	if got != "CLU220000592:get(23),CLU220000592:get(0)" {
		t.Errorf("asked %q", got)
	}
}

// Without om.lua's firmware a feature past FEATURES_ALL waits for get(17): asked on 5.x,
// not on 4.x, nor when the CLU does not answer.
func TestWireCLUFeatureAsksFirmwareFirst(t *testing.T) {
	for fw, want := range map[string]string{
		`"05.15.12-2607"`: "CLU220000592:get(17),CLU220000592:get(27)",
		`"04.08.05"`:      "CLU220000592:get(17)",
		"nil":             "CLU220000592:get(17)",
	} {
		engine := newFirmwareEngine(t)
		got := mustExec(t, engine, `
			CLU220000592._omFirmware = nil
			FW.version = `+fw+`
			Wire.feature("CLU220000592", 27)()
			Wire.feature("CLU220000592", 2)()
			return sentLike("^CLU220000592:get%(%d%d")`)
		if got != want {
			t.Errorf("firmware %s: asked %q, want %q", fw, got, want)
		}
	}
}

// A v1 thermostat (om.lua 3/197) has no CurrentTemp: get(14) is refused before anything is
// sent, from code and from a dashboard; v2 on 5.x reads it.
func TestThermostatV1RefusesCurrentTemp(t *testing.T) {
	engine := newFirmwareEngine(t)
	mustExec(t, engine, `CLU220000592._omFirmware = { type = "00000003", version = "00000197" }`)
	if got := try(t, engine, `TH:get(14)`); !strings.Contains(got, "has no feature 14") {
		t.Errorf("get(14) on v1: %s", got)
	}
	if got := try(t, engine, `TH:get(12)`); got != "ok" {
		t.Errorf("get(12) on v1: %s", got)
	}
	mustExec(t, engine, `Wire.feature("CLU220000592.THE0855", 14)()`)
	if got := mustExec(t, engine, `return sentLike("^THE0855")`); got != "THE0855:get(12)" {
		t.Errorf("sent %q", got)
	}

	mustExec(t, engine, `CLU220000592._omFirmware = nil; CLU220000592._firmware = "05.15.12-2607"`)
	if got := try(t, engine, `TH:get(14)`); got != "ok" {
		t.Errorf("get(14) on 5.x: %s", got)
	}
}

// Reads of several features of a CLU without a known firmware share one get(17); a CLU that
// did not answer is not asked again for FIRMWARE_RETRY_SECONDS, and the log says why.
func TestWireCLUFeatureFirmwareAskedOnce(t *testing.T) {
	engine := newFirmwareEngine(t)
	got := mustExec(t, engine, `
		CLU220000592._omFirmware = nil
		NOW = 1000
		os.time = function() return NOW end
		WARN = {}
		local logger = Logger:getShared()
		logger.warn = function(self, fmt, ...) WARN[#WARN + 1] = string.format(fmt, ...) end
		PENDING = {}
		__go_send_command_async = function(ip, script, id)
			SENT[#SENT + 1] = script
			PENDING[#PENDING + 1] = id
		end
		local reads = {}
		for _, i in ipairs({20, 23, 27}) do reads[#reads + 1] = Wire.feature("CLU220000592", i) end
		local function poll() for _, r in ipairs(reads) do r() end end
		poll()
		local asked = sentLike("^CLU220000592:get")
		-- the CLU stays silent
		for _, id in ipairs(PENDING) do __vclu_command_reply(id, nil, "timeout") end
		PENDING = {}
		NOW = NOW + Wire.refresh
		poll()
		local within = sentLike("^CLU220000592:get")
		NOW = NOW + CLU_REMOTE.FIRMWARE_RETRY_SECONDS
		poll()
		local after = sentLike("^CLU220000592:get")
		local said = 0
		for _, w in ipairs(WARN) do
			if w:match("did not report its firmware; feature 27 not read") then said = said + 1 end
		end
		return asked .. "|" .. within .. "|" .. after .. "|" .. said`)
	want := "CLU220000592:get(17)|CLU220000592:get(17)|CLU220000592:get(17),CLU220000592:get(17)|1"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
