package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

type accessListResp struct {
	Objects []struct {
		Path   string            `json:"path"`
		Access map[string]string `json:"access"`
	} `json:"objects"`
	Integrations []string `json:"integrations"`
	Columns      []struct {
		Key   string `json:"key"`
		Icon  string `json:"icon"`
		Label string `json:"label"`
		Hint  string `json:"hint"`
		Lua   bool   `json:"lua"`
	} `json:"columns"`
}

func accessListEnv(t *testing.T) *historyEnv {
	t.Helper()
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	if _, err := engine.Execute(`
		expose(VirtualObject:new("v1", { value = 0 }), "light", { name = "Lampa" })
		expose(VirtualObject:new("v2", { value = 0 }), "cover", { name = "Roleta" })
	`); err != nil {
		t.Fatal(err)
	}
	e := newHistoryEnv(t)
	e.s.luaExecutor = engine
	return e
}

func getAccessList(t *testing.T, e *historyEnv, url string) accessListResp {
	t.Helper()
	var resp accessListResp
	if err := json.Unmarshal(e.do(t, "GET", url, "", "session").Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Objects) != 2 {
		t.Fatalf("objects = %+v", resp.Objects)
	}
	return resp
}

// /api/access sends the column list (order, icons, translated labels, which ones Lua may decide)
// and an access level of every column for every object.
func TestAccessListColumns(t *testing.T) {
	e := accessListEnv(t)
	e.s.accessManager = accesscontrol.NewManager(t.TempDir())
	e.s.accessManager.SetAccess(accesscontrol.IntegrationHomeKit, "vclu:Lampa", accesscontrol.AccessReadonly)

	for _, lang := range []string{"en", "pl"} {
		resp := getAccessList(t, e, "/api/access?lang="+lang)
		if !slices.Equal(resp.Integrations, []string{"mqtt", "homekit", "matter", "cloud", "automations"}) {
			t.Errorf("integrations = %v", resp.Integrations)
		}
		if len(resp.Columns) != len(accessColumns) {
			t.Fatalf("columns = %+v", resp.Columns)
		}
		for i, col := range resp.Columns {
			want := accessColumns[i]
			if col.Key != string(want.Key) || col.Icon != want.Icon || col.Lua != want.Lua {
				t.Errorf("column %d = %+v, want %+v", i, col, want)
			}
			if col.Label == "" || col.Label == want.Text || (want.Hint != "" && col.Hint == want.Hint) {
				t.Errorf("%s: column %s not translated: %+v", lang, col.Key, col)
			}
		}
		for _, obj := range resp.Objects {
			if len(obj.Access) != len(accessColumns) {
				t.Errorf("%s access = %v", obj.Path, obj.Access)
			}
			for _, col := range accessColumns {
				if obj.Access[string(col.Key)] != string(e.s.accessManager.GetAccess(col.Key, obj.Path)) {
					t.Errorf("%s %s = %q", obj.Path, col.Key, obj.Access[string(col.Key)])
				}
			}
		}
	}
	for _, obj := range getAccessList(t, e, "/api/access").Objects {
		if want := map[bool]string{true: "readonly", false: "full"}[obj.Path == "vclu:Lampa"]; obj.Access["homekit"] != want {
			t.Errorf("%s homekit = %q, want %q", obj.Path, obj.Access["homekit"], want)
		}
	}
}

// Without an access manager the list keeps its old answer: MQTT and HomeKit open, cloud and
// automations closed.
func TestAccessListWithoutManager(t *testing.T) {
	e := accessListEnv(t)
	e.s.accessManager = nil
	want := map[string]string{"mqtt": "full", "homekit": "full", "matter": "full", "cloud": "hidden", "automations": "hidden"}
	for _, obj := range getAccessList(t, e, "/api/access").Objects {
		if len(obj.Access) != len(want) {
			t.Errorf("%s access = %v, want %v", obj.Path, obj.Access, want)
		}
		for k, v := range want {
			if obj.Access[k] != v {
				t.Errorf("%s %s = %q, want %q", obj.Path, k, obj.Access[k], v)
			}
		}
	}
}

// Every column can be saved through /api/access and has its texts in both languages.
func TestAccessColumnsKnown(t *testing.T) {
	newHistoryEnv(t) // loads the locales
	for _, col := range accessColumns {
		if !slices.Contains(accesscontrol.AllIntegrations(), col.Key) {
			t.Errorf("column %s is not an access control integration", col.Key)
		}
		for _, lang := range []string{"en", "pl"} {
			for _, key := range []string{col.Text, col.Hint} {
				if key != "" && i18n.Get(lang, key) == key {
					t.Errorf("%s: %s missing", lang, key)
				}
			}
		}
	}
}

var accessTableRootRe = regexp.MustCompile(`<div class="card mb-3" id="([^"]*)" data-access-table data-integrations="([^"]*)"\s+data-cell="([^"]*)" data-filter="([^"]*)" data-bots="([^"]*)">`)

// /access, /homekit and /mqtt each carry one access table from the shared template, with their
// own columns, and load access.js.
func TestAccessTableOnPages(t *testing.T) {
	e := newHistoryEnv(t)
	cases := []struct {
		url, id, integrations, cell, filter, bots, link string
	}{
		{"/access", "access-table", "mqtt,homekit,matter,cloud,automations", "badge", "all", "true", "/access/profiles"},
		{"/homekit", "homekit-objects", "homekit", "select", "visible", "false", `href="/access"`},
		{"/mqtt", "mqtt-objects", "mqtt", "select", "visible", "false", `href="/access"`},
	}
	for _, c := range cases {
		w := e.do(t, "GET", c.url+"?lang=pl", "", "session")
		body := w.Body.String()
		if w.Code != 200 {
			t.Fatalf("%s: %d", c.url, w.Code)
		}
		roots := accessTableRootRe.FindAllStringSubmatch(body, -1)
		if len(roots) != 1 {
			t.Fatalf("%s: %d access tables", c.url, len(roots))
		}
		got := roots[0][1:]
		if want := []string{c.id, c.integrations, c.cell, c.filter, c.bots}; !slices.Equal(got, want) {
			t.Errorf("%s: table %v, want %v", c.url, got, want)
		}
		for _, want := range []string{`data-ac="texts"`, `"level_full":"Full"`, "Wszystkie obiekty", c.link, "/static/js/access.js"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", c.url, want)
			}
		}
	}
	body := e.do(t, "GET", "/access", "", "session").Body.String()
	// a field labelled for the screen reader per filter, the tabs tied to their panes
	for _, want := range []string{`for="access-table-search"`, `for="access-table-type"`, `for="access-table-visibility"`,
		`aria-controls="pane-sees" aria-selected="false"`, `aria-controls="pane-objects" aria-selected="true"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/access lacks %q", want)
		}
	}
	for _, gone := range []string{"bulkSetAccess(", "homekit_note", "restarting the HomeKit bridge"} {
		if strings.Contains(body, gone) {
			t.Errorf("/access still has %q", gone)
		}
	}
	if body := e.do(t, "GET", "/homekit", "", "session").Body.String(); !strings.Contains(body, `id="homekitAccessNotice"`) {
		t.Error("/homekit lacks the access change notice")
	}
}

// The legend shows only what the view can show: letters where cells are badges, LUA where a column
// or the report has Lua. /homekit and /mqtt (selects, no Lua column) have none; the report's card
// has its own (on /cloud only LUA, TestCloudPageListsSharedDashboards).
func TestAccessLegendPerPage(t *testing.T) {
	e := newHistoryEnv(t)
	legend := regexp.MustCompile(`(?s)<span class="access-legend">.*?</span>\s*</span>`)
	cases := []struct {
		url                string
		legends            int
		letters, lua, hint bool
	}{
		{"/access", 2, true, true, true}, // the table's and the report's
		{"/homekit", 0, false, false, false},
		{"/mqtt", 0, false, false, false},
	}
	for _, c := range cases {
		w := e.do(t, "GET", c.url+"?lang=en", "", "session")
		if w.Code != 200 {
			t.Fatalf("%s: %d", c.url, w.Code)
		}
		body := w.Body.String()
		got := legend.FindAllString(body, -1)
		if len(got) != c.legends {
			t.Errorf("%s: %d legends, want %d", c.url, len(got), c.legends)
			continue
		}
		all := strings.Join(got, "")
		if strings.Contains(all, `lvl lvl-f">F<`) != c.letters || strings.Contains(all, `lvl-lua">LUA<`) != c.lua {
			t.Errorf("%s: legend %s", c.url, all)
		}
		if strings.Contains(body, "access-hint") != c.hint {
			t.Errorf("%s: header hint shown = %v", c.url, !c.hint)
		}
	}
	if body := e.do(t, "GET", "/access", "", "session").Body.String(); strings.Contains(body, ".sees-head {") {
		t.Error("the report's card still carries its own <style>")
	}
}

// /access/profiles takes its words from the locales and draws levels as the access letters.
func TestAccessProfilesPageTexts(t *testing.T) {
	e := newHistoryEnv(t)
	body := e.do(t, "GET", "/access/profiles?lang=pl", "", "session").Body.String()
	for _, want := range []string{`id="profilesTexts"`, `"profiles_none":"Brak profili."`, `"profile_builtin":"wbudowany"`,
		`"profile_default":"Domyślnie:"`, `"profile_used_by":"Używają:"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/access/profiles lacks %q", want)
		}
	}
	src, err := os.ReadFile("../../web/static/js/access-profiles.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"No profiles configured", "built-in", "Default:", "Used by:", "bg-success", "bg-warning", "bg-info"} {
		if strings.Contains(string(src), gone) {
			t.Errorf("access-profiles.js still has %q", gone)
		}
	}
	if !strings.Contains(string(src), "lvl lvl-f") {
		t.Error("access-profiles.js does not draw levels as letters")
	}
}

// access.js looks everything up inside its table, so two tables can share a page.
func TestAccessJSScopedToRoot(t *testing.T) {
	src, err := os.ReadFile("../../web/static/js/access.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, global := range []string{"getElementById", "objectsTableBody", "searchFilter", "selectAll", "#objects"} {
		if strings.Contains(string(src), global) {
			t.Errorf("access.js uses %q", global)
		}
	}
}

// The cell rules of access.js: what Lua decides cannot be set from the page (only a kept level
// hidden), the visibility filter and which rows a bulk change sends.
func TestAccessTableClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/access_table.js", "../../web/static/js/access.js").Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	type cell struct {
		Level    string   `json:"level"`
		Kept     string   `json:"kept"`
		Lua      bool     `json:"lua"`
		Settable []string `json:"settable"`
	}
	var got struct {
		State   map[string]map[string]cell
		Visible map[string]map[string]bool
		Bulk    map[string]struct {
			Paths   []string
			Refused int
		}
		HTML      map[string]string
		Head, Row string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	checkCell := func(obj, key string, want cell) {
		t.Helper()
		c := got.State[obj][key]
		if c.Level != want.Level || c.Kept != want.Kept || c.Lua != want.Lua || !slices.Equal(c.Settable, want.Settable) {
			t.Errorf("%s %s = %+v, want %+v", obj, key, c, want)
		}
	}
	all := []string{"full", "readonly", "hidden"}
	checkCell("plain", "cloud", cell{"readonly", "readonly", false, all})
	checkCell("cloudLua", "cloud", cell{"full", "hidden", true, []string{}})
	checkCell("cloudLuaKept", "cloud", cell{"hidden", "full", true, []string{"hidden"}})
	checkCell("autoLua", "automations", cell{"full", "readonly", true, []string{"hidden"}})
	checkCell("autoLua", "cloud", cell{"hidden", "hidden", false, all})

	vis := map[string]map[string]bool{
		"plain":    {"homekitVisible": false, "allVisible": true, "allHidden": false, "all": true},
		"cloudLua": {"homekitVisible": false, "allVisible": true, "allHidden": false, "all": true},
		"hidden":   {"homekitVisible": false, "allVisible": false, "allHidden": true, "all": true},
		// Lua's :remote(false) wins over the kept Full
		"cloudLuaKept": {"allVisible": false, "allHidden": true},
	}
	for obj, want := range vis {
		for k, v := range want {
			if got.Visible[obj][k] != v {
				t.Errorf("visibility %s %s = %v, want %v", obj, k, got.Visible[obj][k], v)
			}
		}
	}

	p := func(n ...string) []string {
		out := []string{}
		for _, s := range n {
			out = append(out, "CLU212345678.DOU000"+s)
		}
		return out
	}
	bulk := map[string]struct {
		paths   []string
		refused int
	}{
		"cloud:full":       {p("1", "4", "5"), 1}, // DOU0003 keeps Full already
		"cloud:hidden":     {p("1", "3"), 0},
		"automations:full": {p("1", "2", "3", "5"), 1},
		"mqtt:hidden":      {p("1"), 0},
	}
	for k, want := range bulk {
		b := got.Bulk[k]
		if !slices.Equal(b.Paths, want.paths) || b.Refused != want.refused {
			t.Errorf("bulk %s = %v refused %d, want %v refused %d", k, b.Paths, b.Refused, want.paths, want.refused)
		}
	}

	for _, mode := range []string{"badge", "select"} {
		control := map[string]string{"badge": "access-badge", "select": "access-select"}[mode]
		h := func(k string) string { return got.HTML[mode+":"+k] }
		if c := h("cloudLua:cloud"); !strings.Contains(c, ">LUA<") || strings.Contains(c, control) {
			t.Errorf("%s: a cloud cell Lua decides has a control: %s", mode, c)
		}
		if c := h("cloudLuaKept:cloud"); !strings.Contains(c, ">LUA<") || !strings.Contains(c, `data-options="full,hidden"`) {
			t.Errorf("%s: a kept cloud level is not offered only to hide: %s", mode, c)
		}
		if c := h("autoLua:automations"); !strings.Contains(c, ">LUA<") || !strings.Contains(c, `data-options="readonly,hidden"`) {
			t.Errorf("%s: a kept automations level is not offered only to hide: %s", mode, c)
		}
		if c := h("plain:mqtt"); strings.Contains(c, "LUA") || !strings.Contains(c, control) || !strings.Contains(c, `data-options="full,readonly,hidden"`) {
			t.Errorf("%s: plain cell = %s", mode, c)
		}
	}
	if c := got.HTML["badge:plain:mqtt"]; !strings.Contains(c, "lvl-f") || !strings.Contains(c, ">F<") {
		t.Errorf("full badge = %s", c)
	}
	if c := got.HTML["select:cloudLuaKept:cloud"]; strings.Contains(c, `value="readonly"`) {
		t.Errorf("kept select offers readonly: %s", c)
	}
	// a badge is named "<integration>: <level>" and says it opens a menu
	if c := got.HTML["badge:plain:mqtt"]; !strings.Contains(c, `aria-label="MQTT: level_full"`) || !strings.Contains(c, `aria-haspopup="true"`) {
		t.Errorf("badge without an accessible name: %s", c)
	}
	if !strings.Contains(got.Head, `data-ac="select-all" aria-label="Select all shown"`) ||
		strings.Count(got.Head, `role="button" tabindex="0"`) != 2 {
		t.Errorf("head = %s", got.Head)
	}
	if !strings.Contains(got.Row, `row-checkbox" aria-label="Select Lampa"`) {
		t.Errorf("row checkbox without a label: %s", got.Row)
	}
}

// What a role sees, drawn in node:
// - findings with one reason and fix are one row, and different roles stay apart;
// - app actions are grouped by the plugin's id, not its name (a name like "constructor" too);
// - a dashboard icon that is not an icon name is not put in a class;
// - a lone finding shows its module line.
func TestWhatSeesRendering(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "testdata/what_sees.js", "../../web/static/js/access.js").Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got struct {
		Cloud, Err, One, Levels, Pinned, Roles string
		Counts                                 map[string]string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got.Err != "" {
		t.Fatalf("render failed: %s", got.Err)
	}
	if n := strings.Count(got.Cloud, "only for roles"); n != 2 {
		t.Errorf("not-seen rows = %d, want 2 (tytus grouped, biuro apart)", n)
	}
	for _, want := range []string{`title="@vclu/zakupy"`, `title="@x/y"`, `title="@z/c"`, "bi-grid sees-icon"} {
		if !strings.Contains(got.Cloud, want) {
			t.Errorf("cloud card lacks %q", want)
		}
	}
	if strings.Contains(got.Cloud, "position-fixed") {
		t.Error("a dashboard icon put classes into the page")
	}
	if !strings.Contains(got.One, "modules/d/s.lua:3") {
		t.Errorf("a lone finding hides its line: %s", got.One)
	}

	// the badges: the page's letters, counts neutral or outlined (never a green Full-like fill),
	// a PIN that shows on the dark card, a neutral outlined "+N"
	if want := `<span class="lvl lvl-f" title="full">F</span><span class="lvl lvl-r" title="readonly">R</span><span class="lvl lvl-h" title="hidden">H</span>`; got.Levels != want {
		t.Errorf("levels = %s", got.Levels)
	}
	count := regexp.MustCompile(`class="sees-count ([^"]*)"`)
	for sev, want := range map[string]string{"info": "text-bg-secondary", "warning": "border-warning text-warning", "blocking": "border-danger text-danger"} {
		m := count.FindStringSubmatch(got.Counts[sev])
		if m == nil || !strings.Contains(m[1], want) {
			t.Errorf("%s count = %v, want %q", sev, m, want)
		}
	}
	for _, html := range []string{got.Cloud, got.Pinned, got.Counts["warning"]} {
		for _, filled := range []string{"bg-success", "bg-warning", "bg-danger", "text-bg-dark", "text-bg-light"} {
			if strings.Contains(html, filled) {
				t.Errorf("report uses %s", filled)
			}
		}
	}
	if !strings.Contains(got.Pinned, `<span class="badge text-bg-secondary"><i class="bi bi-lock"></i> PIN</span>`) {
		t.Errorf("PIN badge = %s", got.Pinned)
	}
	if !strings.Contains(got.Roles, `class="badge bg-transparent border text-body-secondary cloud-roles-toggle" data-more="+2" aria-expanded="false"`) ||
		!strings.HasPrefix(got.Roles, `<span class="cloud-roles"><span class="lvl lvl-role">a</span>`) || strings.Contains(got.Roles, "text-bg-") {
		t.Errorf("roles = %s", got.Roles)
	}
	if strings.Contains(got.Cloud+got.Pinned, `sees-table"`) && !strings.Contains(got.Pinned, "table-card-edge") {
		t.Error("the report's tables lack the card edge padding")
	}
}
