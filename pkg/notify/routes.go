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

// Routes: who gets the notifications of Notify (runtime/core/Notify.lua), and through which
// channels (decision 0006). Lua asks for a plan per notification; plugins never reach this.

// RoutesFileName is the routes' file in the data directory's workspace/.
const RoutesFileName = "notify-routes.json"

// RoutesPath is where the routes of the data directory dir are kept.
func RoutesPath(dir string) string { return filepath.Join(dir, "workspace", RoutesFileName) }

// ChannelPush is the built-in channel: a push to the app through vclu cloud.
const ChannelPush = "push"

// Topics vclu gives on its own: modules without :topic() and Cloud.notify, and :maxOn. A plugin's
// is "plugin:<id>", a calendar's "calendar:<id>", a module's own is its text (no ':').
const (
	TopicGeneral = "general"
	TopicMaxOn   = "system:maxOn"
)

// MuteForever is a mute's until when it lasts until unmuted.
const MuteForever = "forever"

const (
	maxPeople      = 50
	maxChannels    = 8 // per priority, and addresses per person
	maxName        = 80
	maxAddress     = 128
	maxSenders     = 100
	maxTopics      = 100 // known, muted, and off per person
	maxTopic       = 160 // bytes
	routesVersion  = 1
	priorityHigh   = "high"
	roleOwner      = "owner"
	roleAdmin      = "admin"
	toAll, toUsers = "all", "users"
	toAdmins       = "admins"
)

var (
	cloudIDRe     = regexp.MustCompile(`^cloud:[0-9]{1,18}$`)
	contactIDRe   = regexp.MustCompile(`^contact:[a-z0-9][a-z0-9_-]{0,31}$`)
	channelNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// Routes is what the user set on the Powiadomienia page.
type Routes struct {
	People []Person `json:"people"`
	// Senders: plugin id -> the people its notifications reach; a plugin not listed reaches the owner
	Senders map[string][]string `json:"senders,omitempty"`
}

// Person is a cloud member ("cloud:<id>") or a contact without the app ("contact:<id>").
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"` // a contact's; a member's comes from the cloud
	// Normal and High: the channels per priority ("push" or "<plugin id>:<name>")
	Normal    []string          `json:"normal"`
	High      []string          `json:"high"`
	Addresses map[string]string `json:"addresses,omitempty"` // channel -> address (Telegram chat id, phone)
	// TopicsOff: the topics this person does not get (high priority still comes); none: all
	TopicsOff []string `json:"topicsOff,omitempty"`
}

// Topic is a topic notifications came with, for the page's list; Label: a calendar's name.
type Topic struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

// Member is one of the home's people from the cloud's members list.
type Member struct {
	User string `json:"user"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// Channel is a channel a plugin registered (Lua tells, for the page): no code, no messages.
type Channel struct {
	ID           string `json:"id"`
	Plugin       string `json:"plugin"`
	Label        string `json:"label"`
	AddressLabel string `json:"addressLabel,omitempty"`
}

// PlanRequest is what Notify.lua asks for one notification.
type PlanRequest struct {
	Plugin   string   `json:"plugin,omitempty"` // a plugin sends: its audience is the user's setting
	To       string   `json:"to,omitempty"`     // "", "all", "admins" or "users" (a module's :to)
	Users    []string `json:"users,omitempty"`  // with "users"
	Priority string   `json:"priority,omitempty"`
	Topic    string   `json:"topic,omitempty"` // "" is general; a plugin's is always its own
	Label    string   `json:"label,omitempty"` // the topic's name (a calendar's)
}

// Plan is where one notification goes.
type Plan struct {
	Push  *PlanPush  `json:"push,omitempty"`
	Sends []PlanSend `json:"sends,omitempty"`
	Muted bool       `json:"muted,omitempty"` // its topic is muted: nobody gets it
	Topic string     `json:"topic,omitempty"` // PlanTopic, for Notify's counters (PlanJSON)
}

// PlanPush is the push through the cloud: with To "" or "all"/"admins" the cloud picks the people.
type PlanPush struct {
	To    string   `json:"to,omitempty"`
	Users []string `json:"users,omitempty"`
}

// PlanSend is one plugin channel's delivery: the address set for that person on that channel.
type PlanSend struct {
	Person  string `json:"person"`
	Channel string `json:"channel"`
	Address string `json:"address"`
}

// RouteStore keeps the routes on disk and what the cloud and Lua tell about people and channels.
type RouteStore struct {
	path  string
	logf  func(string, ...any)
	now   func() time.Time
	stats *Stats

	mu           sync.Mutex
	routes       Routes
	members      []Member
	membersKnown bool
	channels     []Channel
	senders      []string          // plugins allowed "notify", as Lua last told
	mutes        map[string]string // topic -> until (RFC 3339 or MuteForever)
	topics       []Topic           // topics seen, oldest first
}

type routesFile struct {
	Version int               `json:"version"`
	Routes  Routes            `json:"routes"`
	Members []Member          `json:"members,omitempty"` // the cloud's last list, for a start without the cloud
	Mutes   map[string]string `json:"mutes,omitempty"`
	Topics  []Topic           `json:"topics,omitempty"`
}

// NewRouteStore loads the routes from path ("" keeps them in memory); a broken file is logged
// and the defaults apply.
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
		}
		return s
	}
	var f routesFile
	if err := json.Unmarshal(b, &f); err != nil {
		logf("[NOTIFY] routes not read, using the defaults: %v", err)
		return s
	}
	if err := ValidateRoutes(f.Routes); err != nil {
		logf("[NOTIFY] routes not used, using the defaults: %v", err)
		return s
	}
	s.routes, s.members, s.membersKnown = f.Routes, f.Members, f.Members != nil
	for t, until := range f.Mutes {
		if validTopic(t) && len(s.mutes) < maxTopics {
			if s.mutes == nil {
				s.mutes = map[string]string{}
			}
			s.mutes[t] = until
		}
	}
	for _, t := range f.Topics {
		if validTopic(t.ID) && len(s.topics) < maxTopics {
			s.topics = append(s.topics, t)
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

// Routes is a copy of the routes.
func (s *RouteStore) Routes() Routes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneRoutes(s.routes)
}

// SetRoutes checks and saves the routes.
func (s *RouteStore) SetRoutes(r Routes) error {
	if err := ValidateRoutes(r); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes = cloneRoutes(r)
	return s.saveLocked()
}

// SetMembers takes the cloud's members list.
func (s *RouteStore) SetMembers(ms []Member) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.membersKnown && slices.Equal(s.members, ms) {
		return
	}
	s.members, s.membersKnown = slices.Clone(ms), true
	if s.members == nil {
		s.members = []Member{}
	}
	if err := s.saveLocked(); err != nil {
		s.logf("[NOTIFY] members not saved: %v", err)
	}
}

// Forget drops the members of a pairing that ended.
func (s *RouteStore) Forget() { s.SetMembers([]Member{}) }

// ForgetPlugin drops what the routes hold for a plugin: its audience as a sender, its channels in
// everyone's lists and the addresses set for them (an uninstall).
func (s *RouteStore) ForgetPlugin(plugin string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := plugin + ":"
	drop := func(list []string) []string {
		out := list[:0:0]
		for _, ch := range list {
			if !strings.HasPrefix(ch, prefix) {
				out = append(out, ch)
			}
		}
		if list != nil && out == nil {
			out = []string{}
		}
		return out
	}
	changed := false
	if _, ok := s.routes.Senders[plugin]; ok {
		delete(s.routes.Senders, plugin)
		changed = true
	}
	topic := "plugin:" + plugin
	if _, ok := s.mutes[topic]; ok {
		delete(s.mutes, topic)
		changed = true
	}
	if i := slices.IndexFunc(s.topics, func(t Topic) bool { return t.ID == topic }); i >= 0 {
		s.topics = slices.Delete(s.topics, i, i+1)
		changed = true
	}
	for i := range s.routes.People {
		p := &s.routes.People[i]
		n, h := drop(p.Normal), drop(p.High)
		if len(n) != len(p.Normal) || len(h) != len(p.High) {
			changed = true
		}
		p.Normal, p.High = n, h
		if i := slices.Index(p.TopicsOff, topic); i >= 0 {
			p.TopicsOff = slices.Delete(p.TopicsOff, i, i+1)
			changed = true
		}
		for ch := range p.Addresses {
			if strings.HasPrefix(ch, prefix) {
				delete(p.Addresses, ch)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// Members is the cloud's last members list; known is false before the first.
func (s *RouteStore) Members() (ms []Member, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.members), s.membersKnown
}

// SetRegistry takes the channels and senders Lua has now (Notify.lua, after every change).
func (s *RouteStore) SetRegistry(channels []Channel, senders []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.channels, s.senders = slices.Clone(channels), slices.Clone(senders)
}

// Registry is the channels and plugin senders Lua last told.
func (s *RouteStore) Registry() ([]Channel, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.channels), slices.Clone(s.senders)
}

// SetRegistryJSON is SetRegistry from Lua's JSON {channels, senders}.
func (s *RouteStore) SetRegistryJSON(js string) error {
	var r struct {
		Channels []Channel `json:"channels"`
		Senders  []string  `json:"senders"`
	}
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		return err
	}
	s.SetRegistry(r.Channels, r.Senders)
	return nil
}

// PlanJSON is Plan for Lua: the request and the plan as JSON.
func (s *RouteStore) PlanJSON(req string) (string, error) {
	var r PlanRequest
	if strings.TrimSpace(req) == "[]" { // Lua's empty table
		req = "{}"
	}
	if err := json.Unmarshal([]byte(req), &r); err != nil {
		return "", fmt.Errorf("notify: bad plan request: %w", err)
	}
	p := s.Plan(r)
	p.Topic = PlanTopic(r)
	b, err := json.Marshal(p)
	return string(b), err
}

func (s *RouteStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(routesFile{Version: routesVersion, Routes: s.routes, Members: s.members, Mutes: s.mutes,
		Topics: s.topics}, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.path, b)
}

// Plan says where one notification goes. People without a route keep today's behaviour: a
// member gets a push for every priority, a contact nothing. A person with the topic off does not
// get it unless it is high priority; a muted topic reaches nobody, except a module's or vclu's
// high priority (a plugin's priority is its own word).
func (s *RouteStore) Plan(req PlanRequest) Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	topic := PlanTopic(req)
	s.seeLocked(topic, req.Label)
	high := req.Priority == priorityHigh
	if s.mutedLocked(topic) && (req.Plugin != "" || !high) {
		return Plan{Muted: true}
	}
	people := map[string]Person{}
	for _, p := range s.routes.People {
		people[p.ID] = p
	}

	var ids []string
	viaCloud, cloudTo := false, "" // the cloud may pick the people itself, with this to
	if req.Plugin != "" {
		if list, ok := s.routes.Senders[req.Plugin]; ok {
			ids = list
		} else if owner := s.ownerLocked(); owner != "" {
			ids = []string{owner}
		} else {
			// no members list yet: the cloud knows the owner, among the admins
			viaCloud, cloudTo = true, toAdmins
		}
	} else {
		switch req.To {
		case toUsers:
			ids = req.Users
		case toAdmins:
			viaCloud, cloudTo = true, toAdmins
			for _, m := range s.members {
				if m.Role == roleOwner || m.Role == roleAdmin {
					ids = append(ids, m.User)
				}
			}
		default: // "" or "all": everyone
			viaCloud, cloudTo = true, req.To
			for _, m := range s.members {
				ids = append(ids, m.User)
			}
			for _, p := range s.routes.People {
				if !strings.HasPrefix(p.ID, "cloud:") || !s.membersKnown {
					ids = append(ids, p.ID)
				}
			}
		}
	}

	var plan Plan
	var pushUsers []string
	pushOff := false
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		member := strings.HasPrefix(id, "cloud:")
		p, routed := people[id]
		var chans []string
		switch {
		case !routed && member:
			chans = []string{ChannelPush}
		case routed && high:
			chans = p.High
		case routed && slices.Contains(p.TopicsOff, topic):
			// this topic is off for them
		case routed:
			chans = p.Normal
		}
		if member && !slices.Contains(chans, ChannelPush) {
			pushOff = true
		}
		// someone who left the home keeps no channel of a plugin (the cloud checks the push)
		gone := member && s.membersKnown && !s.memberLocked(id)
		for _, ch := range chans {
			if ch == ChannelPush {
				if member {
					pushUsers = append(pushUsers, id)
				}
				continue
			}
			if addr := p.Addresses[ch]; addr != "" && !gone {
				plan.Sends = append(plan.Sends, PlanSend{Person: id, Channel: ch, Address: addr})
			}
		}
	}
	switch {
	case viaCloud && (!pushOff || !s.membersKnown):
		plan.Push = &PlanPush{To: cloudTo}
	case len(pushUsers) > 0:
		plan.Push = &PlanPush{To: toUsers, Users: pushUsers}
	}
	return plan
}

// PlanTopic is the topic of a request: a plugin's own whatever it asks, general without one.
func PlanTopic(req PlanRequest) string {
	if req.Plugin != "" {
		return "plugin:" + req.Plugin
	}
	if req.Topic == "" || !validTopic(req.Topic) || strings.HasPrefix(req.Topic, "plugin:") {
		return TopicGeneral
	}
	return req.Topic
}

// seeLocked notes a topic for the page's list, kept with the routes; the oldest goes when full.
func (s *RouteStore) seeLocked(topic, label string) {
	if checkText("label", label, maxName) != nil {
		label = ""
	}
	for i, t := range s.topics {
		if t.ID == topic {
			if label == "" || t.Label == label {
				return
			}
			s.topics[i].Label = label
			s.saveQuietLocked()
			return
		}
	}
	if len(s.topics) >= maxTopics {
		s.topics = slices.Delete(s.topics, 0, 1)
	}
	s.topics = append(s.topics, Topic{ID: topic, Label: label})
	s.saveQuietLocked()
}

func (s *RouteStore) saveQuietLocked() {
	if err := s.saveLocked(); err != nil {
		s.logf("[NOTIFY] routes not saved: %v", err)
	}
}

// mutedLocked: whether topic is muted now.
func (s *RouteStore) mutedLocked(topic string) bool {
	until, ok := s.mutes[topic]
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

// Mute stops topic's notifications for d (0: until Unmute).
func (s *RouteStore) Mute(topic string, d time.Duration) error {
	if !validTopic(topic) {
		return fmt.Errorf("%q is not a topic", topic)
	}
	if d < 0 {
		return errors.New("a mute lasts a while or until unmuted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneMutesLocked()
	if _, ok := s.mutes[topic]; !ok && len(s.mutes) >= maxTopics {
		return fmt.Errorf("at most %d topics muted", maxTopics)
	}
	until := MuteForever
	if d > 0 {
		until = s.now().Add(d).UTC().Truncate(time.Second).Format(time.RFC3339)
	}
	if s.mutes == nil {
		s.mutes = map[string]string{}
	}
	s.mutes[topic] = until
	return s.saveLocked()
}

// Unmute lets topic's notifications go again.
func (s *RouteStore) Unmute(topic string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, was := s.mutes[topic]
	delete(s.mutes, topic)
	if !s.pruneMutesLocked() && !was {
		return nil
	}
	return s.saveLocked()
}

// Mutes is the topics muted now, with their until (RFC 3339 or MuteForever).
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

// Topics is the topics notifications came with, oldest first.
func (s *RouteStore) Topics() []Topic {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.topics)
}

// Count is Stats.Count, for Notify.lua (__go_notify_count).
func (s *RouteStore) Count(topic, event, channel string) { s.stats.Count(topic, event, channel) }

// Stats is the counters per topic.
func (s *RouteStore) Stats() *Stats { return s.stats }

func (s *RouteStore) memberLocked(user string) bool {
	return slices.ContainsFunc(s.members, func(m Member) bool { return m.User == user })
}

func (s *RouteStore) ownerLocked() string {
	for _, m := range s.members {
		if m.Role == roleOwner {
			return m.User
		}
	}
	return ""
}

// ValidateRoutes checks what the page saves.
func ValidateRoutes(r Routes) error {
	if len(r.People) > maxPeople {
		return fmt.Errorf("at most %d people", maxPeople)
	}
	ids := map[string]bool{}
	for _, p := range r.People {
		member := cloudIDRe.MatchString(p.ID)
		if !member && !contactIDRe.MatchString(p.ID) {
			return fmt.Errorf("%q is not a person (cloud:<id> or contact:<id>)", p.ID)
		}
		if ids[p.ID] {
			return fmt.Errorf("%s twice", p.ID)
		}
		ids[p.ID] = true
		if err := checkText("name", p.Name, maxName); err != nil {
			return fmt.Errorf("%s: %w", p.ID, err)
		}
		if !member && strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("%s: a contact needs a name", p.ID)
		}
		for _, list := range [][]string{p.Normal, p.High} {
			if len(list) > maxChannels {
				return fmt.Errorf("%s: at most %d channels", p.ID, maxChannels)
			}
			for _, ch := range list {
				if ch == ChannelPush {
					if !member {
						return fmt.Errorf("%s: push is for members of vclu cloud", p.ID)
					}
					continue
				}
				if !validChannel(ch) {
					return fmt.Errorf("%s: %q is not a channel", p.ID, ch)
				}
			}
		}
		if len(p.TopicsOff) > maxTopics {
			return fmt.Errorf("%s: at most %d topics off", p.ID, maxTopics)
		}
		for _, t := range p.TopicsOff {
			if !validTopic(t) {
				return fmt.Errorf("%s: %q is not a topic", p.ID, t)
			}
		}
		if len(p.Addresses) > maxChannels {
			return fmt.Errorf("%s: at most %d addresses", p.ID, maxChannels)
		}
		for ch, a := range p.Addresses {
			if !validChannel(ch) {
				return fmt.Errorf("%s: %q is not a channel", p.ID, ch)
			}
			if err := checkText("address", a, maxAddress); err != nil {
				return fmt.Errorf("%s: %w", p.ID, err)
			}
		}
	}
	if len(r.Senders) > maxSenders {
		return fmt.Errorf("at most %d plugins", maxSenders)
	}
	for plugin, list := range r.Senders {
		if !validPluginID(plugin) {
			return fmt.Errorf("%q is not a plugin id", plugin)
		}
		if len(list) > maxPeople {
			return fmt.Errorf("%s: at most %d people", plugin, maxPeople)
		}
		for _, id := range list {
			if !cloudIDRe.MatchString(id) && !contactIDRe.MatchString(id) {
				return fmt.Errorf("%s: %q is not a person", plugin, id)
			}
		}
	}
	return nil
}

// validTopic: general, a module's own text (no ':'), or plugin:<id>, calendar:<id>, system:<name>.
func validTopic(t string) bool {
	if t == "" || len(t) > maxTopic || strings.TrimSpace(t) != t || checkText("topic", t, maxTopic) != nil {
		return false
	}
	kind, rest, ok := strings.Cut(t, ":")
	if !ok {
		return true
	}
	switch kind {
	case "plugin":
		return validPluginID(rest)
	case "calendar", "system":
		return rest != "" && !strings.Contains(rest, ":")
	}
	return false
}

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
	out := Routes{People: make([]Person, len(r.People))}
	for i, p := range r.People {
		c := p
		c.Normal, c.High, c.TopicsOff = slices.Clone(p.Normal), slices.Clone(p.High), slices.Clone(p.TopicsOff)
		if p.Addresses != nil {
			c.Addresses = make(map[string]string, len(p.Addresses))
			for k, v := range p.Addresses {
				c.Addresses[k] = v
			}
		}
		out.People[i] = c
	}
	if r.Senders != nil {
		out.Senders = make(map[string][]string, len(r.Senders))
		keys := make([]string, 0, len(r.Senders))
		for k := range r.Senders {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out.Senders[k] = slices.Clone(r.Senders[k])
		}
	}
	return out
}

// validPluginID: the loader's grammar (dots too), short enough for its topic "plugin:<id>".
func validPluginID(id string) bool {
	return len(id) <= maxTopic-len("plugin:") && plugins.ValidPluginID(id)
}

// validChannel: "<plugin id>:<name>", as plugin:notifyChannel makes it.
func validChannel(ch string) bool {
	i := strings.LastIndexByte(ch, ':')
	return i > 0 && validPluginID(ch[:i]) && channelNameRe.MatchString(ch[i+1:])
}
