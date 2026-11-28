package web

import (
	"strings"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/gin-gonic/gin"
)

// contextExecutor runs Lua as a given initiator (pkg/lua.LuaEngine.ExecuteWith).
type contextExecutor interface {
	ExecuteWith(c lua.StateCause, script string) (string, error)
}

// requestActor tells who makes a state-changing web request, from what the
// auth middleware established, never from the request body: a session is
// the single web account, an API key a service; with auth disabled the
// local user; through the cloud, the cloud's person. fallback is used for public pages (a dashboard opened by PIN).
func (s *Server) requestActor(c *gin.Context, fallback string) (origin, actor string) {
	// through vclu cloud: the person the cloud named (TunnelHandler)
	if a := c.GetString(ctxRemoteActor); a != "" {
		if strings.HasPrefix(a, "client:") {
			return "client", a // a client of the device API (clients.go)
		}
		return "remote", a
	}
	switch c.GetString("auth_method") {
	case "apikey":
		return "api", "service:web-api"
	case "session":
		return "web", "user:" + s.webUsername()
	}
	if !config.IsAuthEnabled(s.serverDir) {
		return "web", "user:local"
	}
	if token, err := c.Cookie(sessionCookieName); err == nil && s.sessions.validate(token) {
		return "web", "user:" + s.webUsername()
	}
	return "web", fallback
}

func (s *Server) webUsername() string {
	mc, _ := config.ReadMasterConfig(s.serverDir)
	if mc != nil && mc.Auth != nil && mc.Auth.Username != "" {
		return mc.Auth.Username
	}
	return "unknown"
}

// executeAs runs a state-changing script as the request's initiator.
func (s *Server) executeAs(c *gin.Context, fallbackActor, script string) (string, error) {
	if ce, ok := s.luaExecutor.(contextExecutor); ok {
		origin, actor := s.requestActor(c, fallbackActor)
		cause := lua.StateCause{Origin: origin, Actor: actor}
		if s.local != nil {
			cause.Name = s.local.PersonName(actor) // the member's name, as the calendar widget shows it
		}
		return ce.ExecuteWith(cause, script)
	}
	return s.luaExecutor.Execute(script)
}
