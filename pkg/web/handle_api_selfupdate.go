package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	mcppkg "github.com/Domktorymysli/vclu/pkg/mcp"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/Domktorymysli/vclu/pkg/selfupdate"
	"github.com/gin-gonic/gin"
)

// releasePage is where a release's notes are; the bell links the result there.
const releasePage = "https://github.com/Domktorymysli/vclu/releases/tag/"

// SetSelfUpdater wires updating from the panel (#199); call it before Start.
func (s *Server) SetSelfUpdater(u *selfupdate.Updater) {
	s.selfUpdater = u
}

// updateInstall is the install type as GET /api/update tells the panel.
type updateInstall struct {
	Type    string `json:"type"`
	Updater bool   `json:"updater"` // vclu-update units installed
	Allowed bool   `json:"allowed"` // this request may start an update: shows the button
}

func (s *Server) updateInstallInfo(c *gin.Context) *updateInstall {
	if s.selfUpdater == nil {
		return &updateInstall{Type: selfupdate.TypeOther}
	}
	in := s.selfUpdater.Detect()
	return &updateInstall{Type: in.Type, Updater: in.Updater, Allowed: in.Updater && s.updateAdmin(c)}
}

// updateAdmin: a person in the panel (or a panel without a password), never an API key.
func (s *Server) updateAdmin(c *gin.Context) bool {
	return c.GetString("auth_method") == "session" || !config.IsAuthEnabled(s.serverDir)
}

func (s *Server) auditUpdate(c *gin.Context, success bool, details string) {
	actor := "updater"
	if c != nil {
		_, actor = s.requestActor(c, "user:local")
	}
	log.Printf("[Update] %s (%s)", details, actor)
	if s.mcpServer != nil {
		s.mcpServer.AddAudit(mcppkg.AuditEntry{
			Time: time.Now(), Tool: "update", Env: "runtime", Success: success, Details: details, Actor: actor,
		})
	}
}

// handleAPIUpdateInstall asks the updater for a release
//
//	@Summary		Update vCLU from the panel
//	@Description	Writes a request holding only the version for the updater unit (vclu-update.service), which downloads that release from GitHub, checks it against the release's checksums.txt, restarts vCLU and rolls back when the new version does not start. The version must be one of the releases of the last check and newer than the running one. A web session only (or a panel without a password), never an API key; JSON from the panel's own page only. Follow it with GET /api/update/status.
//	@Tags			settings
//	@Accept			json
//	@Produce		json
//	@Param			body	body		object{version=string}	true	"The release, e.g. v1.11.0"
//	@Success		202		{object}	selfupdate.Status
//	@Failure		400		{object}	web.APIError
//	@Failure		403		{object}	web.APIError
//	@Failure		409		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/update/install [post]
func (s *Server) handleAPIUpdateInstall(c *gin.Context) {
	if !s.updateAdmin(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Updating needs a web session"})
		return
	}
	// JSON from this site's page only: a form of another site cannot send it, also without a password
	if c.ContentType() != "application/json" || crossSite(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "send JSON from the panel"})
		return
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || !selfupdate.ValidVersion(body.Version) {
		c.JSON(http.StatusBadRequest, gin.H{"error": `send {"version": "vX.Y.Z"}`})
		return
	}
	if s.selfUpdater == nil || !s.selfUpdater.Detect().Updater {
		c.JSON(http.StatusBadRequest, gin.H{"error": selfupdate.ErrUnavailable.Error(), "code": "unavailable"})
		return
	}
	if !s.knownRelease(body.Version) {
		c.JSON(http.StatusBadRequest, gin.H{"error": body.Version + " is not a release of the last check", "code": "unknown_version"})
		return
	}
	switch cur := s.selfUpdater.Current(); {
	case cur == "":
		c.JSON(http.StatusBadRequest, gin.H{"error": selfupdate.ErrUnavailable.Error(), "code": "unavailable"})
		return
	case selfupdate.Compare(body.Version, cur) == 0:
		c.JSON(http.StatusBadRequest, gin.H{"error": body.Version + " is running", "code": "same_version"})
		return
	case selfupdate.Compare(body.Version, cur) < 0:
		c.JSON(http.StatusBadRequest, gin.H{"error": body.Version + " is older than " + cur, "code": "older"})
		return
	}
	err := s.selfUpdater.Ask(selfupdate.Request{Version: body.Version})
	switch {
	case errors.Is(err, selfupdate.ErrBusy):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "busy"})
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "writing the request: " + err.Error()})
		return
	}
	s.auditUpdate(c, true, fmt.Sprintf("update requested: %s -> %s", s.selfUpdater.Current(), body.Version))
	c.JSON(http.StatusAccepted, s.selfUpdater.Status())
}

// knownRelease: the version is one the update service listed in the last good check.
func (s *Server) knownRelease(v string) bool {
	if s.updateChecker == nil {
		return false
	}
	a, _ := s.updateChecker.Last()
	if a == nil {
		return false
	}
	for _, r := range a.Releases {
		if "v"+r.Version == v || r.Version == v {
			return true
		}
	}
	return false
}

// handleAPIUpdateProgress reads the updater's status
//
//	@Summary		Progress of an update from the panel
//	@Description	The updater's status.json: `state` is idle, queued, backup, download, verify, install, restart, done, rolled_back, restore_failed or failed; `data_kept` names the data directory set aside by a roll back; `log` holds the last journal lines of a failed start. A web session only.
//	@Tags			settings
//	@Produce		json
//	@Success		200	{object}	selfupdate.Status
//	@Failure		403	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/update/status [get]
func (s *Server) handleAPIUpdateProgress(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !s.updateAdmin(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Updating needs a web session"})
		return
	}
	if s.selfUpdater == nil {
		c.JSON(http.StatusOK, selfupdate.Status{State: selfupdate.StateIdle})
		return
	}
	s.reportUpdateResult()
	c.JSON(http.StatusOK, s.selfUpdater.Status())
}

// reportUpdateResult writes an update's result to the audit log once.
func (s *Server) reportUpdateResult() {
	st, ok := s.selfUpdater.TakeResult()
	if !ok {
		return
	}
	details := fmt.Sprintf("update %s: %s -> %s", st.State, st.From, st.To)
	if st.Error != "" {
		details += ": " + st.Error
	}
	s.auditUpdate(nil, st.State == selfupdate.StateDone, details)
	s.updateResultNotice(st)
}

// updateResultNotice puts the result in the bell, once (TakeResult hands it out once).
func (s *Server) updateResultNotice(st selfupdate.Status) {
	if s.notifier == nil {
		return
	}
	msg, level := notify.MsgUpdateFailed, notify.LevelError
	switch st.State {
	case selfupdate.StateDone:
		msg, level = notify.MsgUpdateDone, notify.LevelInfo
	case selfupdate.StateRolledBack:
		msg, level = notify.MsgUpdateRolledBack, notify.LevelWarning
	case selfupdate.StateRestoreFailed:
		msg = notify.MsgUpdateRestoreFailed
	}
	to := strings.TrimPrefix(st.To, "v")
	e := notify.Entry{
		// a key per result: two results never merge into one entry
		Kind: notify.KindEvent, Source: notify.SourceUpdate, Level: level, Key: "update-result:" + st.FinishedAt,
		Msg: msg, Params: map[string]string{"version": to, "from": strings.TrimPrefix(st.From, "v")},
		Link: "#update-result",
	}
	if selfupdate.ValidVersion(st.To) {
		e.Params["url"] = releasePage + st.To
	}
	if st.State != selfupdate.StateDone {
		e.Detail = st.Error
	}
	s.notifier.Add(e)
}

// UpdateStarted tells the updater this version started (call it once the web server answers)
// and reports its result, which the updater writes a moment later.
func (s *Server) UpdateStarted(ctx context.Context) {
	if s.selfUpdater == nil {
		return
	}
	if err := s.selfUpdater.MarkStarted(); err != nil {
		log.Printf("[Update] start not marked: %v", err)
		return
	}
	switch st := s.selfUpdater.Status(); {
	case st.Final():
		s.reportUpdateResult()
		return
	case st.State == selfupdate.StateIdle:
		return
	}
	go func() {
		for range 60 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			if st := s.selfUpdater.Status(); st.Final() {
				s.reportUpdateResult()
				return
			}
		}
	}()
}
