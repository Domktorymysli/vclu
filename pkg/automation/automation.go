package automation

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/Domktorymysli/vclu/pkg/calendar"
)

// Limits of what one automation may hold and do.
const (
	maxDevices        = 30
	maxTimers         = 20
	maxSubs           = 20 // on() calls
	minAfter          = time.Second
	maxIntentsPerRun  = 20
	minEvery          = 5 * time.Second
	maxConsecutiveErr = 3
	maxPushesPerDay   = 20
)

// maxBusyPerMin is the time one automation's runs may take in a minute, all together: a run
// under maxRunTime is fine, but one that takes most of it on every change holds the others up.
var maxBusyPerMin = 10 * time.Second

// Value crosses the sandbox boundary: nil, bool, float64 or string.
type Value = any

// Spec is what an automation is: its code (which declares its devices with device()), who
// wrote it and when it ends.
type Spec struct {
	ID     string `json:"id"`
	Code   string `json:"-"`
	Ends   Ends   `json:"ends,omitzero"`
	Author string `json:"author,omitempty"`
	Text   string `json:"text,omitempty"`
	// NotifyOnRun: after each run that changed a device, a push to the author (from the app).
	NotifyOnRun bool `json:"notify_on_run,omitempty"`
	// Note is the author's note for this version of the code.
	Note string `json:"note,omitempty"`
	// RestoredFrom is the version this code was brought back from, 0 for new code.
	RestoredFrom int `json:"restored_from,omitempty"`
}

// Ends says when an automation stops waiting: after Runs runs of its triggers, or at At (unix
// seconds). Timers it started still run, so a restore() is not lost.
type Ends struct {
	Runs int   `json:"runs,omitempty"`
	At   int64 `json:"at,omitempty"`
}

// Intent is what a run asks for; the engine checks and carries it out after the run.
type Intent struct {
	Kind   string  `json:"kind"` // set, execute, notify
	Path   string  `json:"path,omitempty"`
	Value  Value   `json:"value,omitempty"`
	Method string  `json:"method,omitempty"`
	Args   []Value `json:"args,omitempty"`
	Text   string  `json:"text,omitempty"`
	// For notify: whose phone (the automation's author) and the title (its sentence).
	Author string `json:"-"`
	Title  string `json:"-"`
}

// handle is a device as the code sees it: an opaque value with nothing to index.
type handle struct {
	name, path string // name is the device's own, for messages
	methods    map[string]bool
	app        map[string]bool // methods the app offers too
	appSetMax  float64         // the app sets a level, 0 to this
	appSwitch  bool            // the app switches it on and off
	blocked    bool
}

type sub struct {
	h  *handle
	fn *lua.LFunction
}

type timerKind int

const (
	timerAfter timerKind = iota
	timerEvery
	timerAt
)

type timer struct {
	id    int
	auto  *automation
	kind  timerKind
	due   time.Time
	every time.Duration
	at    calendar.TimeOfDay
	label string
	fn    *lua.LFunction
	index int // in the heap; -1 when not scheduled
}

// automation is one loaded automation; only the engine goroutine touches it.
type automation struct {
	spec     Spec
	core     *core
	sb       *sandbox
	byPath   map[string]*handle
	subs     []sub
	phrases  []phraseTrigger
	declared []string // the phrases in its code
	timers   map[int]*timer
	loading  bool

	// one run
	intents []Intent
	overlay map[string]Value
	levels  map[string]string // access to each device, asked before the run's deadline

	// restore(): the value before this automation first changed a device, and what it set
	before  map[string]Value
	lastSet map[string]Value

	runs      int
	triggered bool // ends reached: no more triggers, only timers
	errors    int
	busy      time.Duration // its runs' time since busyFrom, a minute at most
	busyFrom  time.Time

	pushDay string // the day pushes counts, for maxPushesPerDay
	pushes  int
}

// load builds the sandbox and runs the top level, which declares devices and registers
// triggers. infos come from the host: devices it does not know are missing.
func (c *core) load(spec Spec, infos map[string]DeviceInfo) (*automation, error) {
	proto, decl, err := compile(spec.Code, spec.ID)
	if err != nil {
		return nil, err
	}
	a := &automation{
		spec: spec, core: c, sb: newSandbox(),
		byPath: map[string]*handle{}, timers: map[int]*timer{},
		before: map[string]Value{}, lastSet: map[string]Value{}, declared: decl.phrases,
	}
	var missing []string
	for _, path := range decl.devices {
		info, ok := infos[path]
		if !ok {
			missing = append(missing, path)
			continue
		}
		h := &handle{name: info.Name, path: path, methods: map[string]bool{}, app: map[string]bool{}, blocked: info.Blocked,
			appSetMax: info.AppSetMax, appSwitch: info.AppSwitch}
		if h.name == "" {
			h.name = path
		}
		for _, m := range info.Methods {
			h.methods[m] = true
		}
		for _, m := range info.AppMethods {
			h.app[m] = true
		}
		a.byPath[path] = h
	}
	if len(missing) > 0 {
		a.sb.close()
		return nil, &AccessError{Paths: missing, Missing: true}
	}
	a.askLevels()
	if denied := a.denied(); len(denied) > 0 {
		a.sb.close()
		return nil, &AccessError{Paths: denied}
	}
	a.registerAPI()
	a.loading = true
	err = a.call(a.sb.L.NewFunctionFromProto(proto))
	a.loading = false
	a.levels = nil
	if err == nil && len(a.subs) == 0 && len(a.phrases) == 0 && len(a.timers) == 0 {
		err = fmt.Errorf("the automation waits for nothing: use on(), at(), every(), phrase() or after()")
	}
	if err == nil && len(a.intents) > 0 {
		err = fmt.Errorf("set, execute and notify belong inside on(), at(), every(), phrase() or after()")
	}
	if err != nil {
		a.stop()
		return nil, err
	}
	return a, nil
}

// AccessError lists devices the automation may not use (hidden) or that do not exist.
type AccessError struct {
	Paths   []string
	Missing bool
}

func (e *AccessError) Error() string {
	if e.Missing {
		return fmt.Sprintf("no such device: %v", e.Paths)
	}
	return fmt.Sprintf("no access to: %v", e.Paths)
}

func (a *automation) denied() []string {
	var out []string
	for _, h := range a.byPath {
		if a.level(h.path) == LevelHidden {
			out = append(out, h.path)
		}
	}
	return out
}

// level is the automation's access to path, which may depend on who wrote it.
func (a *automation) level(path string) string {
	if l, ok := a.levels[path]; ok {
		return l
	}
	return a.core.access(a.spec.Author, path)
}

// askLevels asks the access to every device once, before a run: the host may need the main
// Lua loop for it, which must not count against the run's time.
func (a *automation) askLevels() {
	a.levels = make(map[string]string, len(a.byPath))
	for path := range a.byPath {
		a.levels[path] = a.core.access(a.spec.Author, path)
	}
}

func (a *automation) stop() {
	for _, t := range a.timers {
		a.core.unschedule(t)
	}
	a.timers = map[int]*timer{}
	a.subs, a.phrases = nil, nil
	a.sb.close()
}

// call runs fn as one run: fresh intents and overlay, a deadline, a memory check after.
func (a *automation) call(fn *lua.LFunction, args ...lua.LValue) error {
	a.intents = nil
	a.overlay = map[string]Value{}
	if err := a.sb.run(fn, args...); err != nil {
		a.intents = nil
		return err
	}
	if n := liveBytes(a.roots(), maxLiveBytes); n > maxLiveBytes {
		a.intents = nil
		return fmt.Errorf("automation keeps more than %d KB", maxLiveBytes/1024)
	}
	return nil
}

func (a *automation) roots() []lua.LValue {
	roots := []lua.LValue{a.sb.L.G.Global}
	for _, s := range a.subs {
		roots = append(roots, s.fn)
	}
	for _, p := range a.phrases {
		roots = append(roots, p.fn)
	}
	for _, t := range a.timers {
		roots = append(roots, t.fn)
	}
	return roots
}

func (a *automation) handleArg(L *lua.LState, n int) *handle {
	if ud, ok := L.Get(n).(*lua.LUserData); ok {
		if h, ok := ud.Value.(*handle); ok && a.byPath[h.path] == h {
			return h
		}
	}
	L.ArgError(n, "expected a device")
	return nil
}

func (a *automation) intent(L *lua.LState, in Intent) {
	if a.loading {
		L.RaiseError("set, execute and notify belong inside on(), at(), every(), phrase() or after()")
	}
	if len(a.intents) >= maxIntentsPerRun {
		L.RaiseError("at most %d actions per run", maxIntentsPerRun)
	}
	a.intents = append(a.intents, in)
}

func (a *automation) needControl(L *lua.LState, h *handle) {
	if h.blocked {
		L.RaiseError("automations may not control %s", h.name)
	}
	if lvl := a.level(h.path); lvl != LevelFull {
		L.RaiseError("%s is read-only for automations", h.name)
	}
}

func (a *automation) needTrigger(L *lua.LState, what string) {
	if !a.loading {
		L.RaiseError("%s() belongs at the top of the automation, not inside a callback", what)
	}
}

func (a *automation) value(h *handle) Value {
	if v, ok := a.overlay[h.path]; ok {
		return v
	}
	return a.core.states[h.path]
}

func (a *automation) registerAPI() {
	s := a.sb
	s.set(fnDevice, func(L *lua.LState) int {
		if !a.loading {
			L.RaiseError("device() belongs at the top of the automation")
		}
		h := a.byPath[L.CheckString(1)]
		if h == nil {
			L.RaiseError("device(%q) is not declared at the top of the automation", L.CheckString(1))
		}
		ud := L.NewUserData()
		ud.Value = h
		L.Push(ud)
		return 1
	})
	s.set("on", func(L *lua.LState) int {
		a.needTrigger(L, "on")
		h := a.handleArg(L, 1)
		fn := L.CheckFunction(2)
		if len(a.subs) >= maxSubs {
			L.RaiseError("at most %d on() per automation", maxSubs)
		}
		a.subs = append(a.subs, sub{h: h, fn: fn})
		return 0
	})
	a.registerPhrase()
	s.set("get", func(L *lua.LState) int {
		L.Push(toLua(L, a.value(a.handleArg(L, 1))))
		return 1
	})
	s.set("set", func(L *lua.LState) int {
		h := a.handleArg(L, 1)
		v := fromLua(L, L.Get(2))
		a.needControl(L, h)
		if strings.HasPrefix(a.spec.Author, "cloud:") {
			if why := h.appValue(v); why != "" {
				L.RaiseError("%s: %s", h.name, why)
			}
		}
		a.intent(L, Intent{Kind: "set", Path: h.path, Value: v})
		a.remember(h.path, v)
		return 0
	})
	s.set("execute", func(L *lua.LState) int {
		h := a.handleArg(L, 1)
		m := L.CheckString(2)
		if !h.methods[m] {
			L.RaiseError("%s has no method %s", h.name, m)
		}
		a.needControl(L, h)
		if strings.HasPrefix(a.spec.Author, "cloud:") && !h.app[m] {
			L.RaiseError("%s: only what the app offers (%s), not %s", h.name, appActions(h), m)
		}
		var args []Value
		for i := 3; i <= L.GetTop(); i++ {
			args = append(args, fromLua(L, L.Get(i)))
		}
		a.intent(L, Intent{Kind: "execute", Path: h.path, Method: m, Args: args})
		return 0
	})
	s.set("restore", func(L *lua.LState) int {
		h := a.handleArg(L, 1)
		before, changed := a.before[h.path]
		if !changed {
			return 0
		}
		// Someone else changed it since: their value stays.
		if !equal(a.value(h), a.lastSet[h.path]) {
			delete(a.before, h.path)
			delete(a.lastSet, h.path)
			return 0
		}
		a.needControl(L, h)
		if strings.HasPrefix(a.spec.Author, "cloud:") {
			if why := h.appValue(before); why != "" {
				L.RaiseError("%s: %s", h.name, why)
			}
		}
		a.intent(L, Intent{Kind: "set", Path: h.path, Value: before})
		a.overlay[h.path] = before
		delete(a.before, h.path)
		delete(a.lastSet, h.path)
		return 0
	})
	s.set("notify", func(L *lua.LState) int {
		text := toString(L.CheckAny(1))
		if len(text) > 500 {
			text = strings.ToValidUTF8(text[:500], "")
		}
		a.intent(L, Intent{Kind: "notify", Text: text})
		return 0
	})
	s.set("after", func(L *lua.LState) int {
		d := seconds(L, 1)
		if d < minAfter {
			L.RaiseError("after() waits at least %s", minAfter)
		}
		fn := L.CheckFunction(2)
		L.Push(lua.LNumber(a.addTimer(L, &timer{kind: timerAfter, due: a.core.now().Add(d), fn: fn, label: "after"})))
		return 1
	})
	s.set("every", func(L *lua.LState) int {
		a.needTrigger(L, "every")
		d := seconds(L, 1)
		if d < minEvery {
			L.RaiseError("every() runs at most once per %s", minEvery)
		}
		fn := L.CheckFunction(2)
		a.addTimer(L, &timer{kind: timerEvery, every: d, due: a.core.now().Add(d), fn: fn, label: "every " + d.String()})
		return 0
	})
	s.set("at", func(L *lua.LState) int {
		a.needTrigger(L, "at")
		spec := L.CheckString(1)
		tod, err := calendar.ParseTimeOfDay(spec)
		if err != nil {
			L.RaiseError("%v", err)
		}
		if tod.FollowsSun() && !a.core.hasLocation {
			L.RaiseError("%s needs the house location", spec)
		}
		fn := L.CheckFunction(2)
		t := &timer{kind: timerAt, at: tod, fn: fn, label: "at " + spec}
		due, ok := a.core.nextAt(tod, a.core.now())
		if !ok {
			L.RaiseError("%s does not happen in the coming days", spec)
		}
		t.due = due
		a.addTimer(L, t)
		return 0
	})
	s.set("cancel", func(L *lua.LState) int {
		id := L.CheckInt(1)
		if t, ok := a.timers[id]; ok && t.kind == timerAfter {
			a.core.unschedule(t)
			delete(a.timers, id)
		}
		return 0
	})
	s.set("between", func(L *lua.LState) int {
		from, err1 := calendar.ParseTimeOfDay(L.CheckString(1))
		to, err2 := calendar.ParseTimeOfDay(L.CheckString(2))
		if err1 != nil || err2 != nil {
			L.RaiseError("between: expected two times like \"22:00\" or \"sunset\"")
		}
		if (from.FollowsSun() || to.FollowsSun()) && !a.core.hasLocation {
			L.RaiseError("between with the sun needs the house location")
		}
		L.Push(lua.LBool(a.core.between(from, to, a.core.now())))
		return 1
	})
	s.set("isDay", func(L *lua.LState) int {
		L.Push(lua.LBool(a.isDay(L)))
		return 1
	})
	s.set("isNight", func(L *lua.LState) int {
		L.Push(lua.LBool(!a.isDay(L)))
		return 1
	})
}

func (a *automation) isDay(L *lua.LState) bool {
	if !a.core.hasLocation {
		L.RaiseError("isDay() needs the house location")
	}
	rise, _ := calendar.ParseTimeOfDay("sunrise")
	set, _ := calendar.ParseTimeOfDay("sunset")
	return a.core.between(rise, set, a.core.now())
}

// remember keeps what restore() needs: the value before the first change, and the last set.
func (a *automation) remember(path string, v Value) {
	if _, ok := a.before[path]; !ok {
		a.before[path] = a.value(a.byPath[path])
	}
	a.lastSet[path] = v
	a.overlay[path] = v
}

func (a *automation) addTimer(L *lua.LState, t *timer) int {
	if len(a.timers) >= maxTimers {
		L.RaiseError("at most %d timers per automation", maxTimers)
	}
	t.auto = a
	t.id = a.core.nextTimerID()
	a.timers[t.id] = t
	a.core.schedule(t)
	return t.id
}

func seconds(L *lua.LState, n int) time.Duration {
	v := float64(L.CheckNumber(n))
	if math.IsNaN(v) || v <= 0 || v > 8*24*3600 {
		L.ArgError(n, "seconds between 0 and 8 days")
	}
	return time.Duration(v * float64(time.Second))
}

func toLua(L *lua.LState, v Value) lua.LValue {
	switch v := v.(type) {
	case nil:
		return lua.LNil
	case bool:
		return lua.LBool(v)
	case float64:
		return lua.LNumber(v)
	case int:
		return lua.LNumber(v)
	case string:
		return lua.LString(v)
	}
	return lua.LNil
}

func fromLua(L *lua.LState, v lua.LValue) Value {
	switch v := v.(type) {
	case *lua.LNilType:
		return nil
	case lua.LBool:
		return bool(v)
	case lua.LNumber:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			L.RaiseError("value must be a finite number")
		}
		return f
	case lua.LString:
		if len(v) > 256 {
			L.RaiseError("text values are at most 256 bytes")
		}
		return string(v)
	}
	L.RaiseError("values are numbers, text, true/false or nil, not %s", typeName(v))
	return nil
}

func equal(a, b Value) bool {
	if fa, ok := a.(float64); ok {
		if fb, ok := b.(float64); ok {
			return math.Abs(fa-fb) < 1e-9
		}
	}
	if ba, ok := a.(bool); ok {
		// Devices often report a switch as 0/1.
		if fb, ok := b.(float64); ok {
			return (fb != 0) == ba
		}
	}
	if bb, ok := b.(bool); ok {
		if fa, ok := a.(float64); ok {
			return (fa != 0) == bb
		}
	}
	return a == b
}

// appValue says why the app could not set h to v, or "" when it could: a level from 0 to 100,
// or on and off.
func (h *handle) appValue(v Value) string {
	switch {
	case h.appSetMax > 0:
		if f, ok := v.(float64); ok && f >= 0 && f <= h.appSetMax {
			return ""
		}
		return fmt.Sprintf("the app sets a level from 0 to %g", h.appSetMax)
	case h.appSwitch:
		switch v {
		case true, false, 0.0, 1.0:
			return ""
		}
		return "the app only switches it on (1) and off (0)"
	}
	return "the app does not set it"
}

// appActions lists what the app offers for h, for an error.
func appActions(h *handle) string {
	ms := make([]string, 0, len(h.app))
	for m := range h.app {
		ms = append(ms, m)
	}
	if len(ms) == 0 {
		return "nothing"
	}
	sort.Strings(ms)
	return strings.Join(ms, ", ")
}
