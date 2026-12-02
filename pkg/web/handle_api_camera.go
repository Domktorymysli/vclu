package web

import (
	"fmt"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Domktorymysli/vclu/pkg/camera"
	"github.com/gin-gonic/gin"
)

// GET /api/camera/:id/snapshot — proxy camera snapshot image; ?fresh=1 is the quick view
// (cameraMaxAge)
func (s *Server) handleAPICameraSnapshot(c *gin.Context) {
	if s.cameraManager == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "camera not available"})
		return
	}

	c.Header("X-Content-Type-Options", "nosniff")
	id := c.Param("id")
	fresh := c.Query("fresh") == "1"

	data, contentType, err := s.cameraManager.Snapshot(id, s.cameraMaxAge(c, fresh))
	if err != nil {
		// the detail names the camera's address on the LAN: for the log, not for a viewer
		// who may be outside, through the cloud (never its URL: camera.Manager drops it)
		s.logCameraFailure(id, err.Error())
		c.JSON(http.StatusBadGateway, gin.H{"error": "camera not available"})
		return
	}

	if contentType == "" {
		contentType = "image/jpeg"
	}
	if !snapshotType(contentType) {
		s.logCameraFailure(id, fmt.Sprintf("not an image (%.40q)", contentType))
		c.JSON(http.StatusBadGateway, gin.H{"error": "camera not available"})
		return
	}

	if fresh {
		c.Header("Cache-Control", "no-store")
	} else {
		// Allow caching for a few seconds (matches manager cache TTL)
		c.Header("Cache-Control", "private, max-age=3")
	}
	c.Data(http.StatusOK, contentType, data)
}

// cameraLogEvery is how often a camera that keeps failing the same way is logged.
const cameraLogEvery = time.Minute

type cameraFailure struct {
	at  time.Time
	msg string
}

// logCameraFailure logs a camera's failed snapshot once per cameraLogEvery, or when the error
// changes: an offline camera on an open dashboard would fill the log.
func (s *Server) logCameraFailure(id, msg string) {
	now := time.Now()
	if s.cameraManager.Now != nil {
		now = s.cameraManager.Now()
	}
	s.cameraLogMu.Lock()
	last, seen := s.cameraLogs[id]
	quiet := seen && last.msg == msg && now.Sub(last.at) < cameraLogEvery
	if !quiet {
		if s.cameraLogs == nil || (!seen && len(s.cameraLogs) >= 256) {
			s.cameraLogs = map[string]cameraFailure{} // ids come from the URL: kept bounded
		}
		s.cameraLogs[id] = cameraFailure{at: now, msg: msg}
	}
	s.cameraLogMu.Unlock()
	if !quiet {
		log.Printf("[CAMERA] snapshot %q: %s", id, msg)
	}
}

// snapshotType is whether a camera's Content-Type may be passed on: an image, but not SVG,
// which is a document with scripts.
func snapshotType(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	return err == nil && strings.HasPrefix(mt, "image/") && mt != "image/svg+xml"
}

// cameraMaxAge is how old a snapshot this request may get: a fresh one (the quick view) at
// home, on the panel or the apps' LAN listener, is 0.5 s old at most; through the cloud 1 s,
// and only for camera.FreshWindow from the viewer's first fresh request (camera.FreshLimit);
// anything else 3 s. The cache is shared, so a camera is asked at most this often.
func (s *Server) cameraMaxAge(c *gin.Context, fresh bool) time.Duration {
	if !fresh {
		return camera.CacheTTL
	}
	actor := c.GetString(ctxRemoteActor)
	if actor == "" || c.GetBool(ctxLAN) {
		return camera.FreshLAN
	}
	if s.cameraFreshLimit().Allow(actor) {
		return camera.FreshRemote
	}
	return camera.CacheTTL
}

// cameraFreshLimit is the quick views' limit through the cloud (tests may set cameraFresh first).
func (s *Server) cameraFreshLimit() *camera.FreshLimit {
	s.cameraFreshOnce.Do(func() {
		if s.cameraFresh == nil {
			s.cameraFresh = camera.NewFreshLimit()
		}
	})
	return s.cameraFresh
}

// handleLocalCameraStream answers GET /api/camera/:id/stream?name= on the apps' LAN listener
// only: {"url": the stream's RTSP address with its credentials}, for a camera on a dashboard
// this viewer sees and may open now (its PIN given, as for its values). Anything else is 404, as
// is a camera without that stream ("" or no name: its first). The app plays it from the camera.
func (s *Server) handleLocalCameraStream(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	notFound := func() { c.JSON(http.StatusNotFound, gin.H{"error": "stream not found"}) }
	if !c.GetBool(ctxLAN) || s.cameraManager == nil || s.luaExecutor == nil {
		notFound()
		return
	}
	id := c.Param("id")
	if !s.cameraManager.HasStreams(id) {
		notFound()
		return
	}
	if !s.cameraOpen(c, id) {
		notFound()
		return
	}
	u, ok := s.cameraManager.StreamURL(id, c.Query("name"))
	if !ok {
		notFound()
		return
	}
	c.PureJSON(http.StatusOK, gin.H{"url": u}) // the & of a query as it is
}

// cameraOpen is whether this remote viewer may have camera id now: it is on a dashboard they
// see and may open (its PIN given, as for its values).
func (s *Server) cameraOpen(c *gin.Context, id string) bool {
	for _, d := range s.viewerCameraDashboards(c, id) {
		if st, _, _ := s.dashboardAccess(c, d); st == 0 {
			return true
		}
	}
	return false
}
