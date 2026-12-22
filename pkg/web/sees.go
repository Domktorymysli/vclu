package web

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/gin-gonic/gin"
)

// "What vclu sees" (#442): for one person, the devices and dashboards they get from the house,
// the ones they do not and why, and names that are hard to tell apart. It describes the house's
// rules only. The apps get it for the person asking (PathSees, through the tunnel and the LAN
// listener), of the rest only the counts; the panel's Access page for any role, with the reasons
// and the module's file and line.

// PathSees is the report's remote route, GET only.
const PathSees = "/api/sees"

// SeesVersion is the report's format version.
const SeesVersion = 1

// seesRolesMax bounds the roles a report names (the cloud's limit is 30).
const seesRolesMax = 64

// seesBytesMax bounds the answer: lists are cut, with their counts kept, to fit.
const seesBytesMax = 512 << 10

// Where a fix is made.
const (
	whereModule          = "module"
	whereAccessPage      = "access_page"
	whereObjectManager   = "object_manager"
	whereAutomationsPage = "automations_page"
)

// The severities of a finding.
const (
	sevInfo     = "info"
	sevWarning  = "warning"
	sevBlocking = "blocking"
)

// seesChannel is one way into the house a seen device lists in channels. integration is the
// Access page's column ("" for the cloud's ways, which follow :remote() and the Cloud column).
type seesChannel struct {
	name        string
	integration string
}

// seesChannels are the report's channels, in this order: a new way in is one more line here.
var seesChannels = []seesChannel{
	{"app", ""}, {"voice", ""}, {"assistant", ""},
	{"homekit", string(accesscontrol.IntegrationHomeKit)},
	{"mqtt", string(accesscontrol.IntegrationMQTT)},
}

// seesText is a text in the report's languages: English for the apps, the panel's own language there.
type seesText struct{ en, pl string }

func (t seesText) in(lang string) string {
	if lang == "pl" {
		return t.pl
	}
	return t.en
}

// seesCode is a finding's code: what it says, how much it matters, what to change and where.
type seesCode struct {
	text     seesText
	severity string
	field    string
	where    string
	hint     string
}

// seesCodes are every finding's code. The apps show a generic text for one they do not know.
var seesCodes = map[string]seesCode{
	"not_exposed": {seesText{"Not shared with the cloud.", "Nie jest udostępnione w chmurze."},
		sevInfo, "access", whereAccessPage, "open_cloud_column"},
	"hidden_access_page": {seesText{"Hidden on the Access page.", "Ukryte na stronie Access."},
		sevInfo, "access", whereAccessPage, "set_cloud_column"},
	"kept_home": {seesText{"Its module keeps it at home with :remote(false).", "Moduł zostawia je w domu przez :remote(false)."},
		sevInfo, "remote", whereModule, "remove_remote_false"},
	"roles": {seesText{"Only for roles this person does not have.", "Tylko dla ról, których ta osoba nie ma."},
		sevInfo, "roles", whereModule, "add_role"},
	"pin_missing": {seesText{"It needs a PIN that is not set, so no one gets it.", "Wymaga PIN-u, którego nie ustawiono, więc nikt go nie dostaje."},
		sevBlocking, "pin", whereModule, "set_pin"},
	"state_unreadable": {seesText{"Its state cannot be read now.", "Nie da się teraz odczytać jego stanu."},
		sevWarning, "state", whereModule, "check_device"},
	"name_id_only": {seesText{"Its name is empty or only an object id.", "Nazwa jest pusta albo to tylko identyfikator obiektu."},
		sevWarning, "name", whereModule, "name_people_say"},
	"name_duplicate": {seesText{"Two devices in one area have the same name.", "Dwa urządzenia w jednym pomieszczeniu mają tę samą nazwę."},
		sevWarning, "name", whereModule, "name_unique_in_area"},
	"no_area": {seesText{"It has no area.", "Nie ma pomieszczenia."},
		sevWarning, "area", whereModule, "set_area"},
	"roles_unknown": {seesText{"Only for some roles, and vclu does not know this person's roles yet.", "Tylko dla niektórych ról, a vclu nie zna jeszcze ról tej osoby."},
		sevInfo, "roles", whereModule, "members_list"},
	"dashboard_roles": {seesText{"This dashboard is only for roles this person does not have.", "Ten dashboard jest tylko dla ról, których ta osoba nie ma."},
		sevInfo, "roles", whereModule, "add_role_dashboard"},
	"automations_hidden": {seesText{"Hidden in the Automations column on the Access page.", "Ukryte w kolumnie Automatyzacje na stronie Access."},
		sevInfo, "access", whereAccessPage, "set_automations_column"},
	"automations_module": {seesText{"Its module keeps automations away with :automations(false).", "Moduł nie dopuszcza automatyzacji przez :automations(false)."},
		sevInfo, "access", whereModule, "change_automations_module"},
	"automations_app_off": {seesText{"Automations from the app are turned off for this home.", "Automatyzacje z aplikacji są wyłączone w tym domu."},
		sevWarning, "app", whereAutomationsPage, "turn_on_app_automations"},
	"automations_off": {seesText{"Automations are turned off for this home.", "Automatyzacje są wyłączone w tym domu."},
		sevWarning, "enabled", whereAutomationsPage, "turn_on_automations"},
}

// seesHints are the short advice of each fix. The labels are the panel's own: the menu item
// "Access", the columns "Chmura"/"Cloud" and "Automatyzacje"/"Automations", the levels Full,
// Readonly and Hidden.
var seesHints = map[string]seesText{
	"open_cloud_column": {"Set Full or Readonly in the Cloud column on the Access page, or add :remote() in its module.",
		"Ustaw Full albo Readonly w kolumnie Chmura na stronie Access albo dodaj :remote() w jego module."},
	"set_cloud_column": {"Set Full or Readonly in the Cloud column on the Access page.",
		"Ustaw Full albo Readonly w kolumnie Chmura na stronie Access."},
	"remove_remote_false": {"Change :remote(false) in its module to :remote().",
		"Zmień :remote(false) w jego module na :remote()."},
	"add_role": {"Give the person one of these roles in the cloud, or add their role to :roles() in its module.",
		"Daj tej osobie jedną z tych ról w chmurze albo dodaj jej rolę do :roles() w module."},
	"set_pin": {"Set the PIN with :pin(...) in its module, or drop pin = true from :remote().",
		"Ustaw PIN przez :pin(...) w module albo usuń pin = true z :remote()."},
	"check_device": {"Check that the device works and is connected.",
		"Sprawdź, czy urządzenie działa i jest połączone."},
	"name_people_say": {"Give it a name people say, with the room.",
		"Nadaj mu nazwę, jaką mówią domownicy, z pomieszczeniem."},
	"name_unique_in_area": {"Give each device in the area its own name.",
		"Nadaj każdemu urządzeniu w pomieszczeniu inną nazwę."},
	"set_area": {"Give it the area it is in.",
		"Przypisz mu pomieszczenie, w którym jest."},
	"add_role_dashboard": {"Give the person one of these roles in the cloud, or add their role to the dashboard's :roles().",
		"Daj tej osobie jedną z tych ról w chmurze albo dodaj jej rolę do :roles() dashboardu."},
	"members_list": {"vclu learns each person's roles from the cloud with the app on the LAN; turn it on on the Cloud page.",
		"vclu poznaje role osób z chmury razem z aplikacją w sieci domowej; włącz ją na stronie Chmura."},
	"set_automations_column": {"Set Full or Readonly in the Automations column on the Access page.",
		"Ustaw Full albo Readonly w kolumnie Automatyzacje na stronie Access."},
	"change_automations_module": {"Change :automations(false) in its module.",
		"Zmień :automations(false) w jego module."},
	"turn_on_app_automations": {"On the Automations page, let members create automations in the app.",
		"Na stronie Automatyzacje pozwól domownikom tworzyć je w aplikacji."},
	"turn_on_automations": {"Turn automations on on the Automations page.",
		"Włącz automatyzacje na stronie Automatyzacje."},
}

// SeesReport is the report. Every list is present, empty when there is nothing.
type SeesReport struct {
	Version     int            `json:"version"`
	GeneratedAt string         `json:"generatedAt"`
	Roles       []string       `json:"roles"`
	RolesKnown  bool           `json:"rolesKnown"`
	Devices     []SeesDevice   `json:"devices"`
	NotSeen     []SeesFinding  `json:"notSeen"`
	Dashboards  SeesDashboards `json:"dashboards"`
	Actions     []SeesAction   `json:"actions"`
	Warnings    []SeesFinding  `json:"warnings"`
	Automations []SeesFinding  `json:"automations"`
	Counts      SeesCounts     `json:"counts"`
	Truncated   bool           `json:"truncated"`
	// AvailableRoles are the roles the panel's picker offers (panel only).
	AvailableRoles []string `json:"availableRoles,omitempty"`
}

// SeesDevice is a device the person gets. id is its path, as in the cloud's snapshot.
type SeesDevice struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Area        *string           `json:"area"`
	Type        string            `json:"type"`
	Access      string            `json:"access"` // full or readonly
	Pin         bool              `json:"pin"`
	Confirm     bool              `json:"confirm"`
	Readable    *bool             `json:"readable"` // null: the type has no state to read
	Channels    map[string]string `json:"channels"`
	Automations string            `json:"automations"` // what this person's automations from the app reach
	Aliases     []string          `json:"aliases"`
}

// SeesRef names a device or a dashboard in a finding.
type SeesRef struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Area *string `json:"area,omitempty"`
	Type string  `json:"type,omitempty"`
}

// SeesFinding is a device or dashboard not seen, or a warning, with how to fix it.
type SeesFinding struct {
	ID         string    `json:"id"`
	Code       string    `json:"code"`
	Text       string    `json:"text"`
	Severity   string    `json:"severity"`
	Device     *SeesRef  `json:"device,omitempty"`
	Devices    []SeesRef `json:"devices,omitempty"`
	Dashboard  *SeesRef  `json:"dashboard,omitempty"`
	Roles      []string  `json:"roles,omitempty"`
	Docs       *string   `json:"docs"`
	Fix        SeesFix   `json:"fix"`
	Suggestion any       `json:"suggestion"`
	Fixable    bool      `json:"fixable"`
}

// SeesFix says what to change and where; file and line only in the panel's view.
type SeesFix struct {
	Field   string   `json:"field"`
	Where   string   `json:"where"`
	Current any      `json:"current"`
	Hint    SeesHint `json:"hint"`
	File    string   `json:"file,omitempty"`
	Line    int      `json:"line,omitempty"`
}

// SeesHint is a fix's advice.
type SeesHint struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// SeesDashboards are the remote dashboards the person gets, and those :roles() leaves out.
type SeesDashboards struct {
	Seen    []SeesDashboard `json:"seen"`
	NotSeen []SeesFinding   `json:"notSeen"`
}

// SeesDashboard is a remote dashboard the person gets.
type SeesDashboard struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	Pin  bool   `json:"pin"`
	LAN  bool   `json:"lan,omitempty"` // only on the LAN listener (:remote({ cloud = false }))
}

// SeesAction is a plugin or calendar action the person may call from the app.
type SeesAction struct {
	Plugin     string `json:"plugin"`
	PluginName any    `json:"pluginName"` // from the plugin's manifest: a text or {"pl", "en"}; null for a calendar
	Name       string `json:"name"`
	Confirm    bool   `json:"confirm"`
	Pin        bool   `json:"pin"`
}

// SeesCounts are the lists' full lengths, also when the answer cuts them.
type SeesCounts struct {
	Devices           int `json:"devices"`
	NotSeen           int `json:"notSeen"`
	Dashboards        int `json:"dashboards"`
	DashboardsNotSeen int `json:"dashboardsNotSeen"`
	Actions           int `json:"actions"`
	Warnings          int `json:"warnings"`
	Automations       int `json:"automations"`
}

// seesFact is what Lua knows about a device (ExposedObjects:_seesFacts).
type seesFact struct {
	Path        string            `json:"path"`
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	OMName      string            `json:"omName"`
	Area        string            `json:"area"`
	Registry    bool              `json:"registry"`
	Closed      bool              `json:"closed"`
	Remote      string            `json:"remote"` // lua, off or page
	Offered     bool              `json:"offered"`
	PinMissing  bool              `json:"pinMissing"`
	Cloud       string            `json:"cloud"`
	CloudNamed  bool              `json:"cloudNamed"`
	Access      string            `json:"access"`
	Pin         bool              `json:"pin"`
	Confirm     bool              `json:"confirm"`
	Roles       []string          `json:"roles"`
	Automations string            `json:"automations"`
	Readable    *bool             `json:"readable"`
	Levels      map[string]string `json:"levels"`
	From        *struct {
		File string `json:"file"`
		Line int    `json:"line"`
	} `json:"from"`
}

// seesInput is everything the report is made from, read once per request.
type seesInput struct {
	facts      []seesFact
	dashboards []seesDash
	actions    []proto.AppActionInfo
	column     func(path string) string // the Automations column
	appOn      bool
	autoOn     bool
}

// seesDash is a remote dashboard with its ways (Dashboard.API.remoteList()).
type seesDash struct {
	proto.DashboardInfo
	LAN   bool `json:"lan"`
	Cloud bool `json:"cloud"`
}

// seesViewer is who the report is for.
type seesViewer struct {
	roles      []string
	rolesKnown bool
	role       string // owner, admin or member; "" in the panel
	panel      bool   // the panel's view: the module's file and line, the panel's language
	lan        bool   // asked on the LAN listener: through the tunnel LAN-only dashboards are left out
	lang       string
}

// seesRead reads the house's side of the report.
func (s *Server) seesRead() (seesInput, error) {
	var in seesInput
	if s.luaExecutor == nil {
		return in, fmt.Errorf("lua engine not ready")
	}
	var names []string
	for _, ch := range seesChannels {
		if ch.integration != "" {
			names = append(names, ch.integration)
		}
	}
	nj, _ := json.Marshal(names)
	out, err := s.luaExecutor.Execute(fmt.Sprintf(`ExposedObjects:_seesFacts("%s")`, luaEscape(string(nj))))
	if err != nil {
		return in, err
	}
	if err := decodeLuaList(out, &in.facts); err != nil {
		return in, fmt.Errorf("devices: %w", err)
	}
	if out, err = s.luaExecutor.Execute("Dashboard.API.remoteList()"); err != nil || decodeLuaList(out, &in.dashboards) != nil {
		return in, fmt.Errorf("dashboards not listed")
	}
	for _, script := range []string{"PluginSandbox:remoteActions()", "return Calendar._remoteActions()"} {
		var some []proto.AppActionInfo
		if out, err = s.luaExecutor.Execute(script); err != nil || decodeLuaList(out, &some) != nil {
			return in, fmt.Errorf("actions not listed")
		}
		in.actions = append(in.actions, some...)
	}
	if n, ok := s.pluginController.(interface{ PluginName(id string) any }); ok {
		for i := range in.actions {
			in.actions[i].PluginName = n.PluginName(in.actions[i].Plugin)
		}
	}
	in.column = func(path string) string {
		if s.accessManager == nil {
			return string(accesscontrol.AccessHidden)
		}
		return string(s.accessManager.GetAccess(accesscontrol.IntegrationAutomations, path))
	}
	in.appOn = config.AutomationsAppOn(s.serverDir)
	in.autoOn = s.automationsOn()
	return in, nil
}

// decodeLuaList decodes a Lua list; an empty Lua table encodes as {}.
func decodeLuaList(out string, v any) error {
	if t := strings.TrimSpace(out); t == "{}" || t == "" || t == "nil" {
		out = "[]"
	}
	return json.Unmarshal([]byte(out), v)
}

// seesBuild makes the report for v from in.
func seesBuild(in seesInput, v seesViewer, now time.Time) SeesReport {
	if len(v.roles) > seesRolesMax {
		v.roles = v.roles[:seesRolesMax]
	}
	r := SeesReport{
		Version: SeesVersion, GeneratedAt: now.UTC().Format(time.RFC3339), Roles: nonNil(v.roles), RolesKnown: v.rolesKnown,
		Devices: []SeesDevice{}, NotSeen: []SeesFinding{}, Actions: []SeesAction{}, Warnings: []SeesFinding{},
		Automations: []SeesFinding{}, Dashboards: SeesDashboards{Seen: []SeesDashboard{}, NotSeen: []SeesFinding{}},
	}
	var seen []seesFact
	for _, f := range in.facts {
		if f.Closed && !v.panel {
			continue // never exposed: the panel's to show, not the apps'
		}
		if code := seesReason(f, v.roles, v.rolesKnown); code != "" {
			fd := v.finding(code, f.Path, f)
			switch code {
			case "roles", "roles_unknown":
				fd.Roles, fd.Fix.Current = f.Roles, f.Roles
			case "pin_missing", "kept_home":
				fd.Fix.Current = false
			default:
				fd.Fix.Current = f.Cloud
			}
			r.NotSeen = append(r.NotSeen, fd)
			continue
		}
		seen = append(seen, f)
		r.Devices = append(r.Devices, seesDeviceOf(f, in, v))
	}
	r.Warnings = seesWarnings(seen, v)
	r.Automations = seesAutomations(seen, in, v)
	for _, d := range in.dashboards {
		if !d.Cloud && !v.panel && !v.lan {
			continue // :remote({ cloud = false }): nothing of it through the cloud
		}
		if rolesAllow(d.Roles, v.roles) {
			r.Dashboards.Seen = append(r.Dashboards.Seen, SeesDashboard{ID: d.ID, Name: d.Name, Icon: d.Icon, Pin: d.Pin, LAN: !d.Cloud})
			continue
		}
		code := "dashboard_roles"
		if !v.rolesKnown {
			code = "roles_unknown"
		}
		fd := v.finding(code, d.ID, seesFact{})
		fd.Dashboard = &SeesRef{ID: d.ID, Name: d.Name}
		fd.Roles, fd.Fix.Current = nonNil(d.Roles), nonNil(d.Roles)
		r.Dashboards.NotSeen = append(r.Dashboards.NotSeen, fd)
	}
	for _, a := range in.actions {
		// a calendar's owner and admins add whatever its roles (Calendar._callRemote)
		calendarAdmin := strings.HasPrefix(a.Plugin, proto.CalendarActions) && (v.role == "owner" || v.role == "admin")
		if rolesAllow(a.Roles, v.roles) || calendarAdmin {
			r.Actions = append(r.Actions, SeesAction{Plugin: a.Plugin, PluginName: a.PluginName, Name: a.Name, Confirm: a.Confirm, Pin: a.Pin})
		}
	}
	r.Counts = SeesCounts{Devices: len(r.Devices), NotSeen: len(r.NotSeen), Dashboards: len(r.Dashboards.Seen),
		DashboardsNotSeen: len(r.Dashboards.NotSeen), Actions: len(r.Actions), Warnings: len(r.Warnings), Automations: len(r.Automations)}
	if !v.panel {
		// a person learns only how many others there are, not what they are (#442)
		r.NotSeen, r.Dashboards.NotSeen = []SeesFinding{}, []SeesFinding{}
	}
	return r
}

// seesReason is why the person does not get f, "" when they do: the rule of
// ExposedObjects:remoteList() and rolesAllow.
func seesReason(f seesFact, roles []string, known bool) string {
	switch {
	case f.Closed:
		return "hidden_access_page"
	case f.Remote == "off":
		return "kept_home"
	case f.PinMissing:
		return "pin_missing"
	case !f.Offered && f.CloudNamed:
		return "hidden_access_page"
	case !f.Offered:
		return "not_exposed"
	case !rolesAllow(f.Roles, roles) && !known:
		return "roles_unknown"
	case !rolesAllow(f.Roles, roles):
		return "roles"
	}
	return ""
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// seesName is the name a device goes by: its own, else its path.
func seesName(f seesFact) string {
	if strings.TrimSpace(f.Name) != "" {
		return f.Name
	}
	return f.Path
}

func seesDeviceOf(f seesFact, in seesInput, v seesViewer) SeesDevice {
	access := "full"
	if f.Access == "readonly" {
		access = "readonly"
	}
	ch := map[string]string{}
	for _, c := range seesChannels {
		if c.integration == "" {
			ch[c.name] = access
			continue
		}
		ch[c.name] = string(accesscontrol.AccessHidden)
		if l := f.Levels[c.integration]; l == "full" || l == "readonly" {
			ch[c.name] = l
		}
		if c.integration == string(accesscontrol.IntegrationHomeKit) && ch[c.name] == "full" && (f.Pin || f.Confirm) {
			ch[c.name] = "readonly" // the Home app cannot ask for the PIN or a confirmation
		}
	}
	return SeesDevice{ID: f.Path, Name: seesName(f), Area: optString(f.Area), Type: f.Type, Access: access,
		Pin: f.Pin, Confirm: f.Confirm, Readable: f.Readable, Channels: ch, Automations: seesAutomationLevel(f, in),
		Aliases: []string{}}
}

// seesColumn is f's level for automations: Lua's :automations(), else the Automations column.
func seesColumn(f seesFact, in seesInput) (level string, lua bool) {
	if f.Automations != "" {
		return f.Automations, true
	}
	return in.column(f.Path), false
}

// seesAutomationLevel is what an automation this person writes in the app reaches of a device
// they get: the column, lowered to what they do from the app (Cloud._memberLevel), nothing with
// the app's setting off.
func seesAutomationLevel(f seesFact, in seesInput) string {
	col, _ := seesColumn(f, in)
	if !in.appOn || !in.autoOn || (col != "full" && col != "readonly") {
		return "hidden"
	}
	if col == "full" && f.Access == "full" {
		return "full"
	}
	return "readonly"
}

// finding makes a finding of code about key (a device path, a dashboard id or a lower-case name).
func (v seesViewer) finding(code, key string, f seesFact) SeesFinding {
	c := seesCodes[code]
	fd := SeesFinding{ID: code + ":" + key, Code: code, Text: c.text.in(v.lang), Severity: c.severity,
		Fix: SeesFix{Field: c.field, Where: c.where, Hint: SeesHint{Code: c.hint, Text: seesHints[c.hint].in(v.lang)}}}
	if f.Path != "" {
		fd.Device = &SeesRef{ID: f.Path, Name: seesName(f), Area: optString(f.Area), Type: f.Type}
		if v.panel && c.where == whereModule && f.From != nil {
			fd.Fix.File, fd.Fix.Line = seesFile(f.From.File), f.From.Line
		}
	}
	return fd
}

// seesFile is a module's file as the panel shows it: from modules/ (or its name) on.
func seesFile(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/modules/"); i >= 0 {
		return p[i+1:]
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// objectIDRe is a bare Object Manager id (DOU0475, PAN9127).
var objectIDRe = regexp.MustCompile(`^[A-Za-z]{2,6}[0-9]{2,6}$`)

// seesIDOnly is whether name says nothing a person would: empty, the path or an object id.
func seesIDOnly(f seesFact) bool {
	n := strings.TrimSpace(f.Name)
	if n == "" || n == f.Path || objectIDRe.MatchString(n) {
		return true
	}
	last := f.Path
	if i := strings.LastIndexAny(last, ".:"); i >= 0 {
		last = last[i+1:]
	}
	return n == last
}

// seesNameWhere is where a device's name is changed: in the OM project when it came from there.
func seesNameWhere(f seesFact) string {
	if f.Registry && (f.Name == "" || f.Name == f.OMName || f.Name == f.Path) {
		return whereObjectManager
	}
	return whereModule
}

// seesWarnings are the name warnings and the unreadable states of the devices the person gets.
func seesWarnings(seen []seesFact, v seesViewer) []SeesFinding {
	out := []SeesFinding{}
	type group struct {
		name  string
		areas map[string][]seesFact
	}
	byName := map[string]*group{}
	var names []string
	for _, f := range seen {
		if seesIDOnly(f) {
			fd := v.finding("name_id_only", f.Path, f)
			fd.Fix.Where, fd.Fix.Current = seesNameWhere(f), f.Name
			if fd.Fix.Where != whereModule {
				fd.Fix.File, fd.Fix.Line = "", 0
			}
			out = append(out, fd)
		} else {
			key := strings.ToLower(strings.TrimSpace(f.Name))
			g := byName[key]
			if g == nil {
				g = &group{name: key, areas: map[string][]seesFact{}}
				byName[key] = g
				names = append(names, key)
			}
			area := strings.ToLower(strings.TrimSpace(f.Area))
			g.areas[area] = append(g.areas[area], f)
		}
		if strings.TrimSpace(f.Area) == "" {
			fd := v.finding("no_area", f.Path, f)
			out = append(out, fd)
		}
		if f.Readable != nil && !*f.Readable {
			fd := v.finding("state_unreadable", f.Path, f)
			if f.Registry {
				fd.Fix.Where, fd.Fix.File, fd.Fix.Line = whereObjectManager, "", 0
			}
			out = append(out, fd)
		}
	}
	sort.Strings(names)
	for _, key := range names {
		g := byName[key]
		var dups []seesFact
		areas := make([]string, 0, len(g.areas))
		for a := range g.areas {
			areas = append(areas, a)
		}
		sort.Strings(areas)
		for _, a := range areas {
			if len(g.areas[a]) > 1 {
				dups = append(dups, g.areas[a]...)
			}
		}
		if len(dups) == 0 {
			continue
		}
		fd := v.finding("name_duplicate", key, seesFact{})
		fd.Fix.Current = dups[0].Name
		allOM := true
		for _, f := range dups {
			fd.Devices = append(fd.Devices, SeesRef{ID: f.Path, Name: seesName(f), Area: optString(f.Area), Type: f.Type})
			allOM = allOM && seesNameWhere(f) == whereObjectManager
		}
		if allOM {
			fd.Fix.Where = whereObjectManager
		}
		out = append(out, fd)
	}
	return out
}

// seesAutomations say why this person's automations from the app do not reach a device they get.
func seesAutomations(seen []seesFact, in seesInput, v seesViewer) []SeesFinding {
	out := []SeesFinding{}
	if !in.autoOn {
		fd := v.finding("automations_off", "home", seesFact{})
		fd.Fix.Current = false
		out = append(out, fd)
	} else if !in.appOn {
		fd := v.finding("automations_app_off", "home", seesFact{})
		fd.Fix.Current = false
		out = append(out, fd)
	}
	for _, f := range seen {
		col, lua := seesColumn(f, in)
		if col == "full" || col == "readonly" {
			continue
		}
		code := "automations_hidden"
		if lua {
			code = "automations_module"
		}
		fd := v.finding(code, f.Path, f)
		fd.Fix.Current = "hidden"
		out = append(out, fd)
	}
	return out
}

// seesEncode encodes r within seesBytesMax, cutting the longest lists first; counts stay whole.
func seesEncode(r SeesReport) ([]byte, error) {
	for {
		b, err := json.Marshal(r)
		if err != nil || len(b) <= seesBytesMax {
			return b, err
		}
		r.Truncated = true
		lens := []int{len(r.NotSeen), len(r.Warnings), len(r.Automations), len(r.Devices), len(r.Dashboards.NotSeen),
			len(r.Dashboards.Seen), len(r.Actions)}
		i := 0
		for j, n := range lens {
			if n > lens[i] {
				i = j
			}
		}
		if lens[i] == 0 {
			return b, nil // nothing left to cut
		}
		keep := lens[i] * 3 / 4
		switch i {
		case 0:
			r.NotSeen = r.NotSeen[:keep]
		case 1:
			r.Warnings = r.Warnings[:keep]
		case 2:
			r.Automations = r.Automations[:keep]
		case 3:
			r.Devices = r.Devices[:keep]
		case 4:
			r.Dashboards.NotSeen = r.Dashboards.NotSeen[:keep]
		case 5:
			r.Dashboards.Seen = r.Dashboards.Seen[:keep]
		case 6:
			r.Actions = r.Actions[:keep]
		}
	}
}

// seesLimits count the remote route: 10 a minute per person, 60 per home.
type seesLimits struct {
	once         sync.Once
	now          func() time.Time // nil: time.Now (tests stop the clock)
	person, home *rateLimiter
}

func (l *seesLimits) allow(person string) bool {
	l.once.Do(func() {
		l.person = &rateLimiter{buckets: map[string]*bucket{}, rate: 10.0 / 60, burst: 10, now: l.now}
		l.home = &rateLimiter{buckets: map[string]*bucket{}, rate: 1, burst: 60, now: l.now}
	})
	// a refused request takes nothing: neither bucket is touched unless both have a token
	if l.person.empty(person) || l.home.empty("home") {
		return false
	}
	return l.person.allow(person) && l.home.allow("home")
}

// seesNoStore keeps an answer out of every cache: it is one person's.
func seesNoStore(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
}

// handleSees answers the report for the person asking, through the tunnel or the LAN listener.
// Who they are and their roles come from the house's own check (tunnelViewer, localViewer); the
// query and the body are never read.
func (s *Server) handleSees(c *gin.Context) {
	seesNoStore(c)
	actor := c.GetString(ctxRemoteActor)
	if !remoteActorRe.MatchString(actor) { // a client of the device API is not a person
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": proto.ReasonNotFound})
		return
	}
	v := seesViewer{role: remoteRole(c), lang: "en", lan: c.GetBool(ctxLAN)}
	if v.lan {
		if roles, ok := c.Get(ctxViewerRoles); ok {
			v.roles, v.rolesKnown = roles.([]string), true
		}
	} else if s.local != nil {
		roles, member, known := s.local.MemberRoles(actor)
		if known && !member {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": proto.ReasonNotFound})
			return
		}
		v.roles, v.rolesKnown = roles, known
	}
	if !s.seesLimit.allow(actor) {
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": proto.ReasonRateLimited})
		return
	}
	s.answerSees(c, v)
}

func (s *Server) answerSees(c *gin.Context, v seesViewer, extra ...func(seesInput, *SeesReport)) {
	in, err := s.seesRead()
	if err != nil {
		log.Printf("[Sees] report not made: %v", err)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "unavailable"})
		return
	}
	r := seesBuild(in, v, time.Now())
	for _, f := range extra {
		f(in, &r)
	}
	b, err := seesEncode(r)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": proto.ReasonError})
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", b)
}

// seesRoleRe is a role the panel may ask about: as the cloud names them.
var seesRoleRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// handleAPIAccessSees is the panel's "What each person sees": the report for a role (or for a
// member without roles), with the module's file and line. Only the panel's own session.
//
//	@Summary		What each person sees
//	@Description	The report the vclu app gets for a member with the given home role (none or "everyone": a member without roles), with the module's file and line in each fix. Needs the panel's session, not an API key.
//	@Tags			access
//	@Produce		json
//	@Param			role	query		string	false	"A home role, or everyone"
//	@Success		200		{object}	web.SeesReport
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Failure		503		{object}	web.APIError
//	@Router			/api/access/sees [get]
func (s *Server) handleAPIAccessSees(c *gin.Context) {
	seesNoStore(c)
	if c.GetString("auth_method") != "session" && config.IsAuthEnabled(s.serverDir) {
		c.JSON(http.StatusForbidden, gin.H{"error": "the panel's session only"})
		return
	}
	role := c.Query("role")
	v := seesViewer{roles: []string{}, rolesKnown: true, panel: true, lang: s.getLang(c)}
	if role != "" && role != "everyone" {
		if !seesRoleRe.MatchString(role) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid role"})
			return
		}
		v.roles = []string{role}
	}
	s.answerSees(c, v, func(in seesInput, r *SeesReport) { r.AvailableRoles = s.seesRoles(in) })
}

// seesRoles are the roles the panel offers: those of the members list, of the devices and of
// the dashboards and actions.
func (s *Server) seesRoles(in seesInput) []string {
	set := map[string]bool{}
	add := func(roles []string) {
		for _, r := range roles {
			set[r] = true
		}
	}
	if s.local != nil {
		for _, m := range s.local.Members() {
			add(m.Roles)
		}
	}
	for _, f := range in.facts {
		add(f.Roles)
	}
	for _, d := range in.dashboards {
		add(d.Roles)
	}
	for _, a := range in.actions {
		add(a.Roles)
	}
	out := make([]string, 0, len(set))
	for r := range set {
		if seesRoleRe.MatchString(r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	if len(out) > seesRolesMax {
		out = out[:seesRolesMax]
	}
	return out
}
