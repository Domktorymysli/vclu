package automation

import (
	"strings"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// runCode loads code as the top level of a sandbox and runs it once.
func runCode(t *testing.T, code string) error {
	t.Helper()
	proto, _, err := compile(code, "t")
	if err != nil {
		return err
	}
	s := newSandbox()
	defer s.close()
	return s.run(s.L.NewFunctionFromProto(proto))
}

func TestSandboxRefusesAtCheck(t *testing.T) {
	for name, code := range map[string]string{
		"while":         "while true do end",
		"repeat":        "repeat until false",
		"goto":          "::a:: goto a",
		"reserved name": "local __cat = 1",
		"reserved call": "__tset({}, 1, 2)",
		"reserved key":  "local t = {} t.__index = 1",
		"computed key":  "local k = 1e9 local t = {[k] = 1}",
		"huge key":      "local t = {[1e9] = 1}",
		"multi field":   "local t = {} t.a, t.b = 1, 2",
		"method def":    "local t = {} function t:f() end",
		"field def":     "local t = {} function t.f() end",
		"too long":      strings.Repeat("local a = 1\n", 2000),
		"deep":          "local a = " + strings.Repeat("{", 200) + strings.Repeat("}", 200),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := compile(code, "t")
			if err == nil {
				t.Fatalf("compiled: %s", code)
			}
		})
	}
}

func TestSandboxHasNoWayOut(t *testing.T) {
	for _, name := range []string{
		"os", "io", "debug", "load", "loadstring", "dofile", "loadfile", "require", "module",
		"package", "setmetatable", "getmetatable", "rawset", "rawget", "rawequal", "setfenv",
		"getfenv", "collectgarbage", "coroutine", "pcall", "xpcall", "newproxy", "unpack",
		"channel", "print", "_G", "_VERSION",
	} {
		t.Run(name, func(t *testing.T) {
			if err := runCode(t, "assert("+name+" == nil, 'found')"); err != nil {
				t.Fatalf("%s is reachable: %v", name, err)
			}
		})
	}
	for _, code := range []string{
		`assert(("x").rep == string.rep)`,
		`assert(string.gsub == nil and string.match == nil and string.gmatch == nil)`,
		`assert(string.dump == nil and string.char == nil and string.byte == nil)`,
	} {
		if err := runCode(t, code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
}

func TestSandboxStopsBombs(t *testing.T) {
	for name, code := range map[string]string{
		"endless for":      "for i = 1, 1e15 do end",
		"doubling":         `local s = "x" for i = 1, 40 do s = s .. s end`,
		"rep":              `local s = string.rep("x", 1e9)`,
		"method rep":       `local s = ("x"):rep(1e9)`,
		"format width":     `local s = string.format("%999999999d", 1)`,
		"sparse index":     "local t = {} t[1e7] = 1",
		"many keys":        "local t = {} for i = 1, 1e7 do t[i] = i end",
		"many tables":      "local x for i = 1, 1e7 do x = {x} end",
		"many closures":    "local f for i = 1, 1e7 do local g = f f = function() return g end end",
		"table.insert":     "local t = {} for i = 1, 1e7 do table.insert(t, i) end",
		"insert far":       "local t = {} table.insert(t, 1e9, 1)",
		"recursion":        "local function f() return 1 + f() end f()",
		"concat table":     `local t = {} for i = 1, 3000 do t[i] = "xx" end local s = table.concat(t)`,
		"endless iterator": "for x in function() return 1 end do end",
		"nested loops":     "for i = 1, 1e6 do for j = 1, 1e6 do end end",
		"upper copies":     `local s, t = string.rep("x", 4000), {} for i = 1, 19000 do t[i] = s:upper() end`,
		"tostring copies":  `local s, t = string.rep("x", 4000), {} for i = 1, 19000 do t[i] = tostring(s) end`,
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			err := runCode(t, code)
			if err == nil {
				t.Fatalf("ran to the end: %s", code)
			}
			if d := time.Since(start); d > 20*maxRunTime {
				t.Fatalf("took %s", d)
			}
		})
	}
}

func TestSandboxLiveMemory(t *testing.T) {
	proto, _, err := compile(`
		big = {}
		function grow()
			for i = 1, 5000 do big[#big + 1] = "0123456789abcdef" end
		end`, "t")
	if err != nil {
		t.Fatal(err)
	}
	s := newSandbox()
	defer s.close()
	if err := s.run(s.L.NewFunctionFromProto(proto)); err != nil {
		t.Fatal(err)
	}
	over := false
	for i := 0; i < 20 && !over; i++ {
		if err := s.run(s.L.GetGlobal("grow").(*lua.LFunction)); err != nil {
			t.Fatal(err)
		}
		over = liveBytes([]lua.LValue{s.L.G.Global}, maxLiveBytes) > maxLiveBytes
	}
	if !over {
		t.Fatal("growth across runs was not seen")
	}
}

func TestSandboxEverydayCode(t *testing.T) {
	code := `
		local t = {a = 1, "x", "y", [3] = "z"}
		t.b = 2
		t[#t + 1] = "w"
		table.insert(t, "v")
		assert(#t == 5, "len " .. #t)
		assert(table.concat(t, ",") == "x,y,z,w,v")
		local n = 0
		for k, v in pairs(t) do n = n + 1 end
		assert(n == 7)
		for i, v in ipairs(t) do assert(type(v) == "string") end
		local function fact(x) if x <= 1 then return 1 end return x * fact(x - 1) end
		assert(fact(5) == 120)
		assert(("Kuchnia"):upper() == "KUCHNIA")
		assert(string.format("%.1f °C, %d%%, %s", 21.46, 40, "ok") == "21.5 °C, 40%, ok")
		assert(string.find("salon lampa", "lampa") == 7)
		assert(string.sub("salon", 2, 3) == "al")
		assert(tonumber("12.5") == 12.5 and tonumber("x") == nil)
		assert(math.max(1, 5, 3) == 5 and math.floor(2.7) == 2)
		assert(select("#", 1, 2, 3) == 3)
		local msg = "temp " .. 21 .. " C"
		assert(msg == "temp 21 C")
	`
	if err := runCode(t, code); err != nil {
		t.Fatal(err)
	}
}

// A tail call would reuse its frame and run until the time limit, holding memory all along;
// as a plain call it stops at the stack limit at once.
func TestSandboxNoTailCalls(t *testing.T) {
	for name, code := range map[string]string{
		"tail":        "local function f(n) return f(n + 1) end f(1)",
		"tail vararg": "local function f(...) return f(1, ...) end f()",
		"mutual":      "local g local function f(n) return g(n) end g = function(n) return f(n + 1) end f(1)",
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			err := runCode(t, code)
			if err == nil || !strings.Contains(err.Error(), "stack") {
				t.Fatalf("not stopped by the stack: %v", err)
			}
			if d := time.Since(start); d > maxRunTime/2 {
				t.Fatalf("took %s", d)
			}
		})
	}
}
