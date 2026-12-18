package metrics

import (
	"context"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/stats"
)

func latest(c *Collector, path string) (float64, bool) {
	s := c.Query(path, 0)
	if len(s) == 0 {
		return 0, false
	}
	return s[len(s)-1].Value, true
}

// Nothing is written while the bridge is off; while it runs the counters go as per-minute deltas.
func TestSampleMatter(t *testing.T) {
	c := NewCollector(t.TempDir())
	prev := c.sampleMatter(stats.MatterSnapshot{Commands: 4, Failures: 1}, nil)
	for _, m := range c.List() {
		t.Errorf("written while off: %+v", m)
	}
	prev = c.sampleMatter(stats.MatterSnapshot{Running: true, Devices: 6, Fabrics: 2, Sessions: 3, Commands: 9, Failures: 2}, prev)
	want := map[string]float64{MetricMatterDevices: 6, MetricMatterFabrics: 2, MetricMatterSessions: 3,
		MetricMatterCommands: 5, MetricMatterFailures: 1}
	for p, v := range want {
		if got, ok := latest(c, p); !ok || got != v {
			t.Errorf("%s = %v (%v), want %v", p, got, ok, v)
		}
	}
	c.sampleMatter(stats.MatterSnapshot{Commands: 12, Failures: 3}, prev) // stopped again
	if n := len(c.Query(MetricMatterCommands, 0)); n != 1 {
		t.Errorf("%d samples of commands, written while stopped", n)
	}
	if due := c.DueMetrics(); len(due) != 0 {
		t.Errorf("due %v: Go writes these itself", due)
	}
}

// The first sample at start counts no commands from before it.
func TestRunMatter_FirstSample(t *testing.T) {
	c := NewCollector(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.RunMatter(ctx, func() stats.MatterSnapshot {
			return stats.MatterSnapshot{Running: true, Devices: 1, Commands: 40, Failures: 7}
		})
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(c.Query(MetricMatterCommands, 0)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if v, ok := latest(c, MetricMatterCommands); !ok || v != 0 {
		t.Errorf("commands at start %v %v", v, ok)
	}
	if v, ok := latest(c, MetricMatterDevices); !ok || v != 1 {
		t.Errorf("devices %v %v", v, ok)
	}
}
