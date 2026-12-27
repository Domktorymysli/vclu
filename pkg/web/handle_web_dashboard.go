package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/gin-gonic/gin"
)

// dashboardCache provides Go-side TTL caching to reduce Lua mutex contention.
type dashboardCache struct {
	mu      sync.RWMutex
	values  map[string]*cacheEntry // dashId → cached getValues JSON
	defs    map[string]*cacheEntry // dashId → cached getDefinition JSON
	metrics map[string]*cacheEntry // dashId\x00path → usesMetric JSON (drawn metrics only)
	cals    map[string]*cacheEntry // dashId\x00widget\x00from\x00to → calendarRange JSON
	bars    map[string]*cacheEntry // dashId\x00widget → aggregated bars JSON
	gen     uint64                 // counts Invalidate: caches kept elsewhere compare it
}

// calendarCacheMax bounds the calendar answers kept: a caller walking dates cannot grow it.
const calendarCacheMax = 256

type cacheEntry struct {
	data      string
	expiresAt time.Time
}

func newDashboardCache() *dashboardCache {
	return &dashboardCache{
		values:  make(map[string]*cacheEntry),
		defs:    make(map[string]*cacheEntry),
		metrics: make(map[string]*cacheEntry),
		cals:    make(map[string]*cacheEntry),
		bars:    make(map[string]*cacheEntry),
	}
}

// getBars and setBars keep a widget's buckets for 30 s: aggregating reads up to a month of samples.
func (dc *dashboardCache) getBars(key string) (string, bool) {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	e, ok := dc.bars[key]
	if !ok || time.Now().After(e.expiresAt) {
		return "", false
	}
	return e.data, true
}

func (dc *dashboardCache) setBars(key, data string) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.bars[key] = &cacheEntry{data: data, expiresAt: time.Now().Add(30 * time.Second)}
}

func (dc *dashboardCache) getCalendar(key string) (string, bool) {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	e, ok := dc.cals[key]
	if !ok || time.Now().After(e.expiresAt) {
		return "", false
	}
	return e.data, true
}

func (dc *dashboardCache) setCalendar(key, data string) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	now := time.Now()
	if len(dc.cals) >= calendarCacheMax {
		for k, e := range dc.cals {
			if now.After(e.expiresAt) {
				delete(dc.cals, k)
			}
		}
		if len(dc.cals) >= calendarCacheMax {
			dc.cals = make(map[string]*cacheEntry)
		}
	}
	dc.cals[key] = &cacheEntry{data: data, expiresAt: now.Add(30 * time.Second)}
}

// dropCalendars forgets every calendar answer: an action may have changed a calendar that more
// than one dashboard shows (a saved week, an added or skipped event).
func (dc *dashboardCache) dropCalendars() {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.cals = make(map[string]*cacheEntry)
}

func (dc *dashboardCache) getMetric(key string) (string, bool) {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	e, ok := dc.metrics[key]
	if !ok || time.Now().After(e.expiresAt) {
		return "", false
	}
	return e.data, true
}

func (dc *dashboardCache) setMetric(key, data string) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.metrics[key] = &cacheEntry{data: data, expiresAt: time.Now().Add(30 * time.Second)}
}

func (dc *dashboardCache) getValues(id string) (string, bool) {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	e, ok := dc.values[id]
	if !ok || time.Now().After(e.expiresAt) {
		return "", false
	}
	return e.data, true
}

func (dc *dashboardCache) setValues(id string, data string, ttl time.Duration) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.values[id] = &cacheEntry{data: data, expiresAt: time.Now().Add(ttl)}
}

func (dc *dashboardCache) getDef(id string) (string, bool) {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	e, ok := dc.defs[id]
	if !ok || time.Now().After(e.expiresAt) {
		return "", false
	}
	return e.data, true
}

func (dc *dashboardCache) setDef(id string, data string) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.defs[id] = &cacheEntry{data: data, expiresAt: time.Now().Add(30 * time.Second)}
}

// dropValues forgets the values of a dashboard, the house's and every remote role's.
func (dc *dashboardCache) dropValues(id string) {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	for k := range dc.values {
		if k == id || strings.HasPrefix(k, id+"\x00") {
			delete(dc.values, k)
		}
	}
}

// Invalidate clears all cached data (called on Lua module reload).
func (dc *dashboardCache) Invalidate() {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	dc.values = make(map[string]*cacheEntry)
	dc.defs = make(map[string]*cacheEntry)
	dc.metrics = make(map[string]*cacheEntry)
	dc.cals = make(map[string]*cacheEntry)
	dc.bars = make(map[string]*cacheEntry)
	dc.gen++
}

// generation changes with every Invalidate.
func (dc *dashboardCache) generation() uint64 {
	dc.mu.RLock()
	defer dc.mu.RUnlock()
	return dc.gen
}

// dashCache is the singleton cache instance, initialized lazily.
var dashCache = newDashboardCache()

// GetDashboardCacheInvalidator returns a function to invalidate the dashboard cache.
// Register this as a callback on Lua reloads.
func GetDashboardCacheInvalidator() func() {
	return dashCache.Invalidate
}

// --------------------------------------------------------------------------
// Rate limiter (token bucket per IP, for action endpoints)
// --------------------------------------------------------------------------

type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64 // tokens per second
	burst   float64
	now     func() time.Time // nil: time.Now
}

type bucket struct {
	tokens    float64
	lastCheck time.Time
}

var actionLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 10, burst: 10}

// newCalendarLimiter: a calendar answer not in the cache holds the Lua loop for up to a few
// hundred ms; a viewer browsing months needs a request a second at most.
func newCalendarLimiter() *rateLimiter {
	return &rateLimiter{buckets: make(map[string]*bucket), rate: 2, burst: 20}
}

// pinLimiter: 5 PIN tries at once, then one per 6 s, per person or address
var pinLimiter = &rateLimiter{buckets: make(map[string]*bucket), rate: 1.0 / 6, burst: 5}

func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	if rl.now != nil {
		now = rl.now()
	}
	b, ok := rl.buckets[ip]
	if !ok {
		b = &bucket{tokens: rl.burst, lastCheck: now}
		rl.buckets[ip] = b
	}
	elapsed := now.Sub(b.lastCheck).Seconds()
	b.lastCheck = now
	b.tokens += elapsed * rl.rate
	if b.tokens > rl.burst {
		b.tokens = rl.burst
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// empty is whether key has no token left now, without taking one.
func (rl *rateLimiter) empty(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	b, ok := rl.buckets[key]
	if !ok {
		return false
	}
	now := time.Now()
	if rl.now != nil {
		now = rl.now()
	}
	return b.tokens+now.Sub(b.lastCheck).Seconds()*rl.rate < 1
}

// --------------------------------------------------------------------------
// Page handlers
// --------------------------------------------------------------------------

// handleDashboardPage serves the public dashboard page at /d/:id
func (s *Server) handleDashboardPage(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.String(http.StatusServiceUnavailable, "Lua engine not ready")
		return
	}

	// Get definition to determine auth type and theme
	script := fmt.Sprintf(`Dashboard.API.getDefinition("%s"%s)`, luaEscape(id), roleArg(c))
	result, err := s.luaExecutor.Execute(script)
	if err != nil {
		c.String(http.StatusInternalServerError, "Error loading dashboard")
		log.Printf("Dashboard %s error: %v", id, err)
		return
	}

	var def map[string]interface{}
	if err := json.Unmarshal([]byte(result), &def); err != nil {
		c.String(http.StatusInternalServerError, "Invalid dashboard definition")
		return
	}
	if _, hasErr := def["error"]; hasErr {
		c.String(http.StatusNotFound, "Dashboard not found")
		return
	}

	lang := i18n.Resolve(s.getLang(c))

	// Auth check
	auth, _ := def["auth"].(string)
	switch auth {
	case "session":
		if !s.isAuthenticated(c) {
			c.Redirect(http.StatusFound, "/login?next=/d/"+id)
			return
		}
	case "pin":
		cookieName := "vclu_dash_" + id
		cookie, err := c.Cookie(cookieName)
		if err != nil || !s.validateDashPinCookie(c, id, cookie) {
			// Show PIN entry page
			c.HTML(http.StatusOK, "dashboard_pin.html", gin.H{
				"v":    s.assetVersion(),
				"id":   id,
				"name": def["name"],
				"icon": def["icon"],
				"app":  newDashApp(id, gin.H{"name": def["name"]}), // the PIN page is never themed
				"lang": lang,
			})
			return
		}
	}
	// auth == "public" → always allow

	themeVars := themeCSS(def["theme"])

	app := newDashApp(id, def)
	c.HTML(http.StatusOK, "dashboard.html", gin.H{
		"v":       s.assetVersion(),
		"id":      id,
		"name":    def["name"],
		"icon":    def["icon"],
		"theme":   themeVars,
		"columns": def["columns"],
		"full":    app.Full,
		"app":     app,
		"lang":    lang,
		"texts":   i18n.Raw(lang, "dashboard"),
		// through the cloud the quick view of a camera stops after camera.FreshWindow
		"cloud": remoteRole(c) != "" && !c.GetBool(ctxLAN),
	})
}

// defaultDashBg is --dash-bg in dashboard.css, the colour of a dashboard without a theme
const defaultDashBg = "#1a1a2e"

var dashColorRe = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]+|(rgb|hsl)a?\([0-9.%, ]+\))$`)

// dashApp is what a dashboard opened from the home screen needs: its name and colours, no widgets.
type dashApp struct {
	Name        string
	ManifestURL string
	ThemeColor  string
	StatusBar   string // black-translucent: the page draws under the status bar (dark themes)
	Full        bool
}

// newDashApp reads name, width and the theme's background from a definition or getAppInfo.
// themeColor is a CSS colour as a theme may give it: no quotes, braces, semicolons or tags;
// / for the alpha of rgb(r g b / a). No function that loads a file (themeColorOK).
var themeColor = regexp.MustCompile(`^[#A-Za-z0-9 .,%()/-]{1,200}$`)

var cssFunc = regexp.MustCompile(`[A-Za-z-]*\(`)

// cssLoads are the functions that fetch a file, written without a vendor prefix.
var cssLoads = map[string]bool{"url(": true, "src(": true, "image(": true, "image-set(": true, "cross-fade(": true, "element(": true}

var vendorPrefix = regexp.MustCompile(`^-[a-z]+-`)

// themeColorOK says whether v may be a theme's colour; dashboard.js checks the same.
func themeColorOK(v string) bool {
	if !themeColor.MatchString(v) {
		return false
	}
	for _, f := range cssFunc.FindAllString(v, -1) {
		if cssLoads[vendorPrefix.ReplaceAllString(strings.ToLower(f), "")] {
			return false
		}
	}
	return true
}

// themeCSS is the theme's colours and wallpaper as CSS variables. A colour that is not a plain
// value is left out; the wallpaper is a path of this vclu or https:// only, written escaped.
func themeCSS(t interface{}) template.CSS {
	theme, ok := t.(map[string]interface{})
	if !ok {
		return ""
	}
	vars := ":root{"
	for _, tk := range []struct{ lua, css string }{
		{"accent", "--dash-accent"},
		{"background", "--dash-bg"},
		{"cardBg", "--dash-card-bg"},
		{"text", "--dash-text"},
	} {
		if v, ok := theme[tk.lua].(string); ok && themeColorOK(v) {
			vars += tk.css + ":" + v + ";"
		}
	}
	if wp, ok := theme["wallpaper"].(string); ok && wallpaperOK(wp) {
		vars += "--dash-wallpaper:" + cssURL(wp) + ";"
	}
	return template.CSS(vars + "}")
}

func wallpaperOK(u string) bool {
	if len(u) > 2048 {
		return false
	}
	if strings.HasPrefix(u, "/") {
		return len(u) > 1 && u[1] != '/' && u[1] != '\\'
	}
	return len(u) > 8 && strings.EqualFold(u[:8], "https://") && u[8] != '/'
}

// cssURL is url("u") with every character outside a plain URL's written as a CSS escape.
func cssURL(u string) string {
	var b strings.Builder
	b.WriteString(`url("`)
	for _, r := range u {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/:._~?&=%+,#-", r)) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\%x ", r)
		}
	}
	b.WriteString(`")`)
	return b.String()
}

func newDashApp(id string, def map[string]interface{}) dashApp {
	name, _ := def["name"].(string)
	if name == "" {
		name = id
	}
	bg, _ := def["background"].(string)
	if theme, ok := def["theme"].(map[string]interface{}); ok {
		bg, _ = theme["background"].(string)
	}
	// a gradient or anything else that is not a plain colour falls back to the default
	if !dashColorRe.MatchString(bg) {
		bg = defaultDashBg
	}
	status := "black-translucent"
	if isLightColor(bg) {
		status = "default"
	}
	return dashApp{
		Name:        name,
		ManifestURL: "/d/" + url.PathEscape(id) + "/manifest.webmanifest",
		ThemeColor:  bg,
		StatusBar:   status,
		Full:        def["width"] == "full",
	}
}

var lightColorNames = map[string]bool{
	"white": true, "snow": true, "ivory": true, "beige": true, "whitesmoke": true, "linen": true,
	"ghostwhite": true, "floralwhite": true, "seashell": true, "oldlace": true, "mintcream": true,
	"azure": true, "aliceblue": true, "honeydew": true, "lavenderblush": true, "cornsilk": true,
	"lightyellow": true, "lightgray": true, "lightgrey": true, "gainsboro": true, "lavender": true,
}

// isLightColor: a background bright enough for dark text (#hex, rgb(), hsl() or a light name)
func isLightColor(c string) bool {
	c = strings.ToLower(strings.TrimSpace(c))
	if lightColorNames[c] {
		return true
	}
	if h, ok := strings.CutPrefix(c, "#"); ok {
		if len(h) == 3 || len(h) == 4 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) < 6 {
			return false
		}
		v, err := strconv.ParseUint(h[:6], 16, 32)
		if err != nil {
			return false
		}
		return luma(float64(v>>16), float64(v>>8&0xff), float64(v&0xff))
	}
	fn, args, ok := strings.Cut(c, "(")
	if !ok || !strings.HasSuffix(args, ")") {
		return false
	}
	parts := strings.FieldsFunc(strings.TrimSuffix(args, ")"), func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	if len(parts) < 3 {
		return false
	}
	num := func(s string, full float64) (float64, bool) {
		if p, ok := strings.CutSuffix(s, "%"); ok {
			v, err := strconv.ParseFloat(p, 64)
			return v / 100 * full, err == nil
		}
		v, err := strconv.ParseFloat(s, 64)
		return v, err == nil
	}
	switch fn {
	case "rgb", "rgba":
		r, ok1 := num(parts[0], 255)
		g, ok2 := num(parts[1], 255)
		b, ok3 := num(parts[2], 255)
		return ok1 && ok2 && ok3 && luma(r, g, b)
	case "hsl", "hsla":
		l, ok := num(parts[2], 100)
		return ok && l > 60
	}
	return false
}

// luma: perceived brightness of 0..255 channels above the middle
func luma(r, g, b float64) bool {
	return 0.299*r+0.587*g+0.114*b > 150
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

// handleDashboardManifest serves /d/:id/manifest.webmanifest without the dashboard's auth:
// browsers fetch it without cookies, so it holds only the name and the theme colour. The scope
// is the whole site: tabs, chip links and the login stay inside the app.
func (s *Server) handleDashboardManifest(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.String(http.StatusServiceUnavailable, "Lua engine not ready")
		return
	}
	result, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.getAppInfo("%s"%s)`, luaEscape(id), roleArg(c)))
	if err != nil {
		log.Printf("[DASHBOARD] %s manifest: %v", id, err)
		c.String(http.StatusInternalServerError, "dashboard unavailable")
		return
	}
	var info map[string]interface{}
	if json.Unmarshal([]byte(result), &info) != nil || info["error"] != nil {
		c.String(http.StatusNotFound, "Dashboard not found")
		return
	}
	// a session dashboard's name is for logged-in users; the manifest is fetched without login
	if info["auth"] == "session" && !s.isAuthenticated(c) {
		info["name"] = id
	}
	app := newDashApp(id, info)
	display := "standalone"
	if app.Full {
		display = "fullscreen"
	}
	path := "/d/" + url.PathEscape(id)
	body, err := json.Marshal(struct {
		ID         string         `json:"id"`
		Name       string         `json:"name"`
		ShortName  string         `json:"short_name"`
		StartURL   string         `json:"start_url"`
		Scope      string         `json:"scope"`
		Display    string         `json:"display"`
		Background string         `json:"background_color"`
		ThemeColor string         `json:"theme_color"`
		Icons      []manifestIcon `json:"icons"`
	}{path, app.Name, app.Name, path, "/", display, app.ThemeColor, app.ThemeColor, []manifestIcon{
		{Src: "/static/img/vclu-192.png", Sizes: "192x192", Type: "image/png"},
		{Src: "/static/img/vclu-512.png", Sizes: "512x512", Type: "image/png"},
		{Src: "/static/img/vclu-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
	}})
	if err != nil {
		c.String(http.StatusInternalServerError, "manifest unavailable")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "application/manifest+json", body)
}

// handleDashboardCustomCSS serves modules/custom.css for dashboard theme overrides.
func (s *Server) handleDashboardCustomCSS(c *gin.Context) {
	cssPath := filepath.Join(s.serverDir, "modules", "custom.css")
	data, err := os.ReadFile(cssPath)
	if err != nil {
		c.Data(http.StatusOK, "text/css; charset=utf-8", []byte("/* no custom.css */\n"))
		return
	}
	c.Data(http.StatusOK, "text/css; charset=utf-8", data)
}

// handleDashboards serves the management page at /dashboards
func (s *Server) handleDashboards(c *gin.Context) {
	trans := s.getTranslations(c)

	var dashboards []map[string]interface{}
	if s.luaExecutor != nil {
		result, err := s.luaExecutor.Execute("Dashboard.API.list()")
		if err == nil {
			json.Unmarshal([]byte(result), &dashboards)
		}
	}

	s.renderHTML(c, http.StatusOK, "dashboards.html", gin.H{
		"title":       "Dashboards",
		"currentPage": "dashboards",
		"configured":  s.isConfigured,
		"dashboards":  dashboards,
		"lang":        trans["lang"],
		"t":           trans["t"],
	})
}

// --------------------------------------------------------------------------
// API handlers
// --------------------------------------------------------------------------

// handleAPIDashboards returns the list of all dashboards (JSON)
func (s *Server) handleAPIDashboards(c *gin.Context) {
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}
	result, err := s.luaExecutor.Execute("Dashboard.API.list()")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Data(http.StatusOK, "application/json", []byte(result))
}

// handleAPIDashboardDef returns full definition + current values
func (s *Server) handleAPIDashboardDef(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}

	// Check per-dashboard auth
	if !s.checkDashboardAuth(c, id) {
		return
	}

	// Check cache; a remote viewer's answer depends on the role
	key := id + roleKey(c)
	if cached, ok := dashCache.getDef(key); ok {
		c.Data(http.StatusOK, "application/json", []byte(cached))
		return
	}

	script := fmt.Sprintf(`Dashboard.API.getDefinition("%s"%s)`, luaEscape(id), roleArg(c))
	result, err := s.luaExecutor.Execute(script)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Cache the definition; a theme from a function is read again for every request
	if live, _ := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.themeLive("%s")`, luaEscape(id))); live != "true" {
		dashCache.setDef(key, result)
	}

	c.Data(http.StatusOK, "application/json", []byte(result))
}

// handleAPIDashboardValues returns widget values for polling
func (s *Server) handleAPIDashboardValues(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}

	if !s.checkDashboardAuth(c, id) {
		return
	}

	// Check values cache
	key := id + roleKey(c)
	if cached, ok := dashCache.getValues(key); ok {
		c.Data(http.StatusOK, "application/json", []byte(cached))
		return
	}

	_, read := s.dashboardValues(c, id)
	result, err := read()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Cache with TTL = 1s (half of default poll interval)
	dashCache.setValues(key, result, 1*time.Second)

	c.Data(http.StatusOK, "application/json", []byte(result))
}

// dashboardValues is how /values and the WebSocket read dashboard id's values for this
// request: key names one answer (requests with the same key share a live feed), read gets it.
func (s *Server) dashboardValues(c *gin.Context, id string) (key string, read func() (string, error)) {
	// a remote viewer's values are those of its role: one feed per role
	script := fmt.Sprintf(`Dashboard.API.getValues("%s"%s)`, luaEscape(id), roleArg(c))
	return id + roleKey(c), func() (string, error) { return s.luaExecutor.Execute(script) }
}

var calendarDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// handleAPIDashboardCalendar returns the occurrences a calendar widget shows for the days
// from..to, under the dashboard's own auth.
func (s *Server) handleAPIDashboardCalendar(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}
	if !s.checkDashboardAuth(c, id) {
		return
	}
	widget, from, to := c.Query("widget"), c.Query("from"), c.Query("to")
	if widget == "" || len(widget) > 128 || !calendarDate.MatchString(from) || !calendarDate.MatchString(to) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "widget, from and to (YYYY-MM-DD) are required"})
		return
	}
	// a cached answer saves the Lua loop: each request holds it while the calendar expands
	skipped := c.Query("skipped") == "1" // the page brings skipped days back; other clients do not ask
	key := id + "\x00" + widget + "\x00" + from + "\x00" + to + roleKey(c) + viewerKey(c)
	if skipped {
		key += "\x00skipped"
	}
	result, cached := dashCache.getCalendar(key)
	if cached && s.dashWidgetHidden(c, id, widget) {
		c.JSON(http.StatusForbidden, gin.H{"error": "calendar widget is hidden"})
		return
	}
	if !cached {
		if s.calendarLimiter != nil && !s.calendarLimiter.allow(limitKey(c)) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
			return
		}
		var err error
		role := roleLua(c)
		result, err = s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.calendarRange("%s", "%s", "%s", "%s", %s, %s)`,
			luaEscape(id), luaEscape(widget), from, to, role, viewerCtxLua(c, fmt.Sprintf("skipped = %t, ", skipped))))
		if err != nil {
			// public dashboards reach this: the Lua error (paths, stack) goes to the log only
			log.Printf("[DASHBOARD] %s calendar %s: %v", id, widget, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "calendar unavailable"})
			return
		}
		result = s.withActorNames(result)
	}
	var r struct {
		Status int `json:"status"`
	}
	if err := json.Unmarshal([]byte(result), &r); err == nil && r.Status >= 400 && r.Status < 600 {
		c.Data(r.Status, "application/json", []byte(result))
		return
	}
	if !cached {
		dashCache.setCalendar(key, result)
	}
	c.Data(http.StatusOK, "application/json", []byte(result))
}

// handleAPIDashboardSchedule returns the week of a schedule widget and whether this viewer may
// edit it. Never cached: the answer depends on the person.
func (s *Server) handleAPIDashboardSchedule(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}
	if !s.checkDashboardAuth(c, id) {
		return
	}
	widget := c.Query("widget")
	if widget == "" || len(widget) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "widget is required"})
		return
	}
	if s.calendarLimiter != nil && !s.calendarLimiter.allow(limitKey(c)) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
		return
	}
	result, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.scheduleWeek("%s", "%s", %s)`,
		luaEscape(id), luaEscape(widget), viewerCtxLua(c, "")))
	if err != nil {
		log.Printf("[DASHBOARD] %s schedule %s: %v", id, widget, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "schedule unavailable"})
		return
	}
	result = s.withActorNames(result)
	var r struct {
		Status int `json:"status"`
	}
	if err := json.Unmarshal([]byte(result), &r); err == nil && r.Status >= 400 && r.Status < 600 {
		c.Data(r.Status, "application/json", []byte(result))
		return
	}
	c.Data(http.StatusOK, "application/json", []byte(result))
}

// withActorNames puts the name vCLU knows (a cloud member, an app acting for one) next to each
// "by" of a calendar or schedule answer: "by":"cloud:12" gets "byName":"Ania".
func (s *Server) withActorNames(result string) string {
	if s.local == nil || !strings.Contains(result, `"by":"cloud:`) && !strings.Contains(result, `"by":"app:`) {
		return result
	}
	var v any
	if json.Unmarshal([]byte(result), &v) != nil {
		return result
	}
	named := false
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			if by, ok := t["by"].(string); ok {
				if n := s.local.ActorName(by); n != "" {
					t["byName"] = n
					named = true
				}
			}
			for _, y := range t {
				walk(y)
			}
		case []any:
			for _, y := range t {
				walk(y)
			}
		}
	}
	walk(v)
	if !named {
		return result
	}
	out, err := json.Marshal(v)
	if err != nil {
		return result
	}
	return string(out)
}

// viewerKey separates cached answers that depend on who may edit (an editable calendar): the
// viewer's home roles and whether it is a device API client; "" for the house.
func viewerKey(c *gin.Context) string {
	if remoteRole(c) == "" {
		return ""
	}
	k := "\x00"
	if v, ok := c.Get(ctxViewerRoles); ok {
		if js, err := json.Marshal(v); err == nil {
			k += string(js)
		}
	} else {
		k += "?"
	}
	if strings.HasPrefix(c.GetString(ctxRemoteActor), "client:") {
		k += "\x00client"
	}
	return k
}

// viewerCtxLua is the viewer's part of an action's ctx table, as Lua fields followed by extra:
// role, the home roles as JSON text and client for a remote viewer; nothing for the house.
func viewerCtxLua(c *gin.Context, extra string) string {
	var b strings.Builder
	b.WriteString("{ ")
	b.WriteString(extra)
	if remoteRole(c) != "" {
		fmt.Fprintf(&b, `role = %s, `, roleLua(c))
		if v, ok := c.Get(ctxViewerRoles); ok {
			if js, err := json.Marshal(v); err == nil {
				fmt.Fprintf(&b, `roles = "%s", `, luaEscape(string(js)))
			}
		}
		if strings.HasPrefix(c.GetString(ctxRemoteActor), "client:") {
			b.WriteString("client = true, ")
		}
	}
	b.WriteString("}")
	return b.String()
}

// handleAPIDashboardMetrics returns samples of a metric the dashboard draws,
// under the dashboard's own auth (a public page needs no login for its charts)
func (s *Server) handleAPIDashboardMetrics(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil || s.metricsCollector == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "metrics not available"})
		return
	}
	if !s.checkDashboardAuth(c, id) {
		return
	}
	path := c.Query("path")
	if path == "" || len(path) > 256 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path is required (max 256 chars)"})
		return
	}
	key := id + "\x00" + path + roleKey(c)
	result, ok := dashCache.getMetric(key)
	if !ok {
		var err error
		result, err = s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.usesMetric("%s", "%s"%s)`, luaEscape(id), luaEscape(path), roleArg(c)))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	var r struct {
		Used   bool     `json:"used"`
		Ranges []string `json:"ranges"`
	}
	json.Unmarshal([]byte(result), &r)
	if !r.Used {
		c.JSON(http.StatusForbidden, gin.H{"error": "metric not on this dashboard"})
		return
	}
	if !ok {
		dashCache.setMetric(key, result)
	}
	if rg := capRange(c.DefaultQuery("range", "2h"), r.Ranges); rg != "" {
		q := c.Request.URL.Query()
		q.Set("range", rg)
		c.Request.URL.RawQuery = q.Encode()
	}
	s.writeMetricSamples(c, path)
}

// capRange returns the widest drawn range when the requested one is wider
// (no more history than the dashboard shows), "" when it fits.
func capRange(requested string, drawn []string) string {
	var widest time.Duration
	for _, rg := range drawn {
		widest = max(widest, parseRange(rg))
	}
	if parseRange(requested) <= widest {
		return ""
	}
	return widest.String()
}

// dashActionBodyMax caps an action's request body
const dashActionBodyMax = 64 << 10

// handleAPIDashboardAction executes a widget action
func (s *Server) handleAPIDashboardAction(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}

	if !s.checkDashboardAuth(c, id) {
		return
	}
	// an action is a few values; a text field's is at most 1000 characters
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, dashActionBodyMax)

	var req struct {
		WidgetID  string      `json:"widgetId"`
		Action    string      `json:"action"`
		Value     interface{} `json:"value"`
		Confirmed bool        `json:"confirmed"` // the remote viewer confirmed (remote = { confirm = true })
		ActionID  string      `json:"actionId"`  // a repeat of the same id gets the first answer (action_replay.go)
		Check     bool        `json:"check"`     // only how the action under ActionID went; runs nothing
		IssuedAt  int64       `json:"issuedAt"`  // unix ms; too far off or from before the start: 409 expired
		// the page held the press for the widget's hold; anyone can send it, so it only stops a stray tap
		Held bool `json:"held"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	finish := func(int, []byte) {}
	if req.Check && req.ActionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "check needs an actionId"})
		return
	}
	if req.ActionID != "" {
		if !actionIDRe.MatchString(req.ActionID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid actionId"})
			return
		}
		key := limitKey(c) + "\x00" + id + "\x00" + req.ActionID
		if req.Check {
			if a := actionReplay.lookup(c.Request.Context(), key); a != nil {
				c.Header("X-Vclu-Replay", "1")
				c.Data(a.status, "application/json", a.body)
			} else {
				c.JSON(http.StatusNotFound, gin.H{"error": "Action not run"})
			}
			return
		}
		var prev *actionAnswer
		prev, finish = actionReplay.claim(c.Request.Context(), key)
		if prev != nil {
			if prev.status == 0 {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Action interrupted, try again"})
				return
			}
			c.Header("X-Vclu-Replay", "1")
			c.Data(prev.status, "application/json", prev.body)
			return
		}
	}
	if req.IssuedAt != 0 && actionIssued.expired(req.IssuedAt) {
		finish(http.StatusConflict, expiredBody) // a repeat gets the same
		c.Data(http.StatusConflict, "application/json", expiredBody)
		return
	}
	status, body := s.runDashboardAction(c, id, req.WidgetID, req.Action, req.Value, req.Held, req.Confirmed)
	if status == http.StatusTooManyRequests {
		finish(0, nil) // did not run: a repeat may
	} else {
		finish(status, body)
	}
	if status == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": string(body)})
		return
	}
	c.Data(status, "application/json", body)
}

// runDashboardAction runs one widget action: vCLU's answer and its status, 429 when the rate
// limit stopped it, or status 0 and the error when Lua failed.
func (s *Server) runDashboardAction(c *gin.Context, id, widget, action string, value interface{}, held, confirmed bool) (int, []byte) {
	if !actionLimiter.allow(limitKey(c)) {
		return http.StatusTooManyRequests, []byte(`{"error":"Rate limit exceeded"}`)
	}

	extra := fmt.Sprintf("held = %t, ", held)
	if remoteRole(c) != "" {
		extra += fmt.Sprintf("confirmed = %t, ", confirmed)
	}
	// actionValueLua keeps one level; a widget that takes more (a schedule's week) decodes this
	switch value.(type) {
	case map[string]interface{}, []interface{}:
		if js, err := json.Marshal(value); err == nil {
			extra += fmt.Sprintf(`valueJSON = "%s", `, luaEscape(string(js)))
		}
	}
	script := fmt.Sprintf(`Dashboard.API.executeAction("%s", "%s", "%s", %s, %s)`,
		luaEscape(id), luaEscape(widget), luaEscape(action), actionValueLua(value), viewerCtxLua(c, extra))
	result, err := s.executeAs(c, "dashboard:"+id, script)
	if err != nil {
		return 0, []byte(err.Error())
	}
	result = s.withActorNames(result) // a schedule's conflict carries the current week

	// Invalidate values cache after action, and read the live values again now
	dashCache.dropValues(id)
	dashCache.dropCalendars()
	s.live.poke(id)

	// a refusal for a remote viewer (readonly, not confirmed) carries its status
	var r struct {
		Status int `json:"status"`
	}
	if json.Unmarshal([]byte(result), &r) == nil && r.Status >= 400 && r.Status < 500 {
		return r.Status, []byte(result)
	}
	return http.StatusOK, []byte(result)
}

// handleAPIDashboardAuth verifies PIN and sets cookie
func (s *Server) handleAPIDashboardAuth(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}

	var req struct {
		Pin string `json:"pin"`
	}
	if !pinLimiter.allow(limitKey(c)) || dashPinLocks.locked(id) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many PIN attempts, try again later"})
		return
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	if dashPinLocks.begin(id) > 0 {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Too many PIN attempts, try again later"})
		return
	}

	script := fmt.Sprintf(`Dashboard.API.verifyPin("%s", "%s"%s)`, luaEscape(id), luaEscape(req.Pin), roleArg(c))
	result, err := s.luaExecutor.Execute(script)
	if err != nil {
		dashPinLocks.release(id)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var resp struct {
		Valid  bool `json:"valid"`
		HasPin bool `json:"has_pin"` // the dashboard exists and asks for a PIN
	}
	json.Unmarshal([]byte(result), &resp)
	// a made-up id is counted too, but only a real PIN's lock is worth a notice
	if wait := dashPinLocks.result(id, resp.Valid); wait > 0 && resp.HasPin {
		s.notifyLock(notify.MsgLockPIN, "pin:"+id, map[string]string{"dashboard": id}, wait)
	}

	if !resp.Valid {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid PIN"})
		return
	}

	// Set PIN cookie
	cookieName := "vclu_dash_" + id
	cookieValue := s.makeDashPinCookie(id, req.Pin, time.Now().Add(24*time.Hour).Unix())
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     cookieName,
		Value:    cookieValue,
		Path:     "/",
		MaxAge:   86400, // 24h
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   isHTTPS(c),
	})

	c.JSON(http.StatusOK, gin.H{"success": true})
}

// --------------------------------------------------------------------------
// Auth helpers
// --------------------------------------------------------------------------

// checkDashboardAuth checks per-dashboard auth for API endpoints.
// Returns true if access is allowed, false if response was already written.
func (s *Server) checkDashboardAuth(c *gin.Context, id string) bool {
	if status, msg, _ := s.dashboardAccess(c, id); status != 0 {
		c.JSON(status, gin.H{"error": msg})
		return false
	}
	return true
}

// dashboardAccess says whether the request may see dashboard id: status 0, or the status and
// error to answer. poll is the dashboard's poll interval (0 when it is not known).
// Uses lightweight getAuth() instead of getDefinition() to avoid evaluating all widget callbacks.
func (s *Server) dashboardAccess(c *gin.Context, id string) (status int, msg string, poll time.Duration) {
	script := fmt.Sprintf(`Dashboard.API.getAuth("%s"%s)`, luaEscape(id), roleArg(c))
	result, err := s.luaExecutor.Execute(script)
	if err != nil {
		// public endpoints reach this: the Lua error (paths, stack) goes to the log only
		log.Printf("[DASHBOARD] %s auth: %v", id, err)
		return http.StatusInternalServerError, "dashboard unavailable", 0
	}

	var def struct {
		Auth  string  `json:"auth"`
		Poll  float64 `json:"poll"`
		Error string  `json:"error"`
	}
	json.Unmarshal([]byte(result), &def)
	if def.Error != "" {
		return http.StatusNotFound, def.Error, 0
	}
	poll = time.Duration(def.Poll * float64(time.Second))

	switch def.Auth {
	case "session":
		if !s.isAuthenticated(c) {
			return http.StatusUnauthorized, "Authentication required", poll
		}
	case "pin":
		cookieName := "vclu_dash_" + id
		cookie, err := c.Cookie(cookieName)
		if err != nil || !s.validateDashPinCookie(c, id, cookie) {
			// Also allow session-authenticated users (of this vCLU's panel, never through the cloud)
			if remoteRole(c) != "" || !s.isAuthenticated(c) {
				return http.StatusUnauthorized, "PIN required", poll
			}
		}
	}
	return 0, "", poll
}

// makeDashPinCookie returns "<expiry>.<hmac>": the HMAC binds the dashboard,
// its current PIN and the expiry, so a changed PIN ends old cookies
func (s *Server) makeDashPinCookie(id, pin string, exp int64) string {
	e := strconv.FormatInt(exp, 10)
	return e + "." + hex.EncodeToString(dashPinMAC(s.getDashHMACKey(), id, pin, e))
}

func dashPinMAC(key []byte, id, pin, exp string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "\x00" + pin + "\x00" + exp))
	return mac.Sum(nil)
}

// validateDashPinCookie checks the cookie against the dashboard's current PIN.
func (s *Server) validateDashPinCookie(c *gin.Context, id, cookieValue string) bool {
	e, sig, ok := strings.Cut(cookieValue, ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(e, 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	result, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.getPin("%s"%s)`, luaEscape(id), roleArg(c)))
	if err != nil {
		return false
	}
	var r struct {
		Pin string `json:"pin"`
	}
	if json.Unmarshal([]byte(result), &r) != nil || r.Pin == "" {
		return false
	}
	return hmac.Equal(got, dashPinMAC(s.getDashHMACKey(), id, r.Pin, e))
}

var (
	dashKey     []byte
	dashKeyOnce sync.Once
)

// getDashHMACKey returns the key for dashboard PIN cookies: random, kept in
// dashboard-pin.key (not the CLU key, which every OM project file holds)
func (s *Server) getDashHMACKey() []byte {
	dashKeyOnce.Do(func() {
		dashKey = make([]byte, 32)
		if _, err := rand.Read(dashKey); err != nil {
			panic(err)
		}
		if s.serverDir == "" {
			return
		}
		file := filepath.Join(s.serverDir, "dashboard-pin.key")
		if b, err := os.ReadFile(file); err == nil && len(b) == 32 {
			dashKey = b
			return
		}
		if err := os.WriteFile(file, dashKey, 0o600); err != nil {
			log.Printf("[DASHBOARD] PIN key not saved (%v): PIN cookies end on restart", err)
		}
	})
	return dashKey
}

// actionValueLua writes an action's JSON value as a Lua literal: a bool, number, string, or an
// object of those (the colour widget sends {r, g, b}); anything else is nil.
func actionValueLua(value interface{}) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64) // %g kept 6 digits: 1234567 arrived as 1.23457e+06
	case string:
		return fmt.Sprintf(`"%s"`, luaEscape(v))
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("{")
		for _, k := range keys {
			switch v[k].(type) {
			case bool, float64, string:
				fmt.Fprintf(&b, `["%s"] = %s, `, luaEscape(k), actionValueLua(v[k]))
			}
		}
		b.WriteString("}")
		return b.String()
	}
	return "nil"
}

// luaEscape escapes a string for safe embedding in Lua string literals
// dashWidgetHidden asks Lua whether visible() hides the widget now; a cached answer must not
// outlive it. An error counts as hidden.
func (s *Server) dashWidgetHidden(c *gin.Context, id, widget string) bool {
	res, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.widgetHidden("%s", "%s"%s)`, luaEscape(id), luaEscape(widget), roleArg(c)))
	return err != nil || res != "false"
}

func luaEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range s {
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}
