package web

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/logstream"
	"github.com/gin-gonic/gin"
)

// handleDebug renders the debug page
func (s *Server) handleDebug(c *gin.Context) {
	trans := s.getTranslations(c)

	data := gin.H{
		"title":           "Debug Logs",
		"currentPage":     "debug",
		"configured":      s.isConfigured,
		"supportsModules": s.supportsModules,
		"lang":            trans["lang"],
		"t":               trans["t"],
		"langs":           trans["langs"],
	}

	s.renderHTML(c, http.StatusOK, "debug.html", data)
}

// handleAPIDebugStream handles SSE streaming of logs
func (s *Server) handleAPIDebugStream(c *gin.Context) {
	if s.logStream == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "log stream not available"})
		return
	}

	// Set SSE headers
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no") // Disable nginx buffering

	// Send history as initial batch
	history := s.logStream.GetHistory()
	for _, entry := range history {
		data, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		c.SSEvent("message", string(data))
	}
	c.Writer.Flush()

	// Subscribe to new logs
	ch := s.logStream.Subscribe()
	defer s.logStream.Unsubscribe(ch)

	// Stream until client disconnects
	for {
		select {
		case entry := <-ch:
			data, err := json.Marshal(entry)
			if err != nil {
				continue
			}
			c.SSEvent("message", string(data))
			c.Writer.Flush()
		case <-c.Request.Context().Done():
			return
		}
	}
}

// handleAPIDebugSources returns available log sources
func (s *Server) handleAPIDebugSources(c *gin.Context) {
	if s.logStream == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "log stream not available"})
		return
	}

	sources := s.logStream.GetSources()
	c.JSON(http.StatusOK, gin.H{
		"sources": sources,
	})
}

// handleAPIDebugHistory returns buffered log history
func (s *Server) handleAPIDebugHistory(c *gin.Context) {
	if s.logStream == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "log stream not available"})
		return
	}

	history := s.logStream.GetHistory()
	c.JSON(http.StatusOK, gin.H{
		"entries": history,
		"count":   len(history),
	})
}

// handleAPIDebugStats returns log stream statistics
func (s *Server) handleAPIDebugStats(c *gin.Context) {
	if s.logStream == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "log stream not available"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"entryCount":  s.logStream.EntryCount(),
		"clientCount": s.logStream.ClientCount(),
		"sources":     s.logStream.GetSources(),
	})
}

// debugStatus is the Debug page's "Show debug" state.
func (s *Server) debugStatus() gin.H {
	out := gin.H{"on": false, "always": s.logStream.DebugAlways(), "window_s": int(logstream.DebugWindow.Seconds())}
	if until := s.logStream.DebugUntil(); !until.IsZero() {
		out["on"] = true
		out["until"] = until.Format(time.RFC3339)
		out["left_s"] = int(s.logStream.Remaining().Seconds())
	}
	return out
}

// handleAPIDebugKeep reports whether debug lines are kept now (GET) or starts or stops
// keeping them for 15 minutes (POST {"on": bool}); a person in the panel only, never saved.
func (s *Server) handleAPIDebugKeep(c *gin.Context) {
	if s.logStream == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "log stream not available"})
		return
	}
	if c.Request.Method == http.MethodPost {
		if c.GetString("auth_method") != "session" && config.IsAuthEnabled(s.serverDir) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Show debug needs a web session"})
			return
		}
		var req struct {
			On *bool `json:"on"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.On == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": `body must be {"on": true|false}`})
			return
		}
		if *req.On {
			s.logStream.KeepDebug()
		} else {
			s.logStream.StopDebug()
		}
	}
	c.JSON(http.StatusOK, s.debugStatus())
}
