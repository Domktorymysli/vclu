package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Domktorymysli/vclu/pkg/stats"
)

// handleStatsPage renders the statistics page
func (s *Server) handleStatsPage(c *gin.Context) {
	data := gin.H{
		"currentPage":     "stats",
		"configured":      s.isConfigured,
		"supportsModules": s.supportsModules,
		"t":               s.getTranslations(c)["t"],
		"lang":            s.getLang(c),
	}
	if s.storage != nil {
		data["storage"] = newStorageView(s.storage.Snapshot(), s.getLang(c))
	}
	s.renderHTML(c, http.StatusOK, "stats.html", data)
}

// handleAPIStats returns current metrics snapshot
//
//	@Summary		Metrics snapshot
//	@Description	Current application metrics snapshot (uptime, HTTP, Lua, MQTT, HomeKit, Matter, protocol sections), enriched with live MQTT broker counters, HomeKit status, the Matter bridge (running, devices, paired ecosystems, sessions, commands and failed commands) and Lua runtime busy/lag gauges when available.
//	@Tags			stats
//	@Produce		json
//	@Success		200	{object}	stats.AppMetricsSnapshot
//	@Failure		503	{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/stats [get]
func (s *Server) handleAPIStats(c *gin.Context) {
	if s.metrics == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "Metrics not available",
		})
		return
	}

	snapshot := s.metrics.Snapshot()

	// Enrich with MQTT broker stats if available
	if s.brokerController != nil {
		broker := s.brokerController.GetMQTTBroker()
		if broker != nil {
			brokerStats := broker.Stats()
			// Override MQTT section with broker stats
			snapshot.MQTT.Connected = brokerStats.Running
			snapshot.MQTT.Published = brokerStats.MessagesSent
			snapshot.MQTT.Received = brokerStats.MessagesReceived
		}
	}

	// Enrich with HomeKit status
	if s.homekitServer != nil {
		hkStatus := s.homekitServer.GetStatus()
		snapshot.HomeKit.Running = hkStatus.Running
	}

	if s.matter != nil {
		snapshot.Matter = s.matter.Status().Snapshot()
	}

	// Enrich with CLU Protocol running status
	snapshot.Protocol.Running = s.isConfigured

	// Enrich with runtime metrics from collector
	if s.metricsCollector != nil {
		for _, m := range s.metricsCollector.List() {
			switch m.Path {
			case "runtime:busy_percent":
				snapshot.Lua.BusyPercent = m.Latest
			case "runtime:loop_lag_ms":
				snapshot.Lua.LoopLagMs = m.Latest
			}
		}
	}

	if s.automationsOn() {
		if a, ok := s.automations.Stats(); ok {
			as := stats.AutomationsSnapshot(a)
			snapshot.Automations = &as
		}
	}

	c.JSON(http.StatusOK, snapshot)
}

// handleAPIStatsTimeSeries returns time series data for charts
//
//	@Summary		Metrics time series
//	@Description	Time series data for the statistics charts, keyed by metric name. Pass "since" (Unix milliseconds) to receive only data points recorded after that moment, for incremental chart updates.
//	@Tags			stats
//	@Produce		json
//	@Param			since	query		integer	false	"Unix timestamp in milliseconds; return only newer data points"
//	@Success		200		{object}	map[string][]stats.DataPoint
//	@Failure		503		{object}	web.APIError
//	@Security		ApiKeyAuth
//	@Router			/api/stats/timeseries [get]
func (s *Server) handleAPIStatsTimeSeries(c *gin.Context) {
	if s.metrics == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "Metrics not available",
		})
		return
	}

	// Check for "since" parameter for incremental updates
	if sinceStr := c.Query("since"); sinceStr != "" {
		if sinceMs, err := strconv.ParseInt(sinceStr, 10, 64); err == nil {
			c.JSON(http.StatusOK, s.metrics.GetTimeSeriesSince(time.UnixMilli(sinceMs)))
			return
		}
	}

	// Return all time series data
	c.JSON(http.StatusOK, s.metrics.GetTimeSeries())
}

// handleMetrics returns metrics in Prometheus text format
//
//	@Summary		Prometheus metrics
//	@Description	Application metrics in Prometheus text exposition format (version 0.0.4), for scraping, including the Matter bridge (vclu_matter_*). Returns a comment line with status 503 when metrics are not available.
//	@Tags			system
//	@Produce		plain
//	@Success		200	{string}	string	"Prometheus text exposition format"
//	@Failure		503	{string}	string	"# Metrics not available"
//	@Security		ApiKeyAuth
//	@Router			/metrics [get]
func (s *Server) handleMetrics(c *gin.Context) {
	if s.metrics == nil {
		c.String(http.StatusServiceUnavailable, "# Metrics not available\n")
		return
	}

	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	c.String(http.StatusOK, s.metrics.PrometheusFormat()+s.storagePrometheus()+s.matterPrometheus())
}

// matterPrometheus is the Matter bridge for /metrics; nothing without the bridge.
func (s *Server) matterPrometheus() string {
	if s.matter == nil {
		return ""
	}
	m := s.matter.Status().Snapshot()
	var b strings.Builder
	metric := func(name, kind, help string, v int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n%s %d\n\n", name, help, name, kind, name, v)
	}
	running := int64(0)
	if m.Running {
		running = 1
	}
	metric("vclu_matter_running", "gauge", "Matter bridge status (1=running, 0=off)", running)
	metric("vclu_matter_devices", "gauge", "Devices on the Matter bridge", int64(m.Devices))
	metric("vclu_matter_fabrics", "gauge", "Paired Matter ecosystems", int64(m.Fabrics))
	metric("vclu_matter_sessions", "gauge", "Secure sessions of Matter controllers", int64(m.Sessions))
	metric("vclu_matter_commands_total", "counter", "Total commands from Matter ecosystems", m.Commands)
	metric("vclu_matter_failures_total", "counter", "Total Matter commands refused, failed or timed out", m.Failures)
	return b.String()
}
