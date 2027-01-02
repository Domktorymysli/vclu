package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
	glua "github.com/yuin/gopher-lua"
)

// Whatever a page sends as an object's keys and values reaches Lua as one table holding exactly
// those strings: no character closes the literal or adds a key.
func TestActionValueLuaNoInjection(t *testing.T) {
	L := glua.NewState()
	defer L.Close()

	var all strings.Builder
	for r := rune(0); r < 0x80; r++ {
		all.WriteRune(r)
	}
	nasty := []string{
		all.String(), "\x00", "a\x00b", `\`, `\\`, `\"`, `"`, `"]=1,["x`, `"} os.exit() --`, "]]", "[[", "\\z",
		"\\\n", "\t\v\f\a\b", "  ", "zażółć 🔥", strings.Repeat(`"\`, 50000),
	}
	// the request body is JSON: invalid UTF-8 arrives as U+FFFD, as the handler gets it
	var fromJSON map[string]interface{}
	if err := json.Unmarshal([]byte("{\"k\xff\xfe\": \"v\xc3\x28\"}"), &fromJSON); err != nil {
		t.Fatal(err)
	}
	for k, v := range fromJSON {
		nasty = append(nasty, k, v.(string))
	}

	for _, s := range nasty {
		for _, obj := range []map[string]interface{}{{s: 1.0}, {"r": s}} {
			if err := L.DoString("return " + actionValueLua(obj)); err != nil {
				t.Fatalf("%q: %v", s, err)
			}
			tbl, ok := L.Get(-1).(*glua.LTable)
			L.Pop(1)
			if !ok {
				t.Fatalf("%q: not a table", s)
			}
			n := 0
			tbl.ForEach(func(k, v glua.LValue) {
				n++
				for want, wantV := range obj {
					if k.String() != want {
						t.Errorf("key %q, want %q", k.String(), want)
					}
					if got := v.String(); got != glua.LVAsString(luaOf(wantV)) {
						t.Errorf("value %q, want %v", got, wantV)
					}
				}
			})
			if n != 1 {
				t.Errorf("%q: %d keys, want 1", s, n)
			}
		}
	}
}

func luaOf(v interface{}) glua.LValue {
	switch x := v.(type) {
	case float64:
		return glua.LNumber(x)
	case string:
		return glua.LString(x)
	}
	return glua.LNil
}

// Through the endpoint: a colour reaches setColor as r, g, b; the other widgets keep refusing or
// ignoring an object (a slider, a toggle, a thermostat); a thermostat takes a number in range.
func TestDashboardActionEndpointValues(t *testing.T) {
	dashCache.Invalidate()
	saved := actionLimiter
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1000, burst: 1000}
	t.Cleanup(func() { actionLimiter = saved })
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		GOT = {}
		Dashboard.new('a')
			:section('S', 'i')
				:color('c', 'C', nil, { setColor = function(r, g, b) GOT.rgb = r .. ',' .. g .. ',' .. b end })
				:slider('s', 'S', 0, 100, function() return 0 end, function(v) GOT.slider = v end)
				:toggle('t', 'T', nil, function() return false end, function(v) GOT.toggle = tostring(v) end)
				:thermostat('th', 'Th', nil, { getCurrent = function() return 20 end, getTarget = function() return 20 end,
					setTarget = function(v) GOT.target = v end }, { min = 15, max = 25 })
				:thermostat('ro', 'Ro', nil, { getCurrent = function() return 20 end, getTarget = function() return 20 end,
					setTarget = function(v) GOT.ro = v end }, { readonly = true })
				:thermostat('md', 'Md', nil, { getCurrent = function() return 20 end, getTarget = function() return 20 end,
					getMode = function() return GOT.mode or 'manual' end, setMode = function(v) GOT.mode = v end },
					{ modes = { manual = 'Ręczny', schedule = 'Harmonogram' } })
				:thermostat('mdro', 'MdRo', nil, { getCurrent = function() return 20 end, getTarget = function() return 20 end,
					getMode = function() return 'manual' end, setMode = function(v) GOT.mdro = v end },
					{ modes = { manual = 'Ręczny', schedule = 'Harmonogram' }, readonly = true })
			:build()`); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: t.TempDir(), sessions: newSessionStore(), luaExecutor: engine}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	post := func(body string) map[string]interface{} {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/dashboard/a/action", strings.NewReader(body)))
		var res map[string]interface{}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		return res
	}
	got := func(k string) string {
		t.Helper()
		v, err := engine.Execute(`return tostring(GOT.` + k + `)`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	if res := post(`{"widgetId":"c","action":"setColor","value":{"r":255,"g":"x","b":300,"__index":1}}`); res["success"] != true {
		t.Errorf("setColor = %v", res)
	}
	if v := got("rgb"); v != "255,0,255" {
		t.Errorf("setColor got %s, want 255,0,255", v)
	}
	if res := post(`{"widgetId":"s","action":"set","value":{"r":1}}`); res["error"] != "Value must be a number" {
		t.Errorf("slider with an object = %v", res)
	}
	if res := post(`{"widgetId":"t","action":"toggle","value":{"r":1}}`); res["success"] != true || got("toggle") != "false" {
		t.Errorf("toggle with an object = %v (%s)", res, got("toggle"))
	}
	if res := post(`{"widgetId":"th","action":"set","value":{"v":21}}`); res["error"] != "Value must be a number" {
		t.Errorf("thermostat with an object = %v", res)
	}
	if res := post(`{"widgetId":"th","action":"set","value":"21"}`); res["error"] != "Value must be a number" {
		t.Errorf("thermostat with a string = %v", res)
	}
	if res := post(`{"widgetId":"th","action":"set","value":1e308}`); res["error"] != "Value out of range [15, 25]" {
		t.Errorf("thermostat with 1e308 = %v", res)
	}
	if res := post(`{"widgetId":"ro","action":"set","value":21}`); res["error"] != "Read-only thermostat" || got("ro") != "nil" {
		t.Errorf("read-only thermostat = %v (%s)", res, got("ro"))
	}
	if res := post(`{"widgetId":"th","action":"set","value":21.5}`); res["success"] != true || res["value"] != 21.5 {
		t.Errorf("thermostat set = %v", res)
	}
	if v := got("target"); v != "21.5" {
		t.Errorf("setTarget got %s, want 21.5", v)
	}
	// a mode: a JSON string reaches setMode as is; an object or an unlisted value is refused
	if res := post(`{"widgetId":"md","action":"mode","value":{"v":"schedule"}}`); res["error"] != "Unknown mode" {
		t.Errorf("mode with an object = %v", res)
	}
	if res := post(`{"widgetId":"md","action":"mode","value":"eco"}`); res["error"] != "Unknown mode" || got("mode") != "nil" {
		t.Errorf("unlisted mode = %v (%s)", res, got("mode"))
	}
	if res := post(`{"widgetId":"mdro","action":"mode","value":"schedule"}`); res["error"] != "Read-only thermostat" || got("mdro") != "nil" {
		t.Errorf("read-only mode = %v (%s)", res, got("mdro"))
	}
	if res := post(`{"widgetId":"md","action":"mode","value":"schedule"}`); res["success"] != true || res["mode"] != "schedule" {
		t.Errorf("mode = %v", res)
	}
	if v := got("mode"); v != "schedule" {
		t.Errorf("setMode got %s, want schedule", v)
	}
}

// Through the endpoint: a widget with hold runs only with "held": true in the body, on a public
// and on a PIN dashboard (with its cookie); a widget without hold works either way.
func TestDashboardActionEndpointHold(t *testing.T) {
	dashCache.Invalidate()
	saved := actionLimiter
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1000, burst: 1000}
	t.Cleanup(func() { actionLimiter = saved })
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		GOT = { n = 0 }
		local function run() GOT.n = GOT.n + 1 end
		for _, id in ipairs({ 'pub', 'pin' }) do
			local d = Dashboard.new(id)
			if id == 'pin' then d:auth('pin'):pin('1234') end
			d:section('S', 'i')
				:button('b', 'B', nil, run, { hold = true })
				:toggle('t', 'T', nil, function() return false end, run, { hold = 500 })
				:gate('g', 'G', { open = run, stop = run })
				:button('plain', 'P', nil, run)
			d:build()
		end`); err != nil {
		t.Fatal(err)
	}
	// a login configured, so a PIN dashboard needs its cookie
	dir := t.TempDir()
	hash, _ := config.HashPassword("secret")
	if err := writeTestConfig(dir, &config.VCLUConfig{Auth: &config.VCLUAuthConfig{Username: "u", PasswordHash: hash}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: dir, sessions: newSessionStore(), luaExecutor: engine}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	cookie := &http.Cookie{Name: "vclu_dash_pin", Value: s.makeDashPinCookie("pin", "1234", time.Now().Add(time.Hour).Unix())}
	post := func(dash, body string, withCookie bool) (int, map[string]interface{}) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/dashboard/"+dash+"/action", strings.NewReader(body))
		if withCookie {
			req.AddCookie(cookie)
		}
		r.ServeHTTP(w, req)
		var res map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &res) // a non-JSON body leaves res nil
		return w.Code, res
	}
	count := func() string {
		t.Helper()
		v, err := engine.Execute(`local n = GOT.n; GOT.n = 0; return tostring(n)`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	held := []string{
		`{"widgetId":"b","action":"tap","held":true}`,
		`{"widgetId":"t","action":"toggle","value":true,"held":true}`,
		`{"widgetId":"g","action":"open","held":true}`,
	}
	for _, dash := range []string{"pub", "pin"} {
		withCookie := dash == "pin"
		for _, body := range held {
			for _, unheld := range []string{strings.Replace(body, `,"held":true`, "", 1), strings.Replace(body, `"held":true`, `"held":false`, 1)} {
				if code, res := post(dash, unheld, withCookie); code != http.StatusOK || res["error"] != "Press and hold to confirm" {
					t.Errorf("%s %s: %d %v", dash, unheld, code, res)
				}
			}
			if code, res := post(dash, body, withCookie); code != http.StatusOK || res["success"] != true {
				t.Errorf("%s %s: %d %v", dash, body, code, res)
			}
		}
		for _, body := range []string{`{"widgetId":"g","action":"stop"}`, `{"widgetId":"plain","action":"tap"}`, `{"widgetId":"plain","action":"tap","held":true}`} {
			if code, res := post(dash, body, withCookie); code != http.StatusOK || res["success"] != true {
				t.Errorf("%s %s: %d %v", dash, body, code, res)
			}
		}
		if n := count(); n != "6" {
			t.Errorf("%s: %s actions ran, want 6", dash, n)
		}
		// held is a boolean, nothing else
		if code, _ := post(dash, `{"widgetId":"b","action":"tap","held":"true"}`, withCookie); code != http.StatusBadRequest {
			t.Errorf("%s held as a string: %d", dash, code)
		}
	}
	// held does not stand in for the PIN
	if code, _ := post("pin", held[0], false); code != http.StatusUnauthorized {
		t.Errorf("pin without cookie: %d", code)
	}
	if n := count(); n != "0" {
		t.Errorf("%s actions ran after the refusals", n)
	}
}

// Through the endpoint: an input's text reaches onSubmit trimmed and whole (quotes, Lua syntax,
// Polish letters); a list item by its id; a body over the cap, a PIN dashboard without its
// cookie and a remote viewer of a readonly list (an edit too) are refused before any callback.
func TestDashboardActionEndpointInputList(t *testing.T) {
	dashCache.Invalidate()
	saved := actionLimiter
	actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1000, burst: 1000}
	t.Cleanup(func() { actionLimiter = saved })
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		GOT = { n = 0 }
		ITEMS = { { id = 7, label = 'Mleko' } }
		for _, id in ipairs({ 'a', 'pin' }) do
			local d = Dashboard.new(id):remote()
			if id == 'pin' then d:auth('pin'):pin('1234') end
			d:section('S', 'i')
				:input('in', 'In', nil, function(t) GOT.n = GOT.n + 1; GOT.text = t end)
				:list('ls', 'Ls', function() return ITEMS end, {
					onToggle = function(id, done) GOT.n = GOT.n + 1; GOT.toggled = tostring(id) .. ':' .. tostring(done) end,
					onEdit = function(id, text) GOT.n = GOT.n + 1; GOT.edited = type(id) .. ':' .. text end,
					remote = 'readonly' })
			d:build()
		end`); err != nil {
		t.Fatal(err)
	}
	// a login configured, so a PIN dashboard needs its cookie
	dir := t.TempDir()
	hash, _ := config.HashPassword("secret")
	if err := writeTestConfig(dir, &config.VCLUConfig{Auth: &config.VCLUAuthConfig{Username: "u", PasswordHash: hash}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: dir, sessions: newSessionStore(), luaExecutor: engine}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	remote := gin.New()
	remote.Use(func(c *gin.Context) { c.Set(ctxRemoteRole, "owner") })
	remote.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	post := func(h *gin.Engine, dash, body string) (int, map[string]interface{}) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/dashboard/"+dash+"/action", strings.NewReader(body)))
		var res map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res
	}
	got := func(k string) string {
		t.Helper()
		v, err := engine.Execute(`return tostring(GOT.` + k + `)`)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	text := `  "] os.exit() --[[ zażółć \ 🔥  `
	b, _ := json.Marshal(map[string]interface{}{"widgetId": "in", "action": "submit", "value": text})
	if code, res := post(r, "a", string(b)); code != http.StatusOK || res["success"] != true {
		t.Fatalf("submit = %d %v", code, res)
	}
	if v := got("text"); v != strings.TrimSpace(text) {
		t.Errorf("onSubmit got %q, want %q", v, strings.TrimSpace(text))
	}
	if _, res := post(r, "a", `{"widgetId":"in","action":"submit","value":"   "}`); res["error"] != "Empty text" {
		t.Errorf("empty submit = %v", res)
	}
	if _, res := post(r, "a", `{"widgetId":"ls","action":"toggle","value":{"id":"7","done":true}}`); res["success"] != true || got("toggled") != "7:true" {
		t.Errorf("toggle = %v (%s)", res, got("toggled"))
	}
	if _, res := post(r, "a", `{"widgetId":"ls","action":"toggle","value":{"id":"8","done":true}}`); res["error"] != "Unknown item" {
		t.Errorf("unknown item = %v", res)
	}

	// an edit: {id, text} through the body, the text whole as on submit, an id as getItems gave it
	b, _ = json.Marshal(map[string]interface{}{"widgetId": "ls", "action": "edit", "value": map[string]interface{}{"id": "7", "text": text}})
	if code, res := post(r, "a", string(b)); code != http.StatusOK || res["success"] != true {
		t.Fatalf("edit = %d %v", code, res)
	}
	if v := got("edited"); v != "number:"+strings.TrimSpace(text) {
		t.Errorf("onEdit got %q", v)
	}
	if _, res := post(r, "a", `{"widgetId":"ls","action":"edit","value":{"id":"8","text":"x"}}`); res["error"] != "Unknown item" {
		t.Errorf("edit of an unknown item = %v", res)
	}
	long := `{"widgetId":"ls","action":"edit","value":{"id":"7","text":"` + strings.Repeat("a", 201) + `"}}`
	if _, res := post(r, "a", long); res["error"] != "Text longer than 200 characters" || res["field"] != true {
		t.Errorf("edit over maxLength = %v", res)
	}

	n := got("n")
	big := `{"widgetId":"in","action":"submit","value":"` + strings.Repeat("a", dashActionBodyMax) + `"}`
	if code, _ := post(r, "a", big); code != http.StatusBadRequest {
		t.Errorf("body over the cap: %d, want 400", code)
	}
	if code, _ := post(r, "pin", `{"widgetId":"in","action":"submit","value":"x"}`); code != http.StatusUnauthorized {
		t.Errorf("PIN dashboard without its cookie: %d", code)
	}
	if code, res := post(remote, "a", `{"widgetId":"ls","action":"toggle","value":{"id":"7","done":false}}`); code != http.StatusForbidden || res["error"] != "readonly" {
		t.Errorf("remote readonly list = %d %v", code, res)
	}
	if code, res := post(remote, "a", `{"widgetId":"ls","action":"edit","value":{"id":"7","text":"y"}}`); code != http.StatusForbidden || res["error"] != "readonly" {
		t.Errorf("remote readonly edit = %d %v", code, res)
	}
	if code, _ := post(r, "pin", `{"widgetId":"ls","action":"edit","value":{"id":"7","text":"y"}}`); code != http.StatusUnauthorized {
		t.Errorf("PIN dashboard edit without its cookie: %d", code)
	}
	if v := got("n"); v != n {
		t.Errorf("callbacks ran on refused requests: %s, was %s", v, n)
	}
}
