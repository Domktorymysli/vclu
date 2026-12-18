package metrics

import (
	"context"
	"time"

	"github.com/Domktorymysli/vclu/pkg/stats"
)

// Matter bridge metrics for dashboards, written every minute while the bridge runs.
const (
	MetricMatterDevices  = "matter:devices"
	MetricMatterFabrics  = "matter:fabrics"
	MetricMatterSessions = "matter:sessions"
	MetricMatterCommands = "matter:commands" // in the last minute
	MetricMatterFailures = "matter:failures" // in the last minute
	matterInterval       = time.Minute
)

// RunMatter samples the bridge every minute until ctx ends; nothing is written while it is off.
func (c *Collector) RunMatter(ctx context.Context, status func() stats.MatterSnapshot) {
	t := time.NewTicker(matterInterval)
	defer t.Stop()
	var last *stats.MatterSnapshot
	for {
		st := status()
		last = c.sampleMatter(st, last)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// sampleMatter writes one sample of st; the commands and failures since prev (none on the first).
func (c *Collector) sampleMatter(st stats.MatterSnapshot, prev *stats.MatterSnapshot) *stats.MatterSnapshot {
	if prev == nil {
		prev = &st
	}
	if st.Running {
		every := int(matterInterval / time.Second)
		for _, p := range []string{MetricMatterDevices, MetricMatterFabrics, MetricMatterSessions, MetricMatterCommands, MetricMatterFailures} {
			c.RegisterGo(p, "", every)
		}
		c.Ingest([]CollectResult{
			{Path: MetricMatterDevices, Value: float64(st.Devices)},
			{Path: MetricMatterFabrics, Value: float64(st.Fabrics)},
			{Path: MetricMatterSessions, Value: float64(st.Sessions)},
			{Path: MetricMatterCommands, Value: float64(max(0, st.Commands-prev.Commands))},
			{Path: MetricMatterFailures, Value: float64(max(0, st.Failures-prev.Failures))},
		})
	}
	return &st
}
