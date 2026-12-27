package web

import (
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"rsc.io/qr"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/matter"
)

// MatterBridge is what the Matter page uses of pkg/matter's Server.
type MatterBridge interface {
	Config() config.VCLUMatterConfig
	Status() matter.Status
	Pairing() (matter.Pairing, error)
	OpenWindow() error
	Fabrics() ([]matter.Fabric, error)
	RemoveFabric(index uint8) error
	Devices() ([]matter.Device, error)
	Configure(enabled bool, name string, port int) error
	Paired() (bool, error)
	Sync() error // after an access change: hidden devices leave, read-only ones refuse commands
	Start() error
	Stop() // a restore replaces its directory
}

// SetMatterServer connects the Matter page to the bridge.
func (s *Server) SetMatterServer(m MatterBridge) { s.matter = m }

// handleMatter shows the Matter page: the devices vclu controls (tab devices) and the bridge
// with pairing, paired ecosystems and the objects' Matter access (tab bridge).
func (s *Server) handleMatter(c *gin.Context) {
	tab := c.DefaultQuery("tab", "devices")
	if tab != "bridge" {
		tab = "devices"
	}
	data := gin.H{
		"title":           "Matter",
		"currentPage":     "matter",
		"activeTab":       tab,
		"configured":      s.isConfigured,
		"supportsModules": s.supportsModules,
	}
	trans := s.getTranslations(c)
	data["lang"], data["t"], data["langs"] = trans["lang"], trans["t"], trans["langs"]
	s.matterCtlData(c, data)
	data["accessTable"] = accessTableData(s.getLang(c), accessTable{
		ID: "matter-objects", Title: "access.in_matter", Link: "/access", LinkText: "access.overview_link",
		Columns: []accesscontrol.Integration{accesscontrol.IntegrationMatter}, Cell: "select", Filter: "visible",
	})
	if s.matter == nil {
		data["config"] = config.VCLUMatterConfig{Name: matter.DefaultName, Port: matter.DefaultPort}
		data["status"] = matter.Status{}
		s.renderHTML(c, http.StatusOK, "matter.html", data)
		return
	}
	st := s.matter.Status()
	data["config"], data["status"] = s.matter.Config(), st
	if st.Running {
		// the code only to a person in the panel, never the API key (as matterAdmin)
		if !s.matterSession(c) {
			data["pairingHidden"] = true
		} else if p, err := s.matter.Pairing(); err == nil {
			pairing := gin.H{"manual": p.Manual, "windowOpen": p.WindowOpen, "windowEnds": p.WindowEnds.UnixMilli()}
			if p.QR != "" { // only while vclu's window is open
				pairing["qr"] = qrDataURI(p.QR)
			}
			data["pairing"] = pairing
		}
		if f, err := s.matter.Fabrics(); err == nil {
			data["fabrics"] = f
		}
	}
	if d, err := s.matter.Devices(); err == nil {
		unreachable := 0
		for _, x := range d {
			if x.Endpoint != 0 && !x.Reachable {
				unreachable++
			}
		}
		data["unreachable"] = unreachable
	}
	s.renderHTML(c, http.StatusOK, "matter.html", data)
}

// qrDataURI is the QR code as a PNG data URI; ours, so the template may put it in src.
func qrDataURI(text string) template.URL {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	code.Scale = 6
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())) // #nosec G203 -- our own PNG
}

// matterReady answers 503 when the bridge is not connected.
func (s *Server) matterReady(c *gin.Context) bool {
	if s.matter == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Matter not available"})
		return false
	}
	return true
}

// matterSession: the request comes from a person in the panel (or auth is off).
func (s *Server) matterSession(c *gin.Context) bool {
	return c.GetString("auth_method") == "session" || !config.IsAuthEnabled(s.serverDir)
}

// matterAdmin: pairing (the code, the window, removing an ecosystem) and the bridge's
// settings (on/off opens the window) are for a person in the panel,
// never the API key: the code lets a controller drive every device on the bridge.
// Switching on a bridge not paired yet needs a logged-in person: see matterFirstStart.
func (s *Server) matterAdmin(c *gin.Context) bool {
	if !s.matterReady(c) {
		return false
	}
	if s.matterSession(c) {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "Matter pairing needs a web session"})
	return false
}

// matterFirstStart: switching on a bridge that is off and not paired opens pairing, so it
// needs a person logged in to a panel with a password (as cloud pairing), never auth off.
func (s *Server) matterFirstStart(c *gin.Context, enabled bool) bool {
	if !enabled || s.matter.Config().Enabled {
		return true
	}
	paired, err := s.matter.Paired()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return false
	}
	if paired {
		return true
	}
	if !config.IsAuthEnabled(s.serverDir) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Set a panel password first", "code": "auth_required"})
		return false
	}
	if c.GetString("auth_method") != "session" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Matter pairing needs a web session"})
		return false
	}
	return true
}

// handleAPIMatterStatus returns the bridge's status.
//
//	@Summary		Matter bridge status
//	@Description	On/off, name, UDP port, whether it runs, the number of devices and paired ecosystems, and whether the pairing window is open. Never the pairing code or keys.
//	@Tags			matter
//	@Produce		json
//	@Success		200	{object}	matter.Status
//	@Failure		503	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/status [get]
func (s *Server) handleAPIMatterStatus(c *gin.Context) {
	if !s.matterReady(c) {
		return
	}
	c.JSON(http.StatusOK, s.matter.Status())
}

// handleAPIMatterSave turns the bridge on or off and sets its name and port.
//
//	@Summary		Save the Matter bridge
//	@Description	Stores the Matter section of .vclu.json and applies it: off stops the bridge, on starts it (and opens the pairing window when nothing is paired); a restart only when on/off, name or port changed. Port 0 means 5540; others must be 1024-65535. Pairings are kept. Needs a web session; switching on a bridge not paired yet needs one of a panel with a password.
//	@Tags			matter
//	@Accept			json
//	@Produce		json
//	@Param			config	body		object	true	"{enabled, name, port}"
//	@Success		200		{object}	matter.Status
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Failure		500		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/save [post]
func (s *Server) handleAPIMatterSave(c *gin.Context) {
	if !s.matterAdmin(c) {
		return
	}
	var req struct {
		Enabled bool   `json:"enabled"`
		Name    string `json:"name"`
		Port    int    `json:"port"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	if req.Port != 0 && (req.Port < 1024 || req.Port > 65535) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Port: 1024 to 65535"})
		return
	}
	if !s.matterFirstStart(c, req.Enabled) {
		return
	}
	if err := s.matter.Configure(req.Enabled, req.Name, req.Port); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "status": s.matter.Status()})
		return
	}
	c.JSON(http.StatusOK, s.matter.Status())
}

// handleAPIMatterWindow opens the pairing window for 15 minutes.
//
//	@Summary		Open the Matter pairing window
//	@Description	Opens the commissioning window for 15 minutes, to add another ecosystem with the code on the Matter page; every window has a new code. Needs a web session.
//	@Tags			matter
//	@Produce		json
//	@Success		200	{object}	web.APIOK
//	@Failure		403	{object}	web.APIError
//	@Failure		409	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/window [post]
func (s *Server) handleAPIMatterWindow(c *gin.Context) {
	if !s.matterAdmin(c) {
		return
	}
	if err := s.matter.OpenWindow(); err != nil {
		c.JSON(matterErrorCode(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// handleAPIMatterRemoveFabric removes a paired ecosystem.
//
//	@Summary		Remove a paired Matter ecosystem
//	@Description	Removes the fabric with this index: its keys and access go, the other ecosystems keep working. Needs a web session.
//	@Tags			matter
//	@Produce		json
//	@Param			index	path		int	true	"fabric index"
//	@Success		200		{object}	web.APIOK
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/fabrics/{index}/remove [post]
func (s *Server) handleAPIMatterRemoveFabric(c *gin.Context) {
	if !s.matterAdmin(c) {
		return
	}
	i, err := strconv.ParseUint(c.Param("index"), 10, 8)
	if err != nil || i == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid index"})
		return
	}
	if err := s.matter.RemoveFabric(uint8(i)); err != nil {
		code := matterErrorCode(err)
		if code == http.StatusInternalServerError {
			code = http.StatusBadRequest
		}
		c.JSON(code, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func matterErrorCode(err error) int {
	if errors.Is(err, matter.ErrNotRunning) {
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}
