package web

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/metrics"
	"github.com/gin-gonic/gin"
)

// barsSpec is what Dashboard.API.barsSpec says a bars widget aggregates.
type barsSpec struct {
	Path    string `json:"path"`
	Compare string `json:"compare"`
	Bucket  string `json:"bucket"`
	Buckets int    `json:"buckets"`
	Agg     string `json:"agg"`
	Zone    string `json:"zone"`
	Error   string `json:"error"`
	Status  int    `json:"status"`
	// A source function's samples, given by Lua instead of a metric path
	PathFn         bool       `json:"pathFn"`
	PathSamples    sampleList `json:"pathSamples"`
	CompareFn      bool       `json:"compareFn"`
	CompareSamples sampleList `json:"compareSamples"`
}

// sampleList reads Lua's empty table, encoded as {}, as no samples.
type sampleList []metrics.Sample

func (l *sampleList) UnmarshalJSON(b []byte) error {
	if string(b) == "{}" {
		*l = nil
		return nil
	}
	return json.Unmarshal(b, (*[]metrics.Sample)(l))
}

type barsBucket struct {
	T       int64    `json:"t"`
	Date    string   `json:"date"` // YYYY-MM-DD in the house's zone
	Weekday int      `json:"wd"`   // 0 = Sunday
	Hour    int      `json:"h"`
	EndHour int      `json:"eh"` // the local hour it ends (03 after a spring-forward 01)
	V       *float64 `json:"v"`
	C       *float64 `json:"c,omitempty"`
	Partial bool     `json:"partial,omitempty"`
	Old     bool     `json:"old,omitempty"` // starts before the retention: no data is kept for it
}

type barsResult struct {
	Bucket  string       `json:"bucket"`
	Agg     string       `json:"agg"`
	Zone    string       `json:"zone"`
	Kept    int          `json:"kept"` // days of samples the collector keeps
	Buckets []barsBucket `json:"buckets"`
}

// handleAPIDashboardBars returns the buckets of a bars widget, aggregated here, under the
// dashboard's own auth; the widget names its metrics, so a page reads no other.
func (s *Server) handleAPIDashboardBars(c *gin.Context) {
	id := c.Param("id")
	if s.luaExecutor == nil || s.metricsCollector == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "metrics not available"})
		return
	}
	if !s.checkDashboardAuth(c, id) {
		return
	}
	widget := c.Query("widget")
	if widget == "" || len(widget) > 128 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "widget is required (max 128 chars)"})
		return
	}
	key := id + "\x00" + widget + roleKey(c) // a remote role sees its own view of the dashboard
	if data, ok := dashCache.getBars(key); ok {
		if s.dashWidgetHidden(c, id, widget) {
			c.JSON(http.StatusForbidden, gin.H{"error": "bars widget is hidden"})
			return
		}
		c.Data(http.StatusOK, "application/json", []byte(data))
		return
	}
	role := roleArg(c)
	status, data := barsFlight.do(key, func() (int, []byte) { return barsLoad(s, id, widget, role, key) })
	c.Data(status, "application/json", data)
}

// barsLoad reads the widget's spec (role is roleArg's, for a remote viewer) and aggregates it; a
// 200 answer is cached under key.
var barsLoad = func(s *Server, id, widget, role, key string) (int, []byte) {
	fail := func(status int, msg string) (int, []byte) {
		b, _ := json.Marshal(gin.H{"error": msg})
		return status, b
	}
	raw, err := s.luaExecutor.Execute(fmt.Sprintf(`Dashboard.API.barsSpec("%s", "%s"%s)`, luaEscape(id), luaEscape(widget), role))
	if err != nil {
		log.Printf("[DASHBOARD] %s bars %s: %v", id, widget, err)
		return fail(http.StatusInternalServerError, "bars unavailable")
	}
	var spec barsSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return fail(http.StatusInternalServerError, "bars unavailable")
	}
	if spec.Status >= 400 && spec.Status < 600 {
		return fail(spec.Status, spec.Error)
	}
	res, err := s.barsSeries(spec, time.Now())
	if err != nil {
		log.Printf("[DASHBOARD] %s bars %s: %v", id, widget, err)
		return fail(http.StatusInternalServerError, "bars unavailable")
	}
	data, err := json.Marshal(res)
	if err != nil {
		log.Printf("[DASHBOARD] %s bars %s: %v", id, widget, err)
		return fail(http.StatusInternalServerError, "bars unavailable")
	}
	dashCache.setBars(key, string(data))
	return http.StatusOK, data
}

// inflight merges concurrent loads of one key: the first caller reads, the others wait for it.
type inflight struct {
	mu    sync.Mutex
	calls map[string]*inflightCall
}

type inflightCall struct {
	done   chan struct{}
	status int
	data   []byte
}

var barsFlight = &inflight{calls: map[string]*inflightCall{}}

func (f *inflight) do(key string, load func() (int, []byte)) (int, []byte) {
	f.mu.Lock()
	if call, ok := f.calls[key]; ok {
		f.mu.Unlock()
		<-call.done
		return call.status, call.data
	}
	call := &inflightCall{done: make(chan struct{})}
	f.calls[key] = call
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.calls, key)
		f.mu.Unlock()
		close(call.done)
	}()
	call.status, call.data = load()
	return call.status, call.data
}

// barsSeries aggregates the widget's metrics into its buckets, the last one holding now.
func (s *Server) barsSeries(spec barsSpec, now time.Time) (*barsResult, error) {
	if !metrics.Aggregations[spec.Agg] {
		return nil, fmt.Errorf("unknown agg %q", spec.Agg)
	}
	loc := time.Local
	if spec.Zone != "" {
		l, err := time.LoadLocation(spec.Zone)
		if err != nil {
			return nil, err
		}
		loc = l
	}
	edges, err := metrics.BucketEdges(now, loc, spec.Buckets, spec.Bucket)
	if err != nil {
		return nil, err
	}
	// two buckets earlier: delta's first step can start up to 1.5 buckets before the range
	since := edges[0].Add(-2 * edges[1].Sub(edges[0])).Unix()
	kept := s.metricsCollector.Retention(now)
	samples := func(path string) []metrics.Sample {
		// hours, or as many as keep a year within the cloud's 2000 points
		step := int(max(1, (now.Unix()-since+3600*2000-1)/(3600*2000))) * 3600
		old, upTo, ok := s.cloudSamples(context.Background(), path, time.Unix(since, 0), now, step, barsValue(spec.Agg))
		if !ok {
			return s.metricsCollector.Query(path, since)
		}
		if spec.Agg == "delta" {
			for i := range old {
				old[i].Timestamp += int64(step) - 60 // the reading at the step's end
			}
		}
		if t := time.Unix(old[0].Timestamp, 0); t.Before(kept) {
			kept = t // drawn from the cloud, not "not kept"
		}
		return append(old, s.metricsCollector.Query(path, upTo)...)
	}
	keptDays := s.metricsCollector.RetainDays()
	var vals []*float64
	if spec.PathFn {
		// the function keeps its own samples: no bucket is older than what is kept
		vals = metrics.Aggregate(spec.PathSamples, edges, spec.Agg)
		kept, keptDays = edges[0], int(now.Sub(edges[0]).Hours()/24)+1
	} else {
		vals = metrics.Aggregate(samples(spec.Path), edges, spec.Agg)
	}
	var cmp []*float64
	if spec.CompareFn {
		cmp = metrics.Aggregate(spec.CompareSamples, edges, spec.Agg)
	} else if spec.Compare != "" {
		cmp = metrics.Aggregate(samples(spec.Compare), edges, spec.Agg)
	}
	out := &barsResult{Bucket: spec.Bucket, Agg: spec.Agg, Zone: spec.Zone, Kept: keptDays,
		Buckets: make([]barsBucket, len(vals))}
	for i, v := range vals {
		t := edges[i].In(loc)
		b := barsBucket{T: t.Unix(), Date: t.Format("2006-01-02"), Weekday: int(t.Weekday()), Hour: t.Hour(),
			EndHour: edges[i+1].In(loc).Hour(), V: round6(v), Old: t.Before(kept)}
		if cmp != nil {
			b.C = round6(cmp[i])
		}
		out.Buckets[i] = b
	}
	out.Buckets[len(vals)-1].Partial = true
	return out, nil
}

// barsValue picks from a step the cloud stored the one sample Aggregate gets for it: a counter's
// highest reading at the step's end for delta, the sum of its samples for sum.
func barsValue(agg string) func(p [5]float64, step int) float64 {
	return func(p [5]float64, step int) float64 {
		switch agg {
		case "min":
			return p[2]
		case "max", "delta":
			return p[3]
		case "sum":
			return p[1] * p[4]
		}
		return p[1]
	}
}

// round6 drops the float noise of summed steps (10.40099999999984 -> 10.401); a sum past the
// float range is no bar, as JSON has no Inf.
func round6(v *float64) *float64 {
	if v == nil || math.IsInf(*v, 0) || math.IsNaN(*v) {
		return nil
	}
	r := math.Round(*v*1e6) / 1e6
	return &r
}
