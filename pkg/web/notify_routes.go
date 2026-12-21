package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/gin-gonic/gin"
)

// The Powiadomienia page (decision 0006): who gets Notify's notifications and through which
// channels. Read and changed only with the panel's own session: it holds people's phone numbers
// and chat ids, which the panel's API key (an agent, an integration) has no need of.

// SetNotifyRoutes connects the page to the routes; check asks Lua which addresses do not fit
// their channel (Notify._badAddresses). Without it the page answers 503.
func (s *Server) SetNotifyRoutes(rs *notify.RouteStore, check func(addressesJSON string) (string, error)) {
	s.notifyRoutes, s.notifyCheck = rs, check
}

// handleNotifyRoutesPage renders the Powiadomienia page.
func (s *Server) handleNotifyRoutesPage(c *gin.Context) {
	s.renderHTML(c, http.StatusOK, "notifications.html", gin.H{
		"currentPage":     "notifications",
		"configured":      s.isConfigured,
		"supportsModules": s.supportsModules,
		"lang":            s.getLang(c),
		"t":               s.getTranslations(c)["t"],
	})
}

// NotifyRoutesView is GET /api/notify/routes.
type NotifyRoutesView struct {
	People   []NotifyPersonView  `json:"people"`
	Channels []NotifyChannelView `json:"channels"`
	Senders  []NotifySenderView  `json:"senders"`
	// MembersKnown: false before the first members list from vclu cloud (not paired yet)
	MembersKnown bool `json:"membersKnown"`
}

// NotifyPersonView is a person with their routes; a member without a route shows the default.
type NotifyPersonView struct {
	notify.Person
	Member bool   `json:"member"`
	Role   string `json:"role,omitempty"`   // a member's: owner, admin, member
	Left   bool   `json:"left,omitempty"`   // a member with routes who is no longer in the home
	Routed bool   `json:"routed,omitempty"` // has routes of their own (else the default)
}

// NotifyChannelView is a channel to route to: push, or one a plugin offers.
type NotifyChannelView struct {
	notify.Channel
	Builtin bool `json:"builtin,omitempty"`
	Missing bool `json:"missing,omitempty"` // routed to, but its plugin is not running
}

// NotifySenderView is a plugin allowed "notify", or one with routes saved.
type NotifySenderView struct {
	Plugin  string   `json:"plugin"`
	People  []string `json:"people"`
	Default bool     `json:"default,omitempty"` // nothing set: the owner
	Running bool     `json:"running,omitempty"`
}

// notifyAdmin answers 503 without the routes and 403 to the panel's API key.
func (s *Server) notifyAdmin(c *gin.Context) bool {
	if s.notifyRoutes == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "notification routes not available"})
		return false
	}
	if c.GetString("auth_method") != "session" && config.IsAuthEnabled(s.serverDir) {
		c.JSON(http.StatusForbidden, gin.H{"error": "notification routes are set in the panel only"})
		return false
	}
	return true
}

func (s *Server) notifyRoutesView() NotifyRoutesView {
	rs := s.notifyRoutes
	routes := rs.Routes()
	members, known := rs.Members()
	channels, senders := rs.Registry()
	v := NotifyRoutesView{MembersKnown: known, People: []NotifyPersonView{}, Senders: []NotifySenderView{}}

	routed := map[string]notify.Person{}
	for _, p := range routes.People {
		routed[p.ID] = p
	}
	inHome := map[string]bool{}
	for _, m := range members {
		inHome[m.User] = true
		p, ok := routed[m.User]
		if !ok {
			p = notify.Person{ID: m.User, Normal: []string{notify.ChannelPush}, High: []string{notify.ChannelPush}}
		}
		p.Name = m.Name
		v.People = append(v.People, NotifyPersonView{Person: p, Member: true, Role: m.Role, Routed: ok})
	}
	for _, p := range routes.People {
		member := strings.HasPrefix(p.ID, "cloud:")
		if member && inHome[p.ID] {
			continue
		}
		v.People = append(v.People, NotifyPersonView{Person: p, Member: member, Left: member && known, Routed: true})
	}

	v.Channels = append(v.Channels, NotifyChannelView{Channel: notify.Channel{ID: notify.ChannelPush}, Builtin: true})
	running := map[string]bool{}
	for _, ch := range channels {
		running[ch.ID] = true
		v.Channels = append(v.Channels, NotifyChannelView{Channel: ch})
	}
	var missing []string
	for _, p := range routes.People {
		for _, list := range [][]string{p.Normal, p.High} {
			for _, ch := range list {
				if ch != notify.ChannelPush && !running[ch] {
					running[ch] = true
					missing = append(missing, ch)
				}
			}
		}
		for ch := range p.Addresses {
			if !running[ch] {
				running[ch] = true
				missing = append(missing, ch)
			}
		}
	}
	sort.Strings(missing)
	for _, ch := range missing {
		plugin, _, _ := strings.Cut(ch, ":")
		v.Channels = append(v.Channels, NotifyChannelView{Channel: notify.Channel{ID: ch, Plugin: plugin}, Missing: true})
	}

	ids := map[string]bool{}
	for _, id := range senders {
		ids[id] = true
	}
	for id := range routes.Senders {
		ids[id] = true
	}
	running = map[string]bool{}
	for _, id := range senders {
		running[id] = true
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	sort.Strings(list)
	for _, id := range list {
		people, set := routes.Senders[id]
		if people == nil {
			people = []string{}
		}
		v.Senders = append(v.Senders, NotifySenderView{Plugin: id, People: people, Default: !set, Running: running[id]})
	}
	return v
}

// handleAPINotifyRoutes answers the routes
//
//	@Summary		Notification routes
//	@Description	Who gets notifications (Notify, Cloud.notify, plugins) and through which channels: the people (members of vclu cloud and contacts), per person the channels for normal and high priority and an address per plugin channel, the channels (push and those plugins offer) and the plugins that send, with the people they reach (the owner by default). The panel's session only: an API key gets 403.
//	@Tags			system
//	@Produce		json
//	@Success		200	{object}	web.NotifyRoutesView
//	@Failure		403	{object}	web.APIError
//	@Router			/api/notify/routes [get]
func (s *Server) handleAPINotifyRoutes(c *gin.Context) {
	if !s.notifyAdmin(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, s.notifyRoutesView())
}

// handleAPINotifyRoutesSave saves the routes
//
//	@Summary		Save notification routes
//	@Description	Replaces the routes with people and senders. An address must fit its channel's pattern (when the channel's plugin is running). The panel's session only.
//	@Tags			system
//	@Accept			json
//	@Produce		json
//	@Param			body	body		notify.Routes	true	"The routes"
//	@Success		200		{object}	web.NotifyRoutesView
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Router			/api/notify/routes [put]
func (s *Server) handleAPINotifyRoutesSave(c *gin.Context) {
	if !s.notifyAdmin(c) {
		return
	}
	var r notify.Routes
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}
	if err := notify.ValidateRoutes(r); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if bad, err := s.badNotifyAddresses(r); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "addresses not checked: " + err.Error()})
		return
	} else if bad != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": bad, "code": "address"})
		return
	}
	if err := s.notifyRoutes.SetRoutes(r); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, s.notifyRoutesView())
}

// badNotifyAddresses names the first address that does not fit its channel, "" when all fit.
func (s *Server) badNotifyAddresses(r notify.Routes) (string, error) {
	type addr struct {
		Person  string `json:"person"`
		Channel string `json:"channel"`
		Address string `json:"address"`
	}
	var list []addr
	for _, p := range r.People {
		for ch, a := range p.Addresses {
			if a != "" {
				list = append(list, addr{p.ID, ch, a})
			}
		}
	}
	if len(list) == 0 || s.notifyCheck == nil {
		return "", nil
	}
	in, _ := json.Marshal(list)
	out, err := s.notifyCheck(string(in))
	if err != nil {
		return "", err
	}
	var bad []addr
	if err := json.Unmarshal([]byte(out), &bad); err != nil {
		return "", err
	}
	if len(bad) == 0 {
		return "", nil
	}
	return fmt.Sprintf("%s: the address for %s does not fit the channel", bad[0].Person, bad[0].Channel), nil
}
