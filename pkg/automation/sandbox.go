package automation

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// Limits of one automation. Everything the code allocates is counted (see check.go); what it
// keeps between runs is measured after each run.
const (
	maxStringBytes    = 4096
	maxTableIndexJump = 1024
	maxAllocsPerRun   = 20000
	maxLiveBytes      = 512 * 1024
	maxRunTime        = 200 * time.Millisecond
	callStackSize     = 64
	registrySize      = 1024
	registryMax       = 4096
)

// sandbox is one automation's Lua state, built from nothing: no library is opened, every name
// in its environment is set here.
type sandbox struct {
	L      *lua.LState
	allocs int
}

func newSandbox() *sandbox {
	L := lua.NewState(lua.Options{
		SkipOpenLibs:        true,
		CallStackSize:       callStackSize,
		RegistrySize:        registrySize,
		RegistryMaxSize:     registryMax,
		MinimizeStackMemory: true,
	})
	s := &sandbox{L: L}
	s.buildEnv()
	return s
}

func (s *sandbox) close() { s.L.Close() }

// count adds n to this run's allocations and stops the run past the limit.
func (s *sandbox) count(L *lua.LState, n int) {
	s.allocs += n
	if s.allocs > maxAllocsPerRun {
		L.RaiseError("automation uses too much memory in one run")
	}
}

func (s *sandbox) set(name string, fn lua.LGFunction) {
	s.L.SetGlobal(name, s.L.NewFunction(fn))
}

func (s *sandbox) buildEnv() {
	L := s.L
	s.set(fnConcat, s.concat)
	s.set(fnSetField, s.setField)
	s.set(fnNewTable, func(L *lua.LState) int { s.count(L, 1+L.CheckTable(1).Len()); return 1 })
	s.set(fnNewFunc, func(L *lua.LState) int { s.count(L, 1); return 1 })

	s.set("type", func(L *lua.LState) int {
		L.Push(lua.LString(typeName(L.CheckAny(1))))
		return 1
	})
	s.set("tostring", func(L *lua.LState) int {
		v := toString(L.CheckAny(1))
		s.count(L, 1+len(v)/64)
		L.Push(lua.LString(v))
		return 1
	})
	s.set("tonumber", func(L *lua.LState) int {
		switch v := L.CheckAny(1).(type) {
		case lua.LNumber:
			L.Push(v)
		case lua.LString:
			if n, err := parseNumber(string(v)); err == nil {
				L.Push(lua.LNumber(n))
				return 1
			}
			L.Push(lua.LNil)
		default:
			L.Push(lua.LNil)
		}
		return 1
	})
	s.set("pairs", func(L *lua.LState) int {
		t := L.CheckTable(1)
		L.Push(L.NewFunction(func(L *lua.LState) int {
			k, v := t.Next(L.Get(2))
			if k == lua.LNil {
				return 0
			}
			L.Push(k)
			L.Push(v)
			return 2
		}))
		L.Push(t)
		L.Push(lua.LNil)
		return 3
	})
	s.set("ipairs", func(L *lua.LState) int {
		t := L.CheckTable(1)
		L.Push(L.NewFunction(func(L *lua.LState) int {
			i := L.CheckInt(2) + 1
			v := t.RawGetInt(i)
			if v == lua.LNil {
				return 0
			}
			L.Push(lua.LNumber(i))
			L.Push(v)
			return 2
		}))
		L.Push(t)
		L.Push(lua.LNumber(0))
		return 3
	})
	s.set("select", func(L *lua.LState) int {
		n := L.GetTop() - 1
		if L.Get(1) == lua.LString("#") {
			L.Push(lua.LNumber(n))
			return 1
		}
		i := L.CheckInt(1)
		if i < 1 || i > n {
			return 0
		}
		return n - i + 1
	})
	s.set("error", func(L *lua.LState) int {
		L.RaiseError("%s", toString(L.Get(1)))
		return 0
	})
	s.set("assert", func(L *lua.LState) int {
		if !lua.LVAsBool(L.Get(1)) {
			msg := "assertion failed"
			if L.GetTop() > 1 {
				msg = toString(L.Get(2))
			}
			L.RaiseError("%s", msg)
		}
		return L.GetTop()
	})

	L.SetGlobal("math", s.mathLib())
	L.SetGlobal("string", s.stringLib())
	L.SetGlobal("table", s.tableLib())
	// ("x"):upper() looks methods up in this automation's own string table.
	mt := L.NewTable()
	mt.RawSetString("__index", L.GetGlobal("string"))
	L.SetMetatable(lua.LString(""), mt)
}

// concat is a .. b; the only way code can make a longer string.
func (s *sandbox) concat(L *lua.LState) int {
	a, b := L.Get(1), L.Get(2)
	if !isConcatable(a) || !isConcatable(b) {
		L.RaiseError("cannot join %s and %s", typeName(a), typeName(b))
	}
	as, bs := lua.LVAsString(a), lua.LVAsString(b)
	n := len(as) + len(bs)
	if n > maxStringBytes {
		L.RaiseError("text longer than %d bytes", maxStringBytes)
	}
	s.count(L, 1+n/64)
	L.Push(lua.LString(as + bs))
	return 1
}

// setField is t[k] = v; a new key counts as an allocation.
func (s *sandbox) setField(L *lua.LState) int {
	t, ok := L.Get(1).(*lua.LTable)
	if !ok {
		L.RaiseError("cannot set a field of %s", typeName(L.Get(1)))
	}
	k, v := L.Get(2), L.Get(3)
	switch k := k.(type) {
	case *lua.LNilType:
		L.RaiseError("table key is nil")
	case lua.LNumber:
		if math.IsNaN(float64(k)) {
			L.RaiseError("table key is NaN")
		}
		// A whole-number key past the end fills the gap with nils in gopher-lua.
		if i := float64(k); i == math.Trunc(i) && i >= 1 && i < float64(lua.MaxArrayIndex) {
			if gap := int(i) - t.MaxN() - 1; gap > 0 {
				if i > maxTableIndexJump {
					L.RaiseError("table index %d is too far past the end (%d)", int(i), t.MaxN())
				}
				s.count(L, gap)
			}
		}
	}
	if v != lua.LNil && t.RawGet(k) == lua.LNil {
		s.count(L, 1)
	}
	t.RawSet(k, v)
	return 0
}

func isConcatable(v lua.LValue) bool {
	switch v.(type) {
	case lua.LString, lua.LNumber:
		return true
	}
	return false
}

func (s *sandbox) lib(fns map[string]lua.LGFunction) *lua.LTable {
	t := s.L.NewTable()
	for name, fn := range fns {
		t.RawSetString(name, s.L.NewFunction(fn))
	}
	return t
}

func (s *sandbox) mathLib() *lua.LTable {
	num := func(f func(float64) float64) lua.LGFunction {
		return func(L *lua.LState) int {
			L.Push(lua.LNumber(f(float64(L.CheckNumber(1)))))
			return 1
		}
	}
	t := s.lib(map[string]lua.LGFunction{
		"abs":   num(math.Abs),
		"ceil":  num(math.Ceil),
		"floor": num(math.Floor),
		"sqrt":  num(math.Sqrt),
		"fmod": func(L *lua.LState) int {
			L.Push(lua.LNumber(math.Mod(float64(L.CheckNumber(1)), float64(L.CheckNumber(2)))))
			return 1
		},
		"min": func(L *lua.LState) int { return minMax(L, -1) },
		"max": func(L *lua.LState) int { return minMax(L, 1) },
	})
	t.RawSetString("huge", lua.LNumber(math.Inf(1)))
	t.RawSetString("pi", lua.LNumber(math.Pi))
	return t
}

func minMax(L *lua.LState, sign float64) int {
	best := float64(L.CheckNumber(1))
	for i := 2; i <= L.GetTop(); i++ {
		if v := float64(L.CheckNumber(i)); (v-best)*sign > 0 {
			best = v
		}
	}
	L.Push(lua.LNumber(best))
	return 1
}

// stringLib has no patterns: a pattern can take long inside Go, where the deadline is not seen.
func (s *sandbox) stringLib() *lua.LTable {
	str := func(f func(string) string) lua.LGFunction {
		return func(L *lua.LState) int {
			v := f(L.CheckString(1))
			s.count(L, 1+len(v)/64)
			L.Push(lua.LString(v))
			return 1
		}
	}
	return s.lib(map[string]lua.LGFunction{
		"len":   func(L *lua.LState) int { L.Push(lua.LNumber(len(L.CheckString(1)))); return 1 },
		"lower": str(strings.ToLower),
		"upper": str(strings.ToUpper),
		"sub": func(L *lua.LState) int {
			v := L.CheckString(1)
			from, to := strIndex(len(v), L.CheckInt(2), true), strIndex(len(v), L.OptInt(3, -1), false)
			if from >= len(v) || to <= from {
				L.Push(lua.LString(""))
			} else {
				L.Push(lua.LString(v[from:to]))
			}
			return 1
		},
		"find": func(L *lua.LState) int {
			v, sub := L.CheckString(1), L.CheckString(2)
			from := strIndex(len(v), L.OptInt(3, 1), true)
			if from > len(v) {
				L.Push(lua.LNil)
				return 1
			}
			i := strings.Index(v[from:], sub)
			if i < 0 {
				L.Push(lua.LNil)
				return 1
			}
			L.Push(lua.LNumber(from + i + 1))
			L.Push(lua.LNumber(from + i + len(sub)))
			return 2
		},
		"rep": func(L *lua.LState) int {
			v, n := L.CheckString(1), L.CheckInt(2)
			if n <= 0 {
				L.Push(lua.LString(""))
				return 1
			}
			if len(v)*n > maxStringBytes || n > maxStringBytes {
				L.RaiseError("text longer than %d bytes", maxStringBytes)
			}
			s.count(L, 1+len(v)*n/64)
			L.Push(lua.LString(strings.Repeat(v, n)))
			return 1
		},
		"format": s.format,
	})
}

func strIndex(n, i int, start bool) int {
	if i < 0 {
		i = n + i + 1
	}
	if start {
		i--
	}
	if i < 0 {
		i = 0
	}
	if i > n {
		i = n
	}
	return i
}

// format takes %s, %d, %%, and %.Nf with N up to 6; nothing that can grow without bound.
func (s *sandbox) format(L *lua.LState) int {
	f := L.CheckString(1)
	var b strings.Builder
	arg := 2
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			b.WriteByte(f[i])
			continue
		}
		i++
		if i >= len(f) {
			L.RaiseError("format ends with %%")
		}
		prec := -1
		if f[i] == '.' && i+2 < len(f) && f[i+1] >= '0' && f[i+1] <= '6' && f[i+2] == 'f' {
			prec = int(f[i+1] - '0')
			i += 2
		}
		switch f[i] {
		case '%':
			b.WriteByte('%')
			continue
		case 's':
			b.WriteString(toString(L.Get(arg)))
		case 'd':
			fmt.Fprintf(&b, "%d", int64(L.CheckNumber(arg)))
		case 'f':
			if prec < 0 {
				prec = 6
			}
			fmt.Fprintf(&b, "%.*f", prec, float64(L.CheckNumber(arg)))
		default:
			L.RaiseError("format supports %%s, %%d, %%f, %%.Nf and %%%%")
		}
		arg++
		if b.Len() > maxStringBytes {
			L.RaiseError("text longer than %d bytes", maxStringBytes)
		}
	}
	s.count(L, 1+b.Len()/64)
	L.Push(lua.LString(b.String()))
	return 1
}

func (s *sandbox) tableLib() *lua.LTable {
	return s.lib(map[string]lua.LGFunction{
		"insert": func(L *lua.LState) int {
			t := L.CheckTable(1)
			s.count(L, 1)
			switch L.GetTop() {
			case 2:
				t.Append(L.Get(2))
			case 3:
				pos := L.CheckInt(2)
				if pos < 1 || pos > t.MaxN()+1 {
					L.RaiseError("position out of range")
				}
				t.Insert(pos, L.Get(3))
			default:
				L.RaiseError("insert takes a table, an optional position and a value")
			}
			return 0
		},
		"remove": func(L *lua.LState) int {
			t := L.CheckTable(1)
			if t.Len() == 0 {
				return 0
			}
			L.Push(t.Remove(L.OptInt(2, t.Len())))
			return 1
		},
		"concat": func(L *lua.LState) int {
			t := L.CheckTable(1)
			sep := L.OptString(2, "")
			n := 0
			parts := make([]string, 0, t.Len())
			for i := 1; i <= t.Len(); i++ {
				v := t.RawGetInt(i)
				if !isConcatable(v) {
					L.RaiseError("table.concat: element %d is %s", i, typeName(v))
				}
				p := lua.LVAsString(v)
				n += len(p) + len(sep)
				if n > maxStringBytes {
					L.RaiseError("text longer than %d bytes", maxStringBytes)
				}
				parts = append(parts, p)
			}
			s.count(L, 1+n/64)
			L.Push(lua.LString(strings.Join(parts, sep)))
			return 1
		},
	})
}

// typeName hides that handles are userdata.
func typeName(v lua.LValue) string {
	if _, ok := v.(*lua.LUserData); ok {
		return "device"
	}
	return v.Type().String()
}

func toString(v lua.LValue) string {
	switch v := v.(type) {
	case *lua.LUserData:
		if h, ok := v.Value.(*handle); ok {
			return h.name
		}
		return "device"
	case *lua.LTable:
		return "table"
	case *lua.LFunction:
		return "function"
	}
	return v.String()
}

func parseNumber(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, nil
	}
	n, err := strconv.ParseInt(s, 0, 64)
	return float64(n), err
}

// run calls fn with a deadline and a fresh allocation count, and reports an error instead of
// panicking.
func (s *sandbox) run(fn *lua.LFunction, args ...lua.LValue) (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), maxRunTime)
	defer cancel()
	s.L.SetContext(ctx)
	defer s.L.RemoveContext()
	s.allocs = 0
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("automation failed: %v", r)
		}
	}()
	if err = s.L.CallByParam(lua.P{Fn: fn, NRet: 0, Protect: true}, args...); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("automation ran longer than %s", maxRunTime)
		}
		return cleanError(err)
	}
	return nil
}

// cleanError keeps the message and the line, without Go's stack trace.
func cleanError(err error) error {
	if le, ok := err.(*lua.ApiError); ok {
		msg := le.Object.String()
		return fmt.Errorf("%s", msg)
	}
	return err
}

// liveBytes estimates what the automation keeps between runs: everything reachable from its
// globals and the functions vclu holds for it. It stops counting at limit.
func liveBytes(roots []lua.LValue, limit int) int {
	seen := map[lua.LValue]bool{}
	total := 0
	var walk func(v lua.LValue)
	walk = func(v lua.LValue) {
		if total > limit {
			return
		}
		switch v := v.(type) {
		case lua.LString:
			total += 16 + len(v)
		case *lua.LTable:
			if seen[v] {
				return
			}
			seen[v] = true
			total += 64
			v.ForEach(func(k, val lua.LValue) {
				total += 32
				walk(k)
				walk(val)
			})
		case *lua.LFunction:
			if seen[v] {
				return
			}
			seen[v] = true
			total += 64
			if v.IsG {
				return
			}
			for _, uv := range v.Upvalues {
				total += 16
				walk(uv.Value())
			}
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return total
}
