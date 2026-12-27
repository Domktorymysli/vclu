package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/gin-gonic/gin"
)

// The Powiadomienia page (decision 0006): Notify's channels, its senders and the routes between
// them. Read and changed only with the panel's own session: a route decides who reads what.

// SetNotifyRoutes connects the page to the routes; test sends a channel's test through Lua
// (Notify._test, JSON {ok, error}). Without them the page answers 503.
func (s *Server) SetNotifyRoutes(rs *notify.RouteStore, test func(channel, title string) (string, error)) {
	s.notifyRoutes, s.notifyTest = rs, test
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
	Channels []NotifyChannelView `json:"channels"`
	Senders  []NotifySenderView  `json:"senders"`
	// CountersSince: the counters are in memory and start again with vclu
	CountersSince time.Time `json:"countersSince"`
}

// NotifyChannelView is a channel with its counters of the last day and 7 days and its last error.
type NotifyChannelView struct {
	notify.ChannelInfo
	PluginName any                   `json:"pluginName,omitempty"` // text or {pl, en}
	Counts     *notify.ChannelCounts `json:"counts,omitempty"`
}

// NotifySenderView is a sender with its routes (code's, page's, in effect), mute and counters.
type NotifySenderView struct {
	notify.SenderInfo
	PluginName any                  `json:"pluginName,omitempty"`
	Counts     *notify.SenderCounts `json:"counts,omitempty"`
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
	o := rs.Overview()
	senderCounts, channelCounts := rs.Stats().View(), rs.Stats().Channels()
	namer, _ := s.pluginController.(interface{ PluginName(id string) any })
	name := func(id string) any {
		if namer == nil || id == "" {
			return nil
		}
		return namer.PluginName(id)
	}
	v := NotifyRoutesView{Channels: []NotifyChannelView{}, Senders: []NotifySenderView{}, CountersSince: rs.Stats().Since()}
	for _, ch := range o.Channels {
		cv := NotifyChannelView{ChannelInfo: ch, PluginName: name(ch.Plugin)}
		if c, ok := channelCounts[ch.ID]; ok {
			cv.Counts = &c
		}
		v.Channels = append(v.Channels, cv)
	}
	for _, in := range o.Senders {
		sv := NotifySenderView{SenderInfo: in, PluginName: name(in.Plugin)}
		if c, ok := senderCounts[in.ID]; ok {
			sv.Counts = &c
		}
		v.Senders = append(v.Senders, sv)
	}
	return v
}

// notifyMuteFor is how long the page mutes a sender for; 0 until unmuted.
var notifyMuteFor = map[string]time.Duration{"1h": time.Hour, "8h": 8 * time.Hour, "24h": 24 * time.Hour, "forever": 0}

// handleAPINotifyMute mutes a sender
//
//	@Summary		Mute a notification sender
//	@Description	Nobody gets the notifications of `sender` ("general", a module's :from() id, "plugin:<id>", "calendar:<id>", "system:maxOn") for `for` ("1h", "8h", "24h" or "forever"); they are counted as muted. High priority from a module or vclu still goes; a plugin's does not. Kept with the routes. The panel's session only. Answers the routes.
//	@Tags			system
//	@Accept			json
//	@Produce		json
//	@Param			body	body		object{sender=string,for=string}	true	"What to mute"
//	@Success		200		{object}	web.NotifyRoutesView
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Router			/api/notify/mute [post]
func (s *Server) handleAPINotifyMute(c *gin.Context) {
	if !s.notifyAdmin(c) {
		return
	}
	var body struct {
		Sender string `json:"sender"`
		For    string `json:"for"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Sender == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": `send {"sender": "...", "for": "1h"|"8h"|"24h"|"forever"}`})
		return
	}
	d, ok := notifyMuteFor[body.For]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": `"for" is "1h", "8h", "24h" or "forever"`})
		return
	}
	if err := s.notifyRoutes.Mute(body.Sender, d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, s.notifyRoutesView())
}

// handleAPINotifyUnmute lets a muted sender go again
//
//	@Summary		Unmute a notification sender
//	@Description	Removes the mute of `sender`. The panel's session only. Answers the routes.
//	@Tags			system
//	@Accept			json
//	@Produce		json
//	@Param			body	body		object{sender=string}	true	"The sender"
//	@Success		200		{object}	web.NotifyRoutesView
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Router			/api/notify/mute [delete]
func (s *Server) handleAPINotifyUnmute(c *gin.Context) {
	if !s.notifyAdmin(c) {
		return
	}
	var body struct {
		Sender string `json:"sender"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Sender == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": `send {"sender": "..."}`})
		return
	}
	if err := s.notifyRoutes.Unmute(body.Sender); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, s.notifyRoutesView())
}

// handleAPINotifyRoutes answers the channels, senders and routes
//
//	@Summary		Notification routes
//	@Description	Notify's channels (built-in push and push:admins, modules' and plugins' channels, and those routed to but not running) with their counters and last error, and the senders with their routes: in code (Notify.route), set on this page, and the one in effect (page, code or the default: a push to every member, a plugin's to the admins), their mutes and counters (in memory since countersSince). The panel's session only: an API key gets 403.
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

// handleAPINotifyRoutesSave saves the page's routes
//
//	@Summary		Save notification routes
//	@Description	Replaces the page's routes: sender -> its channels, each {channel, high} (high: high priority only). A sender left out follows the code's route again. The panel's session only.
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
	if err := s.notifyRoutes.SetRoutes(r); err != nil {
		code := http.StatusInternalServerError
		if notify.ValidateRoutes(r) != nil {
			code = http.StatusBadRequest
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, s.notifyRoutesView())
}

// notifyTestLimit lets a channel be tested once in notifyTestEvery.
type notifyTestLimit struct {
	mu   sync.Mutex
	last map[string]time.Time
}

const notifyTestEvery = 5 * time.Second

func (l *notifyTestLimit) allow(channel string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if at, ok := l.last[channel]; ok && now.Sub(at) < notifyTestEvery {
		return false
	}
	if l.last == nil || len(l.last) > 100 {
		l.last = map[string]time.Time{}
	}
	l.last[channel] = now
	return true
}

// handleAPINotifyTest sends a test notification through one channel
//
//	@Summary		Test a notification channel
//	@Description	Sends one notification with `title` through `channel` at once, without a retry, and answers whether it went ({ok, error}); counted in the channel's counters, not a sender's. Once in 5 s per channel. The panel's session only.
//	@Tags			system
//	@Accept			json
//	@Produce		json
//	@Param			body	body		object{channel=string,title=string}	true	"The channel and the test's title"
//	@Success		200		{object}	object{ok=bool,error=string}
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Failure		429		{object}	web.APIError
//	@Router			/api/notify/test [post]
func (s *Server) handleAPINotifyTest(c *gin.Context) {
	if !s.notifyAdmin(c) {
		return
	}
	var body struct {
		Channel string `json:"channel"`
		Title   string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !notify.ValidChannel(body.Channel) {
		c.JSON(http.StatusBadRequest, gin.H{"error": `send {"channel": "<channel id>", "title": "..."}`})
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" || len([]rune(title)) > 100 || strings.ContainsAny(title, "\r\n\t") {
		title = "Test"
	}
	if s.notifyTest == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "notifications are not available"})
		return
	}
	if !s.notifyTests.allow(body.Channel, time.Now()) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "one test of a channel in 5 s"})
		return
	}
	out, err := s.notifyTest(body.Channel, title)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	if json.Unmarshal([]byte(out), &res) != nil {
		res.Error = "bad answer"
	}
	c.JSON(http.StatusOK, res)
}
