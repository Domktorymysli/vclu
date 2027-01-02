package lua

import (
	"strings"
	"testing"
	"time"
)

// Colour lights of a CLU Z-Wave (#524): Fibaro RGBW (class 62), only four channels by set,
// and Grenton's LED v2 (class 70), LEDRGB's functions under other numbers. Numbers from
// Object Manager's device-interfaces, not checked on hardware.
func zwaveColorEngine(t *testing.T) (*LuaEngine, *sentCommands) {
	t.Helper()
	engine, sent := zwaveEngine(t)
	mustExec(t, engine, `
		rgbw = RemoteZWaveRGBW:new(CLU212345678, "ZWA0020", "rgbw")
		rgb = RemoteZWaveRGB:new(CLU212345678, "ZWA0021", "rgb")
		registerObject("CLU212345678.ZWA0020", rgbw)
		registerObject("CLU212345678.ZWA0021", rgb)
		function channels(r, g, b, w)
			report({{"ZWA0020", 0}, {"ZWA0020", 1}, {"ZWA0020", 2}, {"ZWA0020", 3}}, r, g, b, w)
		end
		function state()
			local r, g, b = rgbw:getColor()
			return string.format("%s %s,%s,%s w%s", tostring(rgbw:getBrightness()), tostring(r), tostring(g), tostring(b), tostring(rgbw:getWhite()))
		end`)
	return engine, sent
}

// all is the one message that sets the four channels.
func all(r, g, b, w string) string {
	return "(function() ZWA0020:set(0, " + r + ") ZWA0020:set(1, " + g + ") ZWA0020:set(2, " + b + ") ZWA0020:set(3, " + w + ") end)()"
}

func TestZWaveRGBWCommands(t *testing.T) {
	for _, c := range []struct{ name, before, stmt, sent, state string }{
		{"first on is white", ``, `rgbw:switchOn()`, all("0", "0", "0", "255"), "100 0,0,0 w255"},
		{"off with nothing known", ``, `rgbw:switchOff()`, all("0", "0", "0", "0"), "0 nil,nil,nil w0"},
		{"first colour", ``, `rgbw:setColor(0, 0, 255)`, "(function() ZWA0020:set(0, 0) ZWA0020:set(1, 0) ZWA0020:set(2, 255) end)()", "100 0,0,255 w0"},
		{"off", `channels(255, 0, 0, 40)`, `rgbw:switchOff()`, all("0", "0", "0", "0"), "0 255,0,0 w0"},
		{"on again", `channels(128, 64, 0, 40) rgbw:switchOff()`, `rgbw:switchOn()`, all("128", "64", "0", "40"), "50 255,128,0 w40"},
		{"on after off at the wall", `channels(0, 0, 128, 0) channels(0, 0, 0, 0)`, `rgbw:on()`, all("0", "0", "128", "0"), "50 0,0,255 w0"},
		{"on again, white alone", `channels(0, 0, 0, 40) rgbw:off()`, `rgbw:on()`, all("0", "0", "0", "40"), "16 0,0,0 w40"},
		{"toggle off", `channels(0, 0, 0, 40)`, `rgbw:toggle()`, all("0", "0", "0", "0"), "0 0,0,0 w0"},
		{"toggle on", `channels(0, 0, 0, 0)`, `rgbw:toggle()`, all("0", "0", "0", "255"), "100 0,0,0 w255"},
		{"brightness of the colour", `channels(255, 0, 100, 40)`, `rgbw:setBrightness(50)`, "(function() ZWA0020:set(0, 128) ZWA0020:set(1, 0) ZWA0020:set(2, 50) end)()", "50 255,0,100 w40"},
		{"brightness of the white", `channels(0, 0, 0, 255)`, `rgbw:setBrightness(50)`, "ZWA0020:set(3, 128)", "50 0,0,0 w128"},
		{"brightness from off", `channels(255, 0, 0, 40) rgbw:off()`, `rgbw:setBrightness(20)`, all("51", "0", "0", "40"), "20 255,0,0 w40"},
		{"brightness 0 puts the white out too", `channels(255, 0, 0, 40)`, `rgbw:setBrightness(0)`, all("0", "0", "0", "0"), "0 255,0,0 w0"},
		{"colour at the brightness now", `channels(128, 0, 0, 0)`, `rgbw:setColor(0, 255, 0)`, "(function() ZWA0020:set(0, 0) ZWA0020:set(1, 128) ZWA0020:set(2, 0) end)()", "50 0,255,0 w0"},
		{"black puts the colour out", `channels(255, 0, 0, 40)`, `rgbw:setColor(0, 0, 0)`, "(function() ZWA0020:set(0, 0) ZWA0020:set(1, 0) ZWA0020:set(2, 0) end)()", "16 0,0,0 w40"},
		{"white", `channels(255, 0, 0, 0)`, `rgbw:setWhite(300)`, "ZWA0020:set(3, 255)", "100 255,0,0 w255"},
		{"ramp", `channels(0, 0, 0, 10)`, `rgbw:setWhite(20, 500)`, "(function() ZWA0020:set(8, 500) ZWA0020:set(3, 20) end)()", "8 0,0,0 w20"},
		{"hex", `channels(0, 0, 0, 0)`, `rgbw:setRGB("#800000")`, "(function() ZWA0020:set(0, 128) ZWA0020:set(1, 0) ZWA0020:set(2, 0) end)()", "50 255,0,0 w0"},
		{"hue", `channels(255, 0, 0, 0)`, `rgbw:setHue(120)`, "(function() ZWA0020:set(0, 0) ZWA0020:set(1, 255) ZWA0020:set(2, 0) end)()", "100 0,255,0 w0"},
		{"saturation", `channels(0, 255, 0, 0)`, `rgbw:setSaturation(0.5)`, "(function() ZWA0020:set(0, 128) ZWA0020:set(1, 255) ZWA0020:set(2, 128) end)()", "100 128,255,128 w0"},
		// the red alone is not the brightness
		{"raw red", `channels(0, 255, 0, 0)`, `rgbw:set(0, 10)`, "ZWA0020:set(0, 10)", "100 0,255,0 w0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			engine, sent := zwaveColorEngine(t)
			mustExec(t, engine, c.before)
			sent.take()
			if got := try(t, engine, c.stmt); got != "ok" {
				t.Fatal(got)
			}
			if got := sent.take(); got != c.sent {
				t.Errorf("sent %q\nwant %q", got, c.sent)
			}
			if got := mustExec(t, engine, `return state()`); got != c.state {
				t.Errorf("state %q, want %q", got, c.state)
			}
		})
	}
}

// The value waits for all four channels, in any order and also over two sessions, and a
// colour change in one report is no moment of off.
func TestZWaveRGBWReports(t *testing.T) {
	engine, _ := zwaveColorEngine(t)
	got := mustExec(t, engine, `
		local out = { table.concat(rgbw:subscribeFeatures(), ",") }
		report({{"ZWA0020", 3}, {"ZWA0020", 1}}, 7, 64)
		out[#out + 1] = tostring(rgbw:getValue())
		report({{"ZWA0020", 2}, {"ZWA0020", 0}}, 0, 128)
		out[#out + 1] = state()
		local seen = {}
		rgbw:onChange(function(v) seen[#seen + 1] = tostring(v) end)
		channels(0, 255, 0, 7)
		out[#out + 1] = state() .. " changes " .. table.concat(seen, ",")
		channels(0, 0, 0, 51)
		out[#out + 1] = state()
		channels(0, 0, 0, 0)
		out[#out + 1] = state()
		return table.concat(out, "|")`)
	// out right after the white alone: one change, so the green stays what on brings back
	want := "0,1,2,3|nil|50 255,128,0 w7|100 0,255,0 w7 changes 1|20 0,0,0 w51|0 0,255,0 w0"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A colour dimmed to 1 % and back is the same colour, though the channels hardly tell it.
func TestZWaveRGBWKeepsColorWhenDim(t *testing.T) {
	engine, sent := zwaveColorEngine(t)
	mustExec(t, engine, `channels(255, 10, 80, 0) rgbw:setBrightness(1) channels(3, 0, 1, 0)`)
	sent.take()
	mustExec(t, engine, `rgbw:setBrightness(100)`)
	if got := sent.take(); !strings.Contains(got, "set(0, 255) ZWA0020:set(1, 10) ZWA0020:set(2, 80)") {
		t.Errorf("sent %q", got)
	}
}

// What the classes lack is refused before anything goes to the CLU: reading a missing
// feature can reset it.
func TestZWaveColorRefusals(t *testing.T) {
	engine, sent := zwaveColorEngine(t)
	for stmt, want := range map[string]string{
		`rgbw:get(4)`:          "has no feature 4",
		`rgbw:get(7)`:          "has no feature 7",
		`rgbw:get(15)`:         "has no feature 15",
		`rgbw:switchOn(5000)`:  "takes no time",
		`rgbw:switchOff(5000)`: "takes no time",
		`rgbw:toggle(5000)`:    "takes no time",
		`rgbw:dim(500)`:        "has no hold",
		`rgbw:setRGB("red")`:   "expected",
		`rgb:dim(500)`:         "has no hold",
		`rgb:setWhite(10)`:     "has no white",
		`rgb:get(14)`:          "has no feature 14",
		`rgb:get(15)`:          "has no feature 15",
	} {
		if got := try(t, engine, stmt); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %s", stmt, got, want)
		}
		if got := sent.take(); got != "" {
			t.Errorf("%s sent %q", stmt, got)
		}
	}
}

func TestZWaveRGBNumbers(t *testing.T) {
	engine, sent := zwaveColorEngine(t)
	for _, c := range []struct{ stmt, want string }{
		{`rgb:switchOn()`, "ZWA0021:execute(4, 0)"},
		{`rgb:switchOff()`, "ZWA0021:execute(5, 0)"},
		{`rgb:toggle()`, "ZWA0021:execute(6, 0)"},
		{`rgb:setBrightness(40)`, "ZWA0021:execute(0, 0.4)"},
		{`rgb:setHue(120)`, "ZWA0021:execute(1, 120)"},
		{`rgb:setSaturation(0.5)`, "ZWA0021:execute(2, 0.5)"},
		{`rgb:setRGB("#ff0000", 300)`, `ZWA0021:execute(3, "#ff0000", 300)`},
		{`report({{"ZWA0021", 0}, {"ZWA0021", 3}}, 1, "#00ff00") rgb:setColor(0, 0, 255)`, `ZWA0021:execute(3, "#0000ff")`},
		{`rgb:switchOff() rgb:switchOn()`, `ZWA0021:execute(5, 0);ZWA0021:execute(3, "#0000ff")`},
	} {
		if got := try(t, engine, c.stmt); got != "ok" {
			t.Errorf("%s: %s", c.stmt, got)
		}
		if got := sent.take(); got != c.want {
			t.Errorf("%s sent %q, want %q", c.stmt, got, c.want)
		}
	}
	if got := mustExec(t, engine, `return table.concat(rgb:subscribeFeatures(), ",")`); got != "0,3" {
		t.Errorf("subscribed features %s, want 0,3", got)
	}
}

// Home Assistant: rgbw for the Fibaro, rgb for Grenton's; a white alone comes as black and w.
func TestZWaveColorHomeAssistant(t *testing.T) {
	engine, sent := zwaveColorEngine(t)
	mustExec(t, engine, `P = {}
		HAStatePublisher.setup({ publish = function(self, topic, payload) P[topic] = payload; return true end })
		rgbw:expose()
		rgb:expose()
		channels(0, 0, 0, 0)
		function ha(id, payload) HACommands.handleExposedMessage("vclu/exposed/vclu/light/" .. id .. "/set", payload) end
		function discovery(id) for t, p in pairs(P) do if t:match("^homeassistant/light/.*" .. id .. "/config$") then return p end end end`)
	if got := mustExec(t, engine, `return discovery("clu212345678_zwa0020")`); !strings.Contains(got, `"rgbw"`) {
		t.Errorf("rgbw discovery %s", got)
	}
	if got := mustExec(t, engine, `return discovery("clu212345678_zwa0021")`); !strings.Contains(got, `"rgb"`) {
		t.Errorf("rgb discovery %s", got)
	}
	sent.take()
	mustExec(t, engine, `ha("clu212345678_zwa0020", '{"state":"ON","color":{"r":0,"g":0,"b":0,"w":128}}')`)
	if got := sent.take(); !strings.HasSuffix(got, ";ZWA0020:set(3, 128)") {
		t.Errorf("white alone sent %q", got)
	}
	if got := mustExec(t, engine, `return P["vclu/exposed/vclu/light/clu212345678_zwa0020/state"]`); got != `{"state":"ON","brightness":50,"color_mode":"rgbw","color":{"r":0,"g":0,"b":0,"w":128}}` {
		t.Errorf("state %s", got)
	}
	mustExec(t, engine, `ha("clu212345678_zwa0020", '{"state":"OFF"}')`)
	if got := sent.take(); got != all("0", "0", "0", "0") {
		t.Errorf("OFF sent %q", got)
	}
}

// A CLU reports the channels one by one, and a ramp through the values between: on after such an
// off brings back the light as it was, whoever switched it off.
func TestZWaveRGBWOffReportedByChannel(t *testing.T) {
	off := `channels(0, 0, 0, 40) channels(0, 0, 0, 0)`
	for name, before := range map[string]string{
		"off by vclu":             `channels(128, 64, 0, 40) rgbw:switchOff() channels(128, 64, 0, 40) ` + off,
		"off by vclu with a ramp": `channels(128, 64, 0, 40) rgbw:switchOff() channels(60, 30, 0, 20) channels(5, 2, 0, 1) ` + off,
		"off at the wall":         `channels(128, 64, 0, 40) channels(0, 64, 0, 40) ` + off,
		"set by vclu, then off":   `channels(0, 0, 255, 0) rgbw:setRGB("#804000") rgbw:setWhite(40) rgbw:switchOff() ` + off,
	} {
		t.Run(name, func(t *testing.T) {
			engine, sent := zwaveColorEngine(t)
			mustExec(t, engine, before)
			if got := mustExec(t, engine, `return state()`); got != "0 255,128,0 w0" {
				t.Errorf("off: %q, want the colour kept", got)
			}
			sent.take()
			mustExec(t, engine, `rgbw:switchOn()`)
			if got := sent.take(); got != all("128", "64", "0", "40") {
				t.Errorf("on sent %q", got)
			}
		})
	}
}

// A light dimmed at the wall and left so comes back dimmed, not as bright as it once was.
func TestZWaveRGBWKeepsTheSettledLight(t *testing.T) {
	engine, sent := zwaveColorEngine(t)
	mustExec(t, engine, `channels(255, 0, 0, 0) channels(51, 0, 0, 0)`)
	time.Sleep(2100 * time.Millisecond)
	mustExec(t, engine, `channels(20, 0, 0, 0) channels(0, 0, 0, 0)`)
	sent.take()
	mustExec(t, engine, `rgbw:switchOn()`)
	if got := sent.take(); got != all("51", "0", "0", "0") {
		t.Errorf("on sent %q, want the 20%% it was left at", got)
	}
}
