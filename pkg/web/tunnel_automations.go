package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
)

// Automations through the tunnel (protocol section 7b): the
// cloud lists and changes them for the app, as the person in X-Vclu-Actor. Everyone in the home
// sees all of them; only the author changes theirs, which is checked here, not taken from the
// cloud. What an automation by cloud:<id> may touch is decided when it runs (cmd/vclu,
// cloudPeople), not here.

// maxStandingPerPerson is how many standing automations one person may keep; a one-off ends
// within maxOnceAhead; its text and note are short.
const (
	maxStandingPerPerson = 10
	maxOnceAhead         = 7 * 24 * time.Hour
	maxAutomationText    = 500
)

func (s *Server) tunnelAutomationRoutes(r *gin.Engine) {
	r.GET(proto.PathAutomations, s.tunnelAutomations)
	r.POST(proto.PathAutomations, s.tunnelAutomationPut)
	r.GET(proto.PathAutomations+"/:id", s.tunnelAutomation)
	r.PATCH(proto.PathAutomations+"/:id", s.tunnelAutomationPatch)
	r.DELETE(proto.PathAutomations+"/:id", s.tunnelAutomationDelete)
	r.GET(proto.PathAutomations+"/:id/versions", s.tunnelAutomationVersions)
	r.GET(proto.PathAutomations+"/:id/versions/:n", s.tunnelAutomationVersion)
	r.POST(proto.PathAutomationPhrase, s.tunnelAutomationPhrase)
}

func toProtoVersion(v automation.Version) proto.AutomationVersion {
	out := proto.AutomationVersion{Version: v.Version, At: unix(v.At), By: v.By, Note: v.Note, Text: v.Text,
		Kind: proto.AutomationStanding, Code: v.Code, RestoredFrom: v.RestoredFrom}
	if v.Ends != (automation.Ends{}) {
		out.Kind, out.EndsAt = proto.AutomationOnce, v.Ends.At
	}
	return out
}

func (s *Server) tunnelAutomationVersions(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	if _, ok := s.tunnelVisible(c, c.Param("id")); !ok {
		return
	}
	vs, err := s.automations.Versions(c.Param("id"))
	if err != nil {
		automationErr(c, http.StatusNotFound, proto.AutomationErrNotFound, "no such automation")
		return
	}
	out := []proto.AutomationVersion{}
	for _, v := range vs {
		out = append(out, toProtoVersion(v))
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) tunnelAutomationVersion(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	if _, ok := s.tunnelVisible(c, c.Param("id")); !ok {
		return
	}
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		automationErr(c, http.StatusNotFound, proto.AutomationErrNotFound, "no such version")
		return
	}
	v, err := s.automations.Version(c.Param("id"), n)
	if err != nil {
		automationErr(c, http.StatusNotFound, proto.AutomationErrNotFound, "no such version")
		return
	}
	c.JSON(http.StatusOK, toProtoVersion(v))
}

func automationErr(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, proto.AutomationError{Error: code, Message: msg})
}

func (s *Server) tunnelAutomationsReady(c *gin.Context) bool {
	// Someone the last members list does not name gets nothing, as for dashboards.
	if s.local != nil {
		if _, member, known := s.local.MemberRoles(c.GetString(ctxRemoteActor)); known && !member {
			c.AbortWithStatus(http.StatusNotFound)
			return false
		}
	}
	if !s.automationsOn() {
		automationErr(c, http.StatusServiceUnavailable, proto.AutomationErrOff, "automations are off in vclu")
		return false
	}
	return true
}

// tunnelAppOn lets a member write automations only when the owner allows the app in vclu.
func (s *Server) tunnelAppOn(c *gin.Context) bool {
	if !config.AutomationsAppOn(s.serverDir) {
		automationErr(c, http.StatusForbidden, proto.AutomationErrNotAllowed, "automations from the app are off in vclu")
		return false
	}
	return true
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func toProtoRun(r automation.Run, names map[string]string) proto.AutomationRun {
	out := proto.AutomationRun{At: unix(r.At), Cause: r.Cause, Error: r.Error}
	for _, e := range r.Effects {
		out.Effects = append(out.Effects, proto.AutomationEffect{Kind: e.Kind, Path: e.Path, Name: names[e.Path],
			Value: e.Value, Method: e.Method, Text: e.Text, Result: e.Result})
	}
	return out
}

func (s *Server) toProtoAutomation(a automation.Summary, names map[string]string) proto.Automation {
	out := proto.Automation{
		ID: a.ID, Text: a.Text, Author: a.Author, Kind: proto.AutomationStanding, Enabled: a.Enabled,
		Status: a.Status, Reason: a.Reason, NotifyOnRun: a.NotifyOnRun, Triggers: a.Triggers, Phrases: a.Phrases,
		Created: unix(a.Created), Updated: unix(a.Updated), UpdatedBy: a.UpdatedBy,
		Version: a.Version, Note: a.Note, Devices: []proto.AutomationDevice{},
	}
	if a.Ends != (automation.Ends{}) {
		out.Kind, out.EndsAt = proto.AutomationOnce, a.Ends.At
	}
	if a.Next != nil {
		out.Next = a.Next.Unix()
	}
	if a.LastRun != nil {
		r := toProtoRun(*a.LastRun, names)
		out.LastRun = &r
	}
	for _, p := range a.Devices {
		out.Devices = append(out.Devices, proto.AutomationDevice{Path: p, Name: names[p]})
	}
	return out
}

func (s *Server) automationNames(list ...automation.Summary) map[string]string {
	var paths []string
	for _, a := range list {
		paths = append(paths, a.Devices...)
	}
	if len(paths) == 0 {
		return map[string]string{}
	}
	return s.automations.Names(paths)
}

// SetAutomationViewer says whether a home member may see a device in the app. Through the
// tunnel a member sees another's automation only when they may see each of its devices.
func (s *Server) SetAutomationViewer(f func(actor, path string) bool) {
	s.automationViewer = f
}

// SetAutomationLevel says what a home member could do with a device from the app: who may run
// an automation by its phrase.
func (s *Server) SetAutomationLevel(f func(actor, path string) string) {
	s.automationLevel = f
}

// automationVisible: to its author always, to another member when they see all its devices.
func (s *Server) automationVisible(actor string, a automation.Summary) bool {
	if a.Author == actor {
		return true
	}
	if s.automationViewer == nil {
		return false
	}
	for _, p := range a.Devices {
		if !s.automationViewer(actor, p) {
			return false
		}
	}
	return true
}

// tunnelVisible reads automation id for the member asking, or answers 404 and returns false.
func (s *Server) tunnelVisible(c *gin.Context, id string) (automation.Detail, bool) {
	d, err := s.automations.Get(id)
	if err != nil {
		readErr(c, err, http.StatusNotFound, proto.AutomationErrNotFound)
		return d, false
	}
	if !s.automationVisible(c.GetString(ctxRemoteActor), d.Summary) {
		automationErr(c, http.StatusNotFound, proto.AutomationErrNotFound, "no such automation")
		return d, false
	}
	return d, true
}

func (s *Server) tunnelAutomations(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	all, err := s.automations.List()
	if err != nil {
		readErr(c, err, http.StatusInternalServerError, "internal")
		return
	}
	actor := c.GetString(ctxRemoteActor)
	out := proto.AutomationList{Automations: []proto.Automation{}}
	var list []automation.Summary
	for _, a := range all {
		if s.automationVisible(actor, a) {
			list = append(list, a)
		} else {
			out.Hidden++
		}
	}
	names := s.automationNames(list...)
	for _, a := range list {
		out.Automations = append(out.Automations, s.toProtoAutomation(a, names))
	}
	if p := s.automations.Paused(); p != nil {
		out.Paused = &proto.AutomationsPaused{By: p.By, At: unix(p.At), Reason: p.Reason}
	}
	out.AppOff = !config.AutomationsAppOn(s.serverDir)
	c.JSON(http.StatusOK, out)
}

func (s *Server) tunnelAutomation(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	d, ok := s.tunnelVisible(c, c.Param("id"))
	if !ok {
		return
	}
	names := s.automationNames(d.Summary)
	out := s.toProtoAutomation(d.Summary, names)
	out.Code = d.Code
	for _, r := range d.Runs {
		out.Runs = append(out.Runs, toProtoRun(r, names))
	}
	c.JSON(http.StatusOK, out)
}

// changeErr answers a failed change: another's automation (changed hands since authorOnly) is
// forbidden, anything else status and code.
func (s *Server) changeErr(c *gin.Context, err error, status int, code string) {
	if s.phraseTaken(c, err) {
		return
	}
	if errors.Is(err, automation.ErrNotAuthor) {
		automationErr(c, http.StatusForbidden, proto.AutomationErrForbidden, err.Error())
		return
	}
	automationErr(c, status, code, err.Error())
}

// phraseTaken answers 409 when err is a taken phrase, naming the automation that has it only to
// someone who sees it.
func (s *Server) phraseTaken(c *gin.Context, err error) bool {
	var taken *automation.PhraseTakenError
	if !errors.As(err, &taken) {
		return false
	}
	msg := taken.Error()
	if s.automationVisible(c.GetString(ctxRemoteActor), taken.By) {
		msg = taken.Named()
	}
	automationErr(c, http.StatusConflict, proto.AutomationErrPhraseTaken, msg)
	return true
}

// readErr answers a failed read: a busy engine is 503 busy, anything else status and code.
func readErr(c *gin.Context, err error, status int, code string) {
	if errors.Is(err, automation.ErrBusy) {
		automationErr(c, http.StatusServiceUnavailable, proto.AutomationErrBusy, err.Error())
		return
	}
	if errors.Is(err, automation.ErrNotFound) {
		automationErr(c, http.StatusNotFound, proto.AutomationErrNotFound, "no such automation")
		return
	}
	automationErr(c, status, code, err.Error())
}

// authorOnly finds the automation, from what is saved, and lets only its author through.
func (s *Server) authorOnly(c *gin.Context) (string, bool) {
	en, err := s.automations.Stored(c.Param("id"))
	if err != nil { // a bad id is not found, as for a read
		readErr(c, err, http.StatusNotFound, proto.AutomationErrNotFound)
		return "", false
	}
	if en.Author != c.GetString(ctxRemoteActor) {
		automationErr(c, http.StatusForbidden, proto.AutomationErrForbidden, "only its author changes an automation")
		return "", false
	}
	return en.ID, true
}

// newAutomationID is a random free id ("a" and 10 hex digits): two created at once never meet.
func (s *Server) newAutomationID() string {
	for {
		b := make([]byte, 5)
		rand.Read(b)
		id := "a" + hex.EncodeToString(b)
		if _, err := s.automations.Stored(id); errors.Is(err, automation.ErrNotFound) {
			return id
		}
	}
}

// endOfNextDay is when a one-off gives up by default: midnight after tomorrow, local time.
func endOfNextDay(now time.Time) int64 {
	y, m, d := now.Date()
	return time.Date(y, m, d+2, 0, 0, 0, 0, now.Location()).Unix()
}

func (s *Server) tunnelAutomationPut(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) || !s.tunnelAppOn(c) {
		return
	}
	actor := c.GetString(ctxRemoteActor)
	var req proto.AutomationPut
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" || strings.TrimSpace(req.Text) == "" ||
		(req.Kind != proto.AutomationStanding && req.Kind != proto.AutomationOnce) {
		automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, "code, text and kind (standing or once) are required")
		return
	}
	if req.ID == "" {
		req.ID = s.newAutomationID()
	} else if err := automation.ValidID(req.ID); err != nil {
		automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, err.Error())
		return
	} else if old, err := s.automations.Stored(req.ID); err == nil {
		if old.Author != actor {
			automationErr(c, http.StatusForbidden, proto.AutomationErrForbidden, "only its author changes an automation")
			return
		}
	}
	spec := automation.Spec{ID: req.ID, Code: req.Code, Text: strings.TrimSpace(req.Text), NotifyOnRun: req.NotifyOnRun,
		Note: strings.TrimSpace(req.Note), RestoredFrom: req.RestoredFrom}
	if len([]rune(spec.Text)) > maxAutomationText || len([]rune(spec.Note)) > maxAutomationText {
		automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, fmt.Sprintf("text and note: at most %d characters", maxAutomationText))
		return
	}
	if req.Kind == proto.AutomationOnce {
		now := time.Now()
		spec.Ends = automation.Ends{Runs: 1, At: req.EndsAt}
		if spec.Ends.At == 0 {
			spec.Ends.At = endOfNextDay(now)
		}
		if spec.Ends.At <= now.Unix() || spec.Ends.At > now.Add(maxOnceAhead).Unix() {
			automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, "a one-off ends within a week")
			return
		}
	}
	sim, err := s.automations.PutOwn(spec, actor, maxStandingPerPerson, true, req.DryRun, nil)
	switch {
	case errors.Is(err, automation.ErrNotAuthor):
		automationErr(c, http.StatusForbidden, proto.AutomationErrForbidden, err.Error())
		return
	case errors.Is(err, automation.ErrLimit):
		automationErr(c, http.StatusConflict, proto.AutomationErrLimit, err.Error())
		return
	case errors.Is(err, automation.ErrChanged):
		automationErr(c, http.StatusConflict, proto.AutomationErrInvalid, err.Error())
		return
	}
	if err != nil {
		s.changeErr(c, err, http.StatusBadRequest, proto.AutomationErrInvalid)
		return
	}
	out := proto.AutomationPutResult{ID: req.ID, Accepted: sim.Error == "", Error: sim.Error}
	out.Simulation = proto.AutomationSimulation{From: unix(sim.From), To: unix(sim.To), Runs: []proto.AutomationRun{}, Waits: sim.Waits}
	var paths []string
	for _, r := range sim.Runs {
		for _, e := range r.Effects {
			paths = append(paths, e.Path)
		}
	}
	names := map[string]string{}
	if len(paths) > 0 {
		names = s.automations.Names(paths)
	}
	for _, r := range sim.Runs {
		pr := toProtoRun(r, names)
		for i := range pr.Effects {
			pr.Effects[i].Result = "simulated"
		}
		out.Simulation.Runs = append(out.Simulation.Runs, pr)
	}
	for _, cf := range sim.Conflicts {
		pc := proto.AutomationConflict{ID: cf.ID, Path: cf.Path}
		if t, err := time.Parse(time.RFC3339, cf.At); err == nil {
			pc.At = t.Unix()
		}
		if o, err := s.automations.Stored(cf.ID); err == nil {
			pc.Author = o.Author
		}
		out.Simulation.Conflicts = append(out.Simulation.Conflicts, pc)
	}
	if !req.DryRun {
		if d, err := s.automations.Get(req.ID); err == nil {
			a := s.toProtoAutomation(d.Summary, s.automationNames(d.Summary))
			out.Automation = &a
		}
	}
	c.JSON(http.StatusOK, out)
}

func (s *Server) tunnelAutomationPatch(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	id, ok := s.authorOnly(c)
	if !ok {
		return
	}
	var req proto.AutomationPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, err.Error())
		return
	}
	// with the app off a member may still turn theirs off, nothing else
	if (req.Enabled == nil || *req.Enabled || req.NotifyOnRun != nil) && !s.tunnelAppOn(c) {
		return
	}
	actor := c.GetString(ctxRemoteActor)
	if req.NotifyOnRun != nil {
		if err := s.automations.SetNotifyOnRunOwn(id, *req.NotifyOnRun, actor); err != nil {
			s.changeErr(c, err, http.StatusInternalServerError, "internal")
			return
		}
	}
	if req.Enabled != nil {
		if err := s.automations.SetEnabledOwn(id, *req.Enabled, actor); err != nil {
			s.changeErr(c, err, http.StatusBadRequest, proto.AutomationErrInvalid)
			return
		}
	}
	d, err := s.automations.Get(id)
	if err != nil {
		readErr(c, err, http.StatusInternalServerError, "internal")
		return
	}
	c.JSON(http.StatusOK, s.toProtoAutomation(d.Summary, s.automationNames(d.Summary)))
}

func (s *Server) tunnelAutomationDelete(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	id, ok := s.authorOnly(c)
	if !ok {
		return
	}
	if err := s.automations.DeleteOwn(id, c.GetString(ctxRemoteActor)); err != nil {
		s.changeErr(c, err, http.StatusInternalServerError, "internal")
		return
	}
	c.Status(http.StatusNoContent)
}

// tunnelAutomationPhrase runs the automation waiting for what the person said. One they may not
// run is answered as an unknown phrase; without a members list the house knows nobody, so
// nothing matches.
func (s *Server) tunnelAutomationPhrase(c *gin.Context) {
	if !s.tunnelAutomationsReady(c) {
		return
	}
	var req proto.AutomationPhrase
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Text) == "" || len([]rune(req.Text)) > maxAutomationText {
		automationErr(c, http.StatusBadRequest, proto.AutomationErrInvalid, fmt.Sprintf("text is required, at most %d characters", maxAutomationText))
		return
	}
	actor := c.GetString(ctxRemoteActor)
	member := false
	if s.local != nil {
		_, member, _ = s.local.MemberRoles(actor)
	}
	if !member || s.automationLevel == nil {
		c.JSON(http.StatusOK, proto.AutomationPhraseResult{})
		return
	}
	res, err := s.automations.RunPhrase(c.Request.Context(), req.Text, actor, func(path string, control bool) bool {
		level := s.automationLevel(actor, path)
		return level == automation.LevelFull || (!control && level == automation.LevelReadonly)
	})
	if err != nil {
		readErr(c, err, http.StatusInternalServerError, "internal")
		return
	}
	out := proto.AutomationPhraseResult{Matched: res.Matched, ID: res.ID, Name: res.Text}
	if res.Paused {
		out.Reason = "paused"
	}
	if res.Run != nil {
		var paths []string
		for _, e := range res.Run.Effects {
			if e.Path != "" {
				paths = append(paths, e.Path)
			}
		}
		names := map[string]string{}
		if len(paths) > 0 {
			names = s.automations.Names(paths)
		}
		run := toProtoRun(*res.Run, names)
		out.Run = &run
	}
	c.JSON(http.StatusOK, out)
}
