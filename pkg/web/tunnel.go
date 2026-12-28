package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/gin-gonic/gin"
)

// What vclu cloud asks of this vCLU comes through the tunnel (vclu-cloud docs/protocol.md,
// sections 7 and 8) and is served by TunnelHandler, never by the LAN router: only there are the
// cloud's actor headers believed. It serves the remote dashboards and nothing of the panel.

const (
	ctxRemoteRole  = "remote_role"
	ctxRemoteActor = "remote_actor"
	// ctxLAN marks a request on the apps' LAN listener (LocalHandler): the routes it shares
	// with the tunnel tell the two apart by it.
	ctxLAN = "lan_listener"
)

var (
	remoteActorRe = regexp.MustCompile(`^cloud:[0-9]{1,18}$`)
	remoteRoles   = map[string]bool{"owner": true, "admin": true, "member": true}
)

// TunnelHandler serves the requests vclu cloud opens through the tunnel: the dashboards marked
// :remote() in Lua, as the role the cloud names, and the static files their page needs.
func (s *Server) TunnelHandler() http.Handler {
	r := gin.New()
	if s.router != nil {
		r.HTMLRender = s.router.HTMLRender // the dashboard and PIN pages
	}
	r.UseRawPath, r.UnescapePathValues = true, true
	r.Use(gin.Recovery(), limitBody, s.tunnelViewer, staticCache)
	r.POST(proto.PathLocalToken, s.handleLocalToken)
	s.tunnelAutomationRoutes(r)
	s.remoteRoutes(r)
	return r
}

// remoteBodyMax is the most a request from away from the house may carry: a dashboard action or
// PIN is a few hundred bytes. The house does not count on the cloud to bound it.
const remoteBodyMax = 64 << 10

// limitBody bounds a remote request's body to remoteBodyMax: reading past it fails, so a
// hostile cloud or LAN client cannot fill vCLU's memory with one request.
func limitBody(c *gin.Context) {
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, remoteBodyMax)
	}
	c.Next()
}

// remoteRoutes are what a person away from the house gets, through the tunnel or with a local
// token on the LAN: the remote dashboards as their role, and the static files their page needs.
func (s *Server) remoteRoutes(r *gin.Engine) {
	r.GET("/d/:id", s.handleDashboardPage)
	r.GET("/d/:id/custom.css", s.handleDashboardCustomCSS)
	r.GET("/d/:id/manifest.webmanifest", s.handleDashboardManifest)
	r.GET("/api/dashboard/:id", s.handleAPIDashboardDef)
	r.GET("/api/dashboard/:id/values", s.handleAPIDashboardValues)
	r.GET("/api/dashboard/:id/ws", s.handleAPIDashboardWS)
	r.GET("/api/dashboard/:id/metrics", s.handleAPIDashboardMetrics)
	r.GET("/api/dashboard/:id/bars", s.handleAPIDashboardBars)
	r.GET("/api/dashboard/:id/calendar", s.handleAPIDashboardCalendar)
	r.GET("/api/dashboard/:id/schedule", s.handleAPIDashboardSchedule)
	r.POST("/api/dashboard/:id/action", s.handleAPIDashboardAction)
	r.POST("/api/dashboard/:id/auth", s.handleAPIDashboardAuth)
	r.GET("/api/camera/:id/snapshot", s.handleTunnelCameraSnapshot)
	r.GET(PathSees, s.handleSees)
	matterCtlRoutes(r, s, pathMatterController)
	r.GET("/media/:file", s.handleRemoteMediaFile)
	r.HEAD("/media/:file", s.handleRemoteMediaFile)
	r.Static("/static", filepath.Join(s.webDir, "static"))
}

// tunnelViewer takes the person from the cloud's headers; a request without a valid one is
// not the cloud's and gets nothing. A dashboard's :roles() are checked here too, with the
// person's roles from the members list, as on the LAN: the cloud checked them already, but the
// house does not take its word for it. Without a members list (no LAN access) the cloud's
// check is the only one.
func (s *Server) tunnelViewer(c *gin.Context) {
	actor, role := c.GetHeader(proto.HeaderActor), c.GetHeader(proto.HeaderRole)
	if !remoteActorRe.MatchString(actor) || !remoteRoles[role] {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	check := func(id string, viewer bool) int {
		if s.local == nil {
			return s.mayView(id, nil, false, false)
		}
		roles, member, known := s.local.MemberRoles(actor)
		if known && !member && viewer {
			return http.StatusNotFound
		}
		return s.mayView(id, roles, known, false)
	}
	viewer := viewerPath(c.Request.URL.Path)
	if st := routeMayView(c, func(id string) int { return check(id, viewer) }); st != 0 {
		c.AbortWithStatusJSON(st, gin.H{"error": "Dashboard not found"})
		return
	}
	if s.local != nil {
		if roles, _, known := s.local.MemberRoles(actor); known {
			c.Set(ctxViewerRoles, roles) // a non-member never gets here for a viewerPath
		}
	}
	c.Set(ctxRemoteActor, actor)
	c.Set(ctxRemoteRole, role)
	c.Set(ctxRecheck, func(id string) int { return check(id, true) })
	c.Next()
}

// ctxViewerRoles holds a remote viewer's home roles ([]string) when the house knows them;
// ctxRecheck a func(id string) int telling whether the viewer may still have dashboard id now
// (0, or the status a new request would get), for a live socket that outlives a request.
const (
	ctxViewerRoles = "viewer_roles"
	ctxRecheck     = "viewer_recheck"
)

// viewerPath is a path whose answer depends on the dashboards the viewer sees.
func viewerPath(p string) bool {
	return dashboardOfPath(p) != "" || strings.HasPrefix(p, "/api/camera/") || strings.HasPrefix(p, "/media/")
}

// routeDashboard is the dashboard id the matched route serves (c.Param), "" for a route about
// none; ok is false for an id the path does not carry plainly, refused as an unknown dashboard.
func routeDashboard(c *gin.Context) (id string, ok bool) {
	fp := c.FullPath()
	if !strings.HasPrefix(fp, "/d/:id") && !strings.HasPrefix(fp, "/api/dashboard/:id") {
		return "", true
	}
	id = c.Param("id")
	plain := id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\%")
	return id, plain && id == dashboardOfPath(c.Request.URL.Path)
}

// routeMayView is may(id) for the dashboard the route serves, 404 for an id not carried plainly.
func routeMayView(c *gin.Context, may func(id string) int) int {
	id, ok := routeDashboard(c)
	if !ok {
		return http.StatusNotFound
	}
	return may(id)
}

// mayView is the status a remote viewer with roles gets for dashboard id ("" for none): 0 to
// pass, 404 for a dashboard not offered on this way (lan: the LAN listener, else the tunnel),
// one its roles function hides or, with known, one their roles do not reach. known false (the
// cloud alone knows the roles) checks only the list.
func (s *Server) mayView(id string, roles []string, known, lan bool) int {
	if id != "" {
		if dr, listed := s.remoteDashboardRoles(id, lan); !listed || (known && !rolesAllow(dr, roles)) {
			return http.StatusNotFound
		}
	}
	return 0
}

// viewerRecheck is whether the viewer of c may still have dashboard id (see ctxRecheck): 0 for
// the house, which its own auth checks.
func viewerRecheck(c *gin.Context, id string) int {
	if f, ok := c.Get(ctxRecheck); ok {
		return f.(func(string) int)(id)
	}
	return 0
}

// remoteRole is the cloud role of a request through the tunnel, "" for the house.
func remoteRole(c *gin.Context) string { return c.GetString(ctxRemoteRole) }

// remoteWay is the way a remote viewer came: "lan" (the LAN listener) or "cloud".
func remoteWay(c *gin.Context) string {
	if c.GetBool(ctxLAN) {
		return "lan"
	}
	return "cloud"
}

// roleLua is the remote viewer's role as a Lua expression, "nil" for the house; Lua also learns
// the way, so it refuses a dashboard not offered there. The role is one of remoteRoles.
func roleLua(c *gin.Context) string {
	if r := remoteRole(c); r != "" {
		return `Dashboard.API._via("` + r + `", "` + remoteWay(c) + `")`
	}
	return "nil"
}

// roleArg is the role as the last argument of a Dashboard.API call, nothing for the house.
func roleArg(c *gin.Context) string {
	if remoteRole(c) != "" {
		return ", " + roleLua(c)
	}
	return ""
}

// roleKey separates cached answers per remote role and way. Every remote viewer shares one answer: Lua
// tells only the house (role nil) from a remote viewer, and which dashboards a person sees is
// checked before the cache. An argument per person in Dashboard.API would have to be in the key.
func roleKey(c *gin.Context) string {
	if r := remoteRole(c); r != "" {
		return "\x00remote:" + r + ":" + remoteWay(c)
	}
	return ""
}

// limitKey is who a rate limit counts: the address on the LAN, the person through the cloud
// (all of whom come from one address).
func limitKey(c *gin.Context) string {
	if a := c.GetString(ctxRemoteActor); a != "" {
		return a
	}
	return c.ClientIP()
}

// handleTunnelCameraSnapshot serves a camera only when an image widget on a dashboard this
// viewer sees and may open (its PIN given) shows it, as the stream.
func (s *Server) handleTunnelCameraSnapshot(c *gin.Context) {
	if s.luaExecutor == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lua engine not ready"})
		return
	}
	if !s.cameraOpen(c, c.Param("id")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "camera not found"})
		return
	}
	s.handleAPICameraSnapshot(c)
}

// viewerCameraDashboards are the dashboards this remote viewer sees with an image widget showing
// camera id, none when the camera is on none of them.
func (s *Server) viewerCameraDashboards(c *gin.Context, id string) []string {
	// only on a dashboard the viewer's roles reach; when the house does not know them (no
	// members list), only on one naming no roles: the cloud does not check cameras by roles
	var roles []string
	if v, ok := c.Get(ctxViewerRoles); ok {
		roles = v.([]string)
	}
	// a client of the device API sees no dashboard naming no roles (clientMayView)
	client := strings.HasPrefix(c.GetString(ctxRemoteActor), "client:")
	only, _ := json.Marshal(s.remoteDashboardsFor(roles, client, c.GetBool(ctxLAN)))
	key := roleKey(c) + "\x00" + string(only) + "\x00" + id
	s.cameraDashMu.Lock()
	e, ok := s.cameraDash[key]
	s.cameraDashMu.Unlock()
	if ok && time.Since(e.at) < cameraDashFor {
		return e.ids
	}
	out, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.remoteCamera("%s"%s, "%s")`,
		luaEscape(id), roleArg(c), luaEscape(string(only))))
	var r struct {
		Used       bool     `json:"used"`
		Dashboards []string `json:"dashboards"`
	}
	if err != nil || json.Unmarshal([]byte(out), &r) != nil {
		return nil
	}
	if !r.Used {
		r.Dashboards = nil
	}
	s.cameraDashMu.Lock()
	if s.cameraDash == nil || len(s.cameraDash) >= 256 {
		s.cameraDash = map[string]cameraDashEntry{} // ids come from the URL: kept bounded
	}
	s.cameraDash[key] = cameraDashEntry{ids: r.Dashboards, at: time.Now()}
	s.cameraDashMu.Unlock()
	return r.Dashboards
}

// cameraDashFor is how long the dashboards showing a camera stay cached for a viewer's roles;
// whether the viewer may open them (a PIN) is checked on every request.
const cameraDashFor = 5 * time.Second

type cameraDashEntry struct {
	ids []string
	at  time.Time
}
