package web

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/config"
	mc "github.com/Domktorymysli/vclu/pkg/matter/controller"
)

// MatterController is what the Matter devices page and the client API use of
// pkg/matter/controller's Manager.
type MatterController interface {
	Status() mc.Status
	Devices() []mc.DeviceStatus
	Commission(req mc.CommissionRequest) (mc.Job, error)
	Job(id string) (mc.Job, bool)
	Update(id, name, area string) (mc.DeviceStatus, error)
	Remove(ctx context.Context, id string, force bool) error
	Stop() // for good: a restore replaced its directory, vclu restarts
}

// SetMatterController connects the Matter devices page and API to the controller.
func (s *Server) SetMatterController(m MatterController) { s.matterCtl = m }

// The client API's paths, the same on the panel, the LAN listener and through the tunnel.
const pathMatterController = "/api/matter/controller"

// CapMatterCommission in /api/local/ping's caps: this person may pair Matter devices.
const CapMatterCommission = "matter_commission"

// handleMatterDevices is the old address of the Matter page's devices tab.
func (s *Server) handleMatterDevices(c *gin.Context) {
	to := "/matter?tab=devices"
	if l := c.Query("lang"); l == "pl" || l == "en" {
		to += "&lang=" + l
	}
	c.Redirect(http.StatusFound, to)
}

// handleMatterDeviceLua is a ready Lua snippet for one device, for the devices tab's code button.
func (s *Server) handleMatterDeviceLua(c *gin.Context) {
	if s.matterCtl != nil {
		for _, d := range s.matterCtl.Devices() {
			if d.ID == c.Param("id") {
				c.Header("X-Content-Type-Options", "nosniff") // device names in it stay text
				c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(mc.LuaSnippet(d)))
				return
			}
		}
	}
	c.String(http.StatusNotFound, "not found")
}

// matterCtlData is the devices tab: the controller and the devices vclu controls.
func (s *Server) matterCtlData(c *gin.Context, data gin.H) {
	data["session"] = s.matterSession(c)
	if s.matterCtl != nil {
		data["ctl"] = s.matterCtl.Status()
		data["ctlDevices"] = s.matterCtl.Devices()
	} else {
		data["ctl"] = mc.Status{}
		data["ctlDevices"] = []mc.DeviceStatus{}
	}
}

// Who may pair and remove: on the panel a person in a session (as the bridge's pairing); away
// from the panel (tunnel, LAN listener) the home's owner and admins as the cloud's last members
// list names them, or an API client on the LAN listener the owner allowed to pair; never a
// member, another client or anyone while no list came.
func (s *Server) matterCtlMayChange(c *gin.Context) bool {
	if remote(c) {
		return s.matterCtlRemoteChange(c)
	}
	return s.matterSession(c)
}

func (s *Server) matterCtlRemoteChange(c *gin.Context) bool {
	return s.remoteAdmin(c) || clientMayPair(c)
}

// clientMayPair: an API client on the LAN listener with Matter pairing (its token checked and
// the config read for this request by lanClientViewer).
func clientMayPair(c *gin.Context) bool {
	v, _ := c.Get(ctxClient)
	cl, ok := v.(config.APIClient)
	return ok && c.GetBool(ctxLAN) && cl.MatterPairing
}

// remote reports whether c came through the tunnel or the LAN listener.
func remote(c *gin.Context) bool { return c.GetString(ctxRemoteActor) != "" || c.GetBool(ctxLAN) }

// remoteAdmin: the person is the home's owner or an admin in the members list.
func (s *Server) remoteAdmin(c *gin.Context) bool {
	actor := c.GetString(ctxRemoteActor)
	if s.local == nil || !remoteActorRe.MatchString(actor) {
		return false
	}
	role, known := s.local.MemberRole(actor)
	return known && (role == "owner" || role == "admin")
}

// remoteMember: anyone in the members list (the tunnel's cloud check aside).
func (s *Server) remoteMember(c *gin.Context) bool {
	actor := c.GetString(ctxRemoteActor)
	if s.local == nil || !remoteActorRe.MatchString(actor) {
		return false
	}
	_, known := s.local.MemberRole(actor)
	return known
}

func (s *Server) matterCtlReady(c *gin.Context) bool {
	if s.matterCtl == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "unavailable", "code": "unavailable"})
		return false
	}
	return true
}

// matterCtlAllowed answers 403 not_admin unless c may pair and remove.
func (s *Server) matterCtlAllowed(c *gin.Context) bool {
	if !s.matterCtlReady(c) {
		return false
	}
	if !s.matterCtlMayChange(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden", "code": "not_admin"})
		return false
	}
	return true
}

func matterCtlRoutes(g gin.IRoutes, s *Server, prefix string) {
	g.GET(prefix, s.handleAPIMatterCtl)
	g.GET(prefix+"/areas", s.handleAPIMatterCtlAreas)
	g.GET(prefix+"/devices", s.handleAPIMatterCtlDevices)
	g.PATCH(prefix+"/devices/:id", s.handleAPIMatterCtlUpdate)
	g.DELETE(prefix+"/devices/:id", s.handleAPIMatterCtlRemove)
	g.POST(prefix+"/commission", s.handleAPIMatterCtlCommission)
	g.GET(prefix+"/commission/:id", s.handleAPIMatterCtlJob)
}

// MatterCtlInfo is what a client asks first: whether there is a controller and whether this
// person may pair devices (a client hides "Add a Matter device" otherwise).
type MatterCtlInfo struct {
	Available  bool     `json:"available"`
	Commission bool     `json:"commission"` // this person may pair and remove
	Devices    int      `json:"devices"`
	Errors     []string `json:"errors"` // the error codes a commissioning may end with
}

// handleAPIMatterCtl tells a client what it may do.
//
//	@Summary		Matter devices: what this person may do
//	@Description	Whether vclu can pair Matter devices and whether the caller may (the panel in a session; through the cloud or the LAN listener the home's owner and admins; an API client on the LAN listener allowed Matter pairing), the number of paired devices and every error code of a pairing.
//	@Tags			matter
//	@Produce		json
//	@Success		200	{object}	web.MatterCtlInfo
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller [get]
func (s *Server) handleAPIMatterCtl(c *gin.Context) {
	if remote(c) && !s.remoteMember(c) && !clientMayPair(c) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	info := MatterCtlInfo{Errors: mc.Codes}
	if s.matterCtl != nil {
		info.Available, info.Commission, info.Devices = true, s.matterCtlMayChange(c), s.matterCtl.Status().Devices
	}
	c.JSON(http.StatusOK, info)
}

// handleAPIMatterCtlAreas lists the areas of the house, as expose() names them.
//
//	@Summary		Areas of the house
//	@Description	The areas exposed objects are in, sorted: what a pairing's area may name.
//	@Tags			matter
//	@Produce		json
//	@Success		200	{array}		string
//	@Failure		403	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/areas [get]
func (s *Server) handleAPIMatterCtlAreas(c *gin.Context) {
	if remote(c) && !s.matterCtlRemoteChange(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden", "code": "not_admin"})
		return
	}
	areas := []string{}
	if s.luaExecutor != nil {
		if out, err := s.luaExecutor.Execute(exposedAreasLua); err == nil {
			_ = json.Unmarshal([]byte(out), &areas)
		}
	}
	c.JSON(http.StatusOK, areas)
}

// handleAPIMatterCtlDevices lists the paired devices.
//
//	@Summary		Paired Matter devices
//	@Description	Each device vclu paired: id (the object matter.<id>), name, area, vendor, product, online, how many controllers it has (fabrics), its functions (objects) and their values, and webUrl (http://<its LAN address>/) when the device answers on port 80. Through the cloud or the LAN listener for the home's owner and admins, and an API client on the LAN listener allowed Matter pairing.
//	@Tags			matter
//	@Produce		json
//	@Success		200	{array}		controller.DeviceStatus
//	@Failure		403	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/devices [get]
func (s *Server) handleAPIMatterCtlDevices(c *gin.Context) {
	if !s.matterCtlReady(c) {
		return
	}
	if remote(c) && !s.matterCtlRemoteChange(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden", "code": "not_admin"})
		return
	}
	c.JSON(http.StatusOK, s.matterCtl.Devices())
}

// handleAPIMatterCtlCommission starts pairing a device.
//
//	@Summary		Pair a Matter device
//	@Description	Starts pairing a device that is in pairing mode on the network (a new one, or one shared from another app such as Apple Home or the maker's app). The body is one of two forms, never both: {payload, name, area} with its QR code text (MT:...) or its 11- or 21-digit manual code; or {passcode, address, port, vendorId, productId, name, area} with the setup passcode and the IP address where the device waits (a phone's hand-off; no %zone, vclu sends a link-local one out on its own LAN interface), port 5540 unless given, vendorId and productId optional (0 or left out when not known). Answers 202 with the job at once; follow it with GET /api/matter/controller/commission/{id}. area is a vclu area name (GET /api/matter/controller/areas). One pairing at a time, at most 10 an hour; the same device asked again while its pairing runs (the same payload, or the same passcode, address and port: a client that retries the same request) answers 202 with that job. The code and the passcode are never stored, logged or returned. Panel session, or through the cloud or the LAN listener the home's owner and admins, and an API client on the LAN listener allowed Matter pairing.
//	@Tags			matter
//	@Accept			json
//	@Produce		json
//	@Param			request	body		web.MatterCommissionRequest	true	"{payload, name, area} or {passcode, address, port?, vendorId?, productId?, name, area}"
//	@Success		202		{object}	controller.Job
//	@Failure		400		{object}	web.APIError	"code invalid_payload"
//	@Failure		403		{object}	web.APIError	"code not_admin"
//	@Failure		409		{object}	web.APIError	"code busy"
//	@Failure		429		{object}	web.APIError	"code rate_limited"
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/commission [post]
func (s *Server) handleAPIMatterCtlCommission(c *gin.Context) {
	if !s.matterCtlAllowed(c) {
		return
	}
	if !jsonBody(c) {
		return
	}
	var body MatterCommissionRequest
	err := c.ShouldBindJSON(&body)
	var req mc.CommissionRequest
	if err == nil {
		req, err = body.request()
	}
	body.Payload, body.Passcode = "", nil
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request", "code": mc.CodeInvalidPayload})
		return
	}
	by := "panel"
	if a := c.GetString(ctxRemoteActor); a != "" {
		by = a
	}
	req.By = by
	j, err := s.matterCtl.Commission(req)
	req.Payload, req.Passcode = "", 0
	if err != nil {
		code := mc.CodeOf(err)
		c.JSON(commissionStatus(code), gin.H{"error": code, "code": code})
		return
	}
	c.JSON(http.StatusAccepted, j)
}

// MatterCommissionRequest is a pairing as a client sends it: a code (payload), or a passcode with the
// address where the device waits (a phone's hand-off).
type MatterCommissionRequest struct {
	Payload   string `json:"payload,omitempty" example:"MT:Y.K9042C00KA0648G00"`
	Passcode  *int64 `json:"passcode,omitempty" example:"20202021"`
	Address   string `json:"address,omitempty" example:"fe80::1c2:3ff:fe04:506"`
	Port      int64  `json:"port,omitempty" example:"5540"`
	VendorID  int64  `json:"vendorId,omitempty" example:"5264"`
	ProductID int64  `json:"productId,omitempty" example:"6245"`
	Name      string `json:"name" example:"Gniazdko salon"`
	Area      string `json:"area" example:"Salon"`
}

// matterPort is where a device waits in pairing mode unless the client says otherwise.
const matterPort = 5540

var errCommissionBody = errors.New("invalid pairing request")

// request checks the form; the passcode's own checks are the controller's.
func (b MatterCommissionRequest) request() (mc.CommissionRequest, error) {
	r := mc.CommissionRequest{Payload: b.Payload, Name: b.Name, Area: b.Area}
	if b.Passcode == nil && b.Address == "" {
		if b.Payload == "" {
			return r, errCommissionBody
		}
		return r, nil
	}
	if b.Payload != "" || b.Passcode == nil || *b.Passcode <= 0 || *b.Passcode > math.MaxUint32 || b.Port < 0 || b.Port > math.MaxUint16 {
		return r, errCommissionBody
	}
	a, err := netip.ParseAddr(b.Address)
	a = a.Unmap()
	// a device on the network: not vclu itself, not a broadcast
	if err != nil || a.Zone() != "" || a.IsLoopback() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return r, errCommissionBody
	}
	port := uint16(b.Port)
	if port == 0 {
		port = matterPort
	}
	r.Passcode, r.Address = uint32(*b.Passcode), netip.AddrPortFrom(a, port)
	r.VendorID, r.ProductID = knownID(b.VendorID), knownID(b.ProductID)
	return r, nil
}

// knownID is a vendor or product id, 0 (not known) for anything out of range.
func knownID(v int64) uint16 {
	if v <= 0 || v > math.MaxUint16 {
		return 0
	}
	return uint16(v)
}

// jsonBody refuses a body that is not JSON: a cross-site form or text/plain post (no preflight)
// cannot start a pairing on a panel without a password.
func jsonBody(c *gin.Context) bool {
	if c.ContentType() != "application/json" {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": "application/json required", "code": "invalid_request"})
		return false
	}
	return true
}

func commissionStatus(code string) int {
	switch code {
	case mc.CodeInvalidPayload:
		return http.StatusBadRequest
	case mc.CodeBusy:
		return http.StatusConflict
	case mc.CodeRateLimited:
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}

// handleAPIMatterCtlJob reports a pairing.
//
//	@Summary		A pairing's state
//	@Description	status pending, commissioned or failed; error one of the codes of GET /api/matter/controller (timeout, attestation_failed, already_commissioned, fabric_full, unreachable, invalid_payload, busy, rate_limited, failed) or null; device once commissioned. Kept an hour.
//	@Tags			matter
//	@Produce		json
//	@Param			id	path		string	true	"job id"
//	@Success		200	{object}	controller.Job
//	@Failure		404	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/commission/{id} [get]
func (s *Server) handleAPIMatterCtlJob(c *gin.Context) {
	if !s.matterCtlAllowed(c) {
		return
	}
	j, ok := s.matterCtl.Job(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found", "code": "not_found"})
		return
	}
	c.JSON(http.StatusOK, j)
}

// handleAPIMatterCtlUpdate renames a device or moves it to another area.
//
//	@Summary		Rename a Matter device
//	@Description	Sets the device's name and area (its objects follow at once); the id, and so the object path, stays.
//	@Tags			matter
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string	true	"device id"
//	@Param			request	body		object	true	"{name, area}"
//	@Success		200		{object}	controller.DeviceStatus
//	@Failure		403		{object}	web.APIError
//	@Failure		404		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/devices/{id} [patch]
func (s *Server) handleAPIMatterCtlUpdate(c *gin.Context) {
	if !s.matterCtlAllowed(c) {
		return
	}
	if !jsonBody(c) {
		return
	}
	var req struct {
		Name string `json:"name"`
		Area string `json:"area"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request", "code": "invalid_request"})
		return
	}
	d, err := s.matterCtl.Update(c.Param("id"), req.Name, req.Area)
	if errors.Is(err, mc.ErrUnknownDevice) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found", "code": "not_found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed", "code": mc.CodeFailed})
		return
	}
	c.JSON(http.StatusOK, d)
}

// handleAPIMatterCtlRemove removes a device.
//
//	@Summary		Remove a Matter device
//	@Description	Takes vclu off the device (the device stays in other apps it is in) and forgets it with its objects. A device that does not answer within 15 s is kept (503, code unreachable) unless force=1: then vclu only forgets it. The same removal asked again while it runs (a client that retries the same request) waits for it and gets its answer.
//	@Tags			matter
//	@Produce		json
//	@Param			id		path		string	true	"device id"
//	@Param			force	query		bool	false	"forget a device that does not answer"
//	@Success		200		{object}	web.APIOK
//	@Failure		403		{object}	web.APIError
//	@Failure		404		{object}	web.APIError
//	@Failure		503		{object}	web.APIError	"code unreachable"
//	@Security		ApiKeyAuth
//	@Router			/api/matter/controller/devices/{id} [delete]
func (s *Server) handleAPIMatterCtlRemove(c *gin.Context) {
	if !s.matterCtlAllowed(c) {
		return
	}
	r := s.matterRemove(c.Param("id"), c.Query("force") == "1" || c.Query("force") == "true")
	select {
	case <-r.done:
	case <-c.Request.Context().Done():
		return
	}
	switch err := r.err; {
	case errors.Is(err, mc.ErrUnknownDevice):
		c.JSON(http.StatusNotFound, gin.H{"error": "not found", "code": "not_found"})
	case mc.CodeOf(err) == mc.CodeUnreachable:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": mc.CodeUnreachable, "code": mc.CodeUnreachable})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": mc.CodeFailed, "code": mc.CodeFailed})
	default:
		c.JSON(http.StatusOK, gin.H{"success": true})
	}
}

// matterRemoval is one device's removal; the same request again while it runs waits for it.
type matterRemoval struct {
	done chan struct{}
	err  error // set before done closes
}

// matterRemove starts removing id, or returns the removal of id already running. It runs off
// the request's context, so the first client going away does not end it.
func (s *Server) matterRemove(id string, force bool) *matterRemoval {
	s.matterRmMu.Lock()
	defer s.matterRmMu.Unlock()
	if r := s.matterRm[id]; r != nil {
		return r
	}
	if s.matterRm == nil {
		s.matterRm = map[string]*matterRemoval{}
	}
	r := &matterRemoval{done: make(chan struct{})}
	s.matterRm[id] = r
	ctl := s.matterCtl
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		r.err = ctl.Remove(ctx, id, force)
		s.matterRmMu.Lock()
		delete(s.matterRm, id)
		s.matterRmMu.Unlock()
		close(r.done)
	}()
	return r
}
