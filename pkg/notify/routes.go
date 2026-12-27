package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Domktorymysli/vclu/pkg/plugins"
)

// Routes of Notify (runtime/core/Notify.lua, decision 0006): a sender's list of channels. Code
// sets a sender's default (Notify.route), the Powiadomienia page may set its own, which wins.
// Lua asks for the page's word per notification; plugins and the draft sandbox never reach this.

// RoutesFileName is the routes' file in the data directory's workspace/.
const RoutesFileName = "notify-routes.json"

// RoutesPath is where the routes of the data directory dir are kept.
func RoutesPath(dir string) string { return filepath.Join(dir, "workspace", RoutesFileName) }

// Built-in channels: a push to every member of the home in the app, or to its admins.
const (
	ChannelPush       = "push"
	ChannelPushAdmins = "push:admins"
)

// Senders vclu has on its own: modules without :from() and Cloud.notify, and :maxOn. A plugin's
// is "plugin:<id>", a calendar's "calendar:<id>", a module's :from() its text (no ':').
const (
	SenderGeneral = "general"
	SenderMaxOn   = "system:maxOn"
)

// Owners of a channel.
const (
	OwnerBuiltin = "builtin"
	OwnerModule  = "module"
	OwnerPlugin  = "plugin"
)

// Where a sender's route comes from.
const (
	RoutePage    = "page"
	RouteCode    = "code"
	RouteDefault = "default"
)

// MuteForever is a mute's until when it lasts until unmuted.
const MuteForever = "forever"

const (
	maxSenders    = 100 // routed, seen, muted
	maxRoute      = 16  // channels in one route
	maxRegistered = 256 // channels Lua tells: 16 from modules, 4 a plugin
	maxName       = 80
	maxSender     = 160 // bytes
	routesVersion = 2
)

var channelNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Route is one channel of a sender's route; High: for high priority only.
type Route struct {
	Channel string `json:"channel"`
	High    bool   `json:"high,omitempty"`
}

// Routes is what the user set on the Powiadomienia page: sender -> its channels. A sender not
// listed follows the code's route, else the default.
type Routes struct {
	Senders map[string][]Route `json:"senders"`
}

// Channel is a channel Lua has (no code, no messages): a module's or a plugin's.
type Channel struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Owner  string `json:"owner"`            // OwnerModule, OwnerPlugin (OwnerBuiltin in Overview)
	Plugin string `json:"plugin,omitempty"` // a plugin's channel: the plugin's id
	Module string `json:"module,omitempty"` // a module's channel: its file under modules/
}

// Seen is a sender that sent, for the page's list; Label: a calendar's name.
type Seen struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// PlanRequest is what Notify.lua asks for one notification.
type PlanRequest struct {
	Sender   string `json:"sender"`
	Priority string `json:"priority,omitempty"`
	Label    string `json:"label,omitempty"` // the sender's name (a calendar's)
}

// Plan is the page's word on one notification: its route when the page set one, or muted.
type Plan struct {
	Page  bool    `json:"page,omitempty"`
	Route []Route `json:"route,omitempty"`
	Muted bool    `json:"muted,omitempty"`
}

// RouteStore keeps the page's routes and mutes on disk and what Lua tells about channels.
type RouteStore struct {
	path  string
	logf  func(string, ...any)
	now   func() time.Time
	stats *Stats

	mu       sync.Mutex
	routes   Routes
	channels []Channel
	plugins  []string           // plugins allowed "notify", as Lua last told
	code     map[string][]Route // routes set in code (Notify.route), as Lua last told
	mutes    map[string]string  // sender -> until (RFC 3339 or MuteForever)
	seen     []Seen             // senders that sent, oldest first
	broken   bool               // the file was not read: kept as .bak before the first save
}

type routesFile struct {
	Version int               `json:"version"`
	Routes  json.RawMessage   `json:"routes,omitempty"`
	Mutes   map[string]string `json:"mutes,omitempty"`
	Seen    []Seen            `json:"seen,omitempty"`
	Topics  []Seen            `json:"topics,omitempty"` // version 1 (people), read once
}

// NewRouteStore loads the routes from path ("" keeps them in memory); a broken file is logged,
// the defaults apply and the first save moves it to <path>.bak. A file of version 1 (people) keeps its mutes and senders only.
func NewRouteStore(path string, logf func(string, ...any)) *RouteStore {
	if logf == nil {
		logf = log.Printf
	}
	s := &RouteStore{path: path, logf: logf, now: time.Now}
	s.stats = newStats(time.Now)
	if path == "" {
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("[NOTIFY] routes not read, using the defaults: %v", err)
			s.broken = true
		}
		return s
	}
	var f routesFile
	if err := json.Unmarshal(b, &f); err != nil {
		logf("[NOTIFY] routes not read, using the defaults: %v", err)
		s.broken = true
		return s
	}
	switch f.Version {
	case routesVersion:
		var r Routes
		if err := json.Unmarshal(f.Routes, &r); err != nil {
			logf("[NOTIFY] routes not read, using the defaults: %v", err)
			s.broken = true
		} else if err := ValidateRoutes(r); err != nil {
			logf("[NOTIFY] routes not used, using the defaults: %v", err)
			s.broken = true
		} else {
			s.routes = cloneRoutes(r)
		}
	case 1:
		logf("[NOTIFY] routes of people are no longer used; mutes kept")
		f.Seen = f.Topics
	default:
		logf("[NOTIFY] routes of version %d not read, using the defaults", f.Version)
		s.broken = true
		return s
	}
	for t, until := range f.Mutes {
		if ValidSender(t) && len(s.mutes) < maxSenders {
			if s.mutes == nil {
				s.mutes = map[string]string{}
			}
			s.mutes[t] = until
		}
	}
	for _, t := range f.Seen {
		if ValidSender(t.ID) && len(s.seen) < maxSenders {
			if checkText("label", t.Label, maxName) != nil {
				t.Label = ""
			}
			s.seen = append(s.seen, t)
		}
	}
	s.pruneMutesLocked()
	return s
}

// SetClock replaces time.Now for the mutes and the counters (tests).
func (s *RouteStore) SetClock(now func() time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
	s.stats.mu.Lock()
	s.stats.now = now
	s.stats.mu.Unlock()
}

// Routes is a copy of the page's routes.
func (s *RouteStore) Routes() Routes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRoutes(s.routes)
}

// SetRoutes checks and saves the page's routes.
func (s *RouteStore) SetRoutes(r Routes) error {
	if err := ValidateRoutes(r); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes = cloneRoutes(r)
	return s.saveLocked()
}

// ForgetPlugin drops what the routes hold for a plugin (an uninstall): its page route as a
// sender, its channels in every page route, its mute and its place among senders seen.
func (s *RouteStore) ForgetPlugin(plugin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sender := "plugin:" + plugin
	owned := func(r Route) bool {
		i := strings.LastIndexByte(r.Channel, ':')
		return i > 0 && !isBuiltin(r.Channel) && r.Channel[:i] == plugin
	}
	changed := false
	if _, ok := s.routes.Senders[sender]; ok {
		delete(s.routes.Senders, sender)
		changed = true
	}
	for id, list := range s.routes.Senders {
		kept := slices.DeleteFunc(slices.Clone(list), owned)
		if len(kept) != len(list) {
			s.routes.Senders[id] = kept
			changed = true
		}
	}
	if _, ok := s.mutes[sender]; ok {
		delete(s.mutes, sender)
		changed = true
	}
	if i := slices.IndexFunc(s.seen, func(t Seen) bool { return t.ID == sender }); i >= 0 {
		s.seen = slices.Delete(s.seen, i, i+1)
		changed = true
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// Registry is what Lua tells after every change: its channels, the plugins allowed "notify",
// the routes set in code and senders' names known before they send (a calendar's).
type Registry struct {
	Channels []Channel          `json:"channels"`
	Plugins  []string           `json:"senders"`
	Code     map[string][]Route `json:"code"`
	Labels   map[string]string  `json:"labels"`
}

// SetRegistry takes what Lua has now; entries that are not well formed are dropped.
func (s *RouteStore) SetRegistry(r Registry) {
	var chans []Channel
	for _, ch := range r.Channels {
		if len(chans) >= maxRegistered || !ValidChannel(ch.ID) || isBuiltin(ch.ID) {
			continue
		}
		if checkText("label", ch.Label, maxName) != nil {
			ch.Label = ch.ID
		}
		if checkText("module", ch.Module, maxSender) != nil {
			ch.Module = ""
		}
		chans = append(chans, ch)
	}
	code := map[string][]Route{}
	for sender, list := range r.Code {
		if len(code) < maxSenders && ValidSender(sender) && validRoute(list) == nil {
			code[sender] = slices.Clone(list)
		}
	}
	var ps []string
	for _, p := range r.Plugins {
		if validPluginID(p) && len(ps) < maxSenders {
			ps = append(ps, p)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.channels, s.plugins, s.code = chans, ps, code
	n := 0
	for sender, label := range r.Labels {
		if n < maxSenders && ValidSender(sender) && label != "" {
			s.seeLocked(sender, label)
			n++
		}
	}
}

// SetRegistryJSON is SetRegistry from Lua's JSON (an empty Lua table comes as []).
func (s *RouteStore) SetRegistryJSON(js string) error {
	var raw struct {
		Channels json.RawMessage `json:"channels"`
		Plugins  json.RawMessage `json:"senders"`
		Code     json.RawMessage `json:"code"`
		Labels   json.RawMessage `json:"labels"`
	}
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		return err
	}
	var r Registry
	if err := unmarshalLua(raw.Channels, &r.Channels); err != nil {
		return err
	}
	if err := unmarshalLua(raw.Plugins, &r.Plugins); err != nil {
		return err
	}
	if err := unmarshalLua(raw.Code, &r.Code); err != nil {
		return err
	}
	if err := unmarshalLua(raw.Labels, &r.Labels); err != nil {
		return err
	}
	s.SetRegistry(r)
	return nil
}

// unmarshalLua reads a Lua table's JSON into v: nothing, null and [] leave it empty.
func unmarshalLua(b json.RawMessage, v any) error {
	if t := strings.TrimSpace(string(b)); t == "" || t == "null" || t == "[]" {
		return nil
	}
	return json.Unmarshal(b, v)
}

// PlanJSON is Plan for Lua: the request and the plan as JSON.
func (s *RouteStore) PlanJSON(req string) (string, error) {
	var r PlanRequest
	if strings.TrimSpace(req) == "[]" {
		req = "{}"
	}
	if err := json.Unmarshal([]byte(req), &r); err != nil {
		return "", fmt.Errorf("notify: bad plan request: %w", err)
	}
	if !ValidSender(r.Sender) {
		return "", fmt.Errorf("notify: %q is not a sender", r.Sender)
	}
	b, err := json.Marshal(s.Plan(r))
	return string(b), err
}

// Plan is the page's word on one notification. A muted sender reaches nobody, high priority too.
func (s *RouteStore) Plan(req PlanRequest) Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seeLocked(req.Sender, req.Label)
	if s.mutedLocked(req.Sender) {
		return Plan{Muted: true}
	}
	if list, ok := s.routes.Senders[req.Sender]; ok {
		return Plan{Page: true, Route: slices.Clone(list)}
	}
	return Plan{}
}

// DefaultRoute is where a sender with no route sends: a push to every member, a plugin's to
// the admins.
func DefaultRoute(sender string) []Route {
	if strings.HasPrefix(sender, "plugin:") {
		return []Route{{Channel: ChannelPushAdmins}}
	}
	return []Route{{Channel: ChannelPush}}
}

// Effective is the route of sender in effect and where it comes from (RoutePage, RouteCode,
// RouteDefault).
func (s *RouteStore) Effective(sender string) ([]Route, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveLocked(sender)
}

func (s *RouteStore) effectiveLocked(sender string) ([]Route, string) {
	if list, ok := s.routes.Senders[sender]; ok {
		return slices.Clone(list), RoutePage
	}
	if list, ok := s.code[sender]; ok {
		return slices.Clone(list), RouteCode
	}
	return DefaultRoute(sender), RouteDefault
}

// SenderInfo is a sender as the page and vclu_runtime_schema show it.
type SenderInfo struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"`            // module, general, plugin, calendar, system
	Label  string  `json:"label,omitempty"` // a calendar's name
	Plugin string  `json:"plugin,omitempty"`
	Code   []Route `json:"code"` // null: none in code
	Page   []Route `json:"page"` // null: none on the page
	Route  []Route `json:"route"`
	Source string  `json:"source"`
	// Running: a plugin sender whose plugin runs with the permission
	Running    bool   `json:"running,omitempty"`
	MutedUntil string `json:"mutedUntil,omitempty"`
}

// ChannelInfo is a channel as the page and vclu_runtime_schema show it.
type ChannelInfo struct {
	Channel
	Running bool `json:"running"` // false: routed to, but not registered now (its plugin stopped)
}

// Overview is every channel and sender with the routes in effect.
type Overview struct {
	Channels []ChannelInfo `json:"channels"`
	Senders  []SenderInfo  `json:"senders"`
}

// Overview lists the channels (built-in, registered, then routed to but not running) and the
// senders: vclu's two, plugins allowed "notify", those seen, routed, muted or counted.
func (s *RouteStore) Overview() Overview {
	counted := s.stats.senders()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pruneMutesLocked() {
		s.saveQuietLocked()
	}
	var o Overview
	o.Channels = []ChannelInfo{
		{Channel: Channel{ID: ChannelPush, Label: ChannelPush, Owner: OwnerBuiltin}, Running: true},
		{Channel: Channel{ID: ChannelPushAdmins, Label: ChannelPushAdmins, Owner: OwnerBuiltin}, Running: true},
	}
	known := map[string]bool{ChannelPush: true, ChannelPushAdmins: true}
	for _, ch := range s.channels {
		if !known[ch.ID] {
			known[ch.ID] = true
			o.Channels = append(o.Channels, ChannelInfo{Channel: ch, Running: true})
		}
	}
	var missing []string
	note := func(list []Route) {
		for _, r := range list {
			if !known[r.Channel] {
				known[r.Channel] = true
				missing = append(missing, r.Channel)
			}
		}
	}
	for _, list := range s.routes.Senders {
		note(list)
	}
	for _, list := range s.code {
		note(list)
	}
	sort.Strings(missing)
	for _, id := range missing {
		ch := Channel{ID: id, Label: id, Owner: OwnerModule}
		if p, _, ok := strings.Cut(id, ":"); ok {
			ch.Owner, ch.Plugin = OwnerPlugin, p
		}
		o.Channels = append(o.Channels, ChannelInfo{Channel: ch})
	}

	labels := map[string]string{}
	ids := []string{SenderGeneral, SenderMaxOn}
	for _, p := range s.plugins {
		ids = append(ids, "plugin:"+p)
	}
	for _, t := range s.seen {
		ids = append(ids, t.ID)
		labels[t.ID] = t.Label
	}
	for id := range s.code {
		ids = append(ids, id)
	}
	for id := range s.routes.Senders {
		ids = append(ids, id)
	}
	for id := range s.mutes {
		ids = append(ids, id)
	}
	ids = append(ids, counted...)
	running := map[string]bool{}
	for _, p := range s.plugins {
		running["plugin:"+p] = true
	}
	done := map[string]bool{}
	for _, id := range ids {
		if done[id] || !ValidSender(id) {
			continue
		}
		done[id] = true
		in := SenderInfo{ID: id, Kind: senderKind(id), Label: labels[id], MutedUntil: s.mutes[id], Running: running[id]}
		if in.Kind == "plugin" {
			in.Plugin = strings.TrimPrefix(id, "plugin:")
		}
		if list, ok := s.code[id]; ok {
			in.Code = nonNil(list)
		}
		if list, ok := s.routes.Senders[id]; ok {
			in.Page = nonNil(list)
		}
		in.Route, in.Source = s.effectiveLocked(id)
		in.Route = nonNil(in.Route)
		o.Senders = append(o.Senders, in)
	}
	// modules' own, then general, plugins, calendars, vclu's, each by id
	order := map[string]int{"module": 0, "general": 1, "plugin": 2, "calendar": 3, "system": 4}
	sort.SliceStable(o.Senders, func(i, j int) bool {
		a, b := o.Senders[i], o.Senders[j]
		if order[a.Kind] != order[b.Kind] {
			return order[a.Kind] < order[b.Kind]
		}
		return a.ID < b.ID
	})
	return o
}

func nonNil(l []Route) []Route {
	if l == nil {
		return []Route{}
	}
	return slices.Clone(l)
}

func senderKind(id string) string {
	if id == SenderGeneral {
		return "general"
	}
	kind, _, ok := strings.Cut(id, ":")
	if !ok {
		return "module"
	}
	return kind
}

func (s *RouteStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	r, err := json.Marshal(s.routes)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(routesFile{Version: routesVersion, Routes: r, Mutes: s.mutes, Seen: s.seen}, "", "  ")
	if err != nil {
		return err
	}
	if s.broken {
		if err := os.Rename(s.path, s.path+".bak"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("unread routes not kept aside: %w", err)
		}
		s.logf("[NOTIFY] routes that could not be read kept as %s.bak", filepath.Base(s.path))
		s.broken = false
	}
	return writeAtomic(s.path, b)
}

// seeLocked notes a sender for the page's list, kept with the routes; the oldest goes when full.
func (s *RouteStore) seeLocked(sender, label string) {
	if checkText("label", label, maxName) != nil {
		label = ""
	}
	for i, t := range s.seen {
		if t.ID == sender {
			if label == "" || t.Label == label {
				return
			}
			s.seen[i].Label = label
			s.saveQuietLocked()
			return
		}
	}
	if len(s.seen) >= maxSenders {
		s.seen = slices.Delete(s.seen, 0, 1)
	}
	s.seen = append(s.seen, Seen{ID: sender, Label: label})
	s.saveQuietLocked()
}

func (s *RouteStore) saveQuietLocked() {
	if err := s.saveLocked(); err != nil {
		s.logf("[NOTIFY] routes not saved: %v", err)
	}
}

// mutedLocked: whether sender is muted now.
func (s *RouteStore) mutedLocked(sender string) bool {
	until, ok := s.mutes[sender]
	if !ok {
		return false
	}
	if until == MuteForever {
		return true
	}
	t, err := time.Parse(time.RFC3339, until)
	return err == nil && s.now().Before(t)
}

// pruneMutesLocked drops the mutes that ended; whether any did.
func (s *RouteStore) pruneMutesLocked() bool {
	changed := false
	for t := range s.mutes {
		if !s.mutedLocked(t) {
			delete(s.mutes, t)
			changed = true
		}
	}
	return changed
}

// Mute stops sender's notifications for d (0: until Unmute).
func (s *RouteStore) Mute(sender string, d time.Duration) error {
	if !ValidSender(sender) {
		return fmt.Errorf("%q is not a sender", sender)
	}
	if d < 0 {
		return errors.New("a mute lasts a while or until unmuted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneMutesLocked()
	if _, ok := s.mutes[sender]; !ok && len(s.mutes) >= maxSenders {
		return fmt.Errorf("at most %d senders muted", maxSenders)
	}
	until := MuteForever
	if d > 0 {
		until = s.now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	if s.mutes == nil {
		s.mutes = map[string]string{}
	}
	s.mutes[sender] = until
	return s.saveLocked()
}

// Unmute lets sender's notifications go again.
func (s *RouteStore) Unmute(sender string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, was := s.mutes[sender]
	delete(s.mutes, sender)
	if !s.pruneMutesLocked() && !was {
		return nil
	}
	return s.saveLocked()
}

// Mutes is the senders muted now, with their until (RFC 3339 or MuteForever).
func (s *RouteStore) Mutes() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pruneMutesLocked() {
		s.saveQuietLocked()
	}
	out := make(map[string]string, len(s.mutes))
	for k, v := range s.mutes {
		out[k] = v
	}
	return out
}

// Count is Stats.Count, for Notify.lua (__go_notify_count).
func (s *RouteStore) Count(sender, event, channel, why string) {
	s.stats.Count(sender, event, channel, why)
}

// Stats is the counters per sender and per channel.
func (s *RouteStore) Stats() *Stats { return s.stats }

// ValidateRoutes checks what the page saves.
func ValidateRoutes(r Routes) error {
	if len(r.Senders) > maxSenders {
		return fmt.Errorf("at most %d senders", maxSenders)
	}
	for sender, list := range r.Senders {
		if !ValidSender(sender) {
			return fmt.Errorf("%q is not a sender", sender)
		}
		if err := validRoute(list); err != nil {
			return fmt.Errorf("%s: %w", sender, err)
		}
	}
	return nil
}

func validRoute(list []Route) error {
	if len(list) > maxRoute {
		return fmt.Errorf("at most %d channels", maxRoute)
	}
	seen := map[string]bool{}
	for _, r := range list {
		if !ValidChannel(r.Channel) {
			return fmt.Errorf("%q is not a channel", r.Channel)
		}
		if seen[r.Channel] {
			return fmt.Errorf("%s twice", r.Channel)
		}
		seen[r.Channel] = true
	}
	return nil
}

// ValidSender: general, a module's :from() text (no ':'), plugin:<id>, calendar:<id>, system:<name>.
func ValidSender(t string) bool {
	if t == "" || len(t) > maxSender || strings.TrimSpace(t) != t || checkText("sender", t, maxSender) != nil {
		return false
	}
	kind, rest, ok := strings.Cut(t, ":")
	if !ok {
		return utf8.RuneCountInString(t) <= 40
	}
	switch kind {
	case "plugin":
		return validPluginID(rest)
	case "calendar", "system":
		return rest != "" && !strings.Contains(rest, ":")
	}
	return false
}

// ValidChannel: push, push:admins, a module's name, or "<plugin id>:<name>".
func ValidChannel(ch string) bool {
	if isBuiltin(ch) {
		return true
	}
	i := strings.LastIndexByte(ch, ':')
	if i < 0 {
		return channelNameRe.MatchString(ch)
	}
	return ch[:i] != "push" && validPluginID(ch[:i]) && channelNameRe.MatchString(ch[i+1:])
}

func isBuiltin(ch string) bool { return ch == ChannelPush || ch == ChannelPushAdmins }

func checkText(what, s string, max int) error {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s: at most %d characters", what, max)
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s: no control characters", what)
		}
	}
	return nil
}

func cloneRoutes(r Routes) Routes {
	out := Routes{Senders: make(map[string][]Route, len(r.Senders))}
	for k, v := range r.Senders {
		out.Senders[k] = nonNil(v)
	}
	return out
}

// validPluginID: the loader's grammar (dots too), short enough for its sender "plugin:<id>".
func validPluginID(id string) bool {
	return len(id) <= maxSender-len("plugin:") && plugins.ValidPluginID(id)
}
