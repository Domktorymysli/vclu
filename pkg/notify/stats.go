package notify

import (
	"slices"
	"sync"
	"time"
)

// Counters of Notify's notifications per topic, for the Powiadomienia page: kept in memory only
// (a restart starts them again), in hourly buckets of the last 7 days.

// Events Notify.lua counts (__go_notify_count).
const (
	EventSent    = "sent"    // at least one channel took it
	EventFailed  = "failed"  // one channel's delivery did not go (after its retry)
	EventLimited = "limited" // over the sender's limit
	EventMuted   = "muted"   // its topic is muted
)

const (
	maxStatTopics   = 100
	maxStatChannels = 16 // per bucket; more are counted as "other"
	statHours       = 7 * 24
)

// Count is a counter over the last day and the last 7 days.
type Count struct {
	Day  int `json:"day"`
	Week int `json:"week"`
}

// TopicCounts is what the page shows for one topic.
type TopicCounts struct {
	Sent    Count            `json:"sent"`
	Last    time.Time        `json:"last,omitzero"`    // the last one sent
	Failed  map[string]Count `json:"failed,omitempty"` // per channel ("push", "<plugin id>:<name>")
	Limited Count            `json:"limited"`
	Muted   Count            `json:"muted"`
}

type statBucket struct {
	hour                 int64
	sent, limited, muted int
	failed               map[string]int
}

type topicStats struct {
	buckets []statBucket // oldest first, at most statHours
	last    time.Time    // the last one sent
	seen    time.Time    // the last event: the oldest is dropped when the table is full
}

// Stats counts events per topic; a fixed number of topics, buckets older than 7 days dropped.
type Stats struct {
	mu     sync.Mutex
	now    func() time.Time
	since  time.Time
	topics map[string]*topicStats
}

func newStats(now func() time.Time) *Stats {
	return &Stats{now: now, since: now(), topics: map[string]*topicStats{}}
}

// Since is when counting started (the start of vclu).
func (s *Stats) Since() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.since
}

// Count adds one event of topic; channel names the channel of a failure.
func (s *Stats) Count(topic, event, channel string) {
	if !validTopic(topic) {
		return
	}
	switch event {
	case EventSent, EventFailed, EventLimited, EventMuted:
	default:
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	ts := s.topics[topic]
	if ts == nil {
		if len(s.topics) >= maxStatTopics {
			s.dropOldestLocked()
		}
		ts = &topicStats{}
		s.topics[topic] = ts
	}
	ts.seen = t
	hour := t.Unix() / 3600
	ts.prune(hour)
	if n := len(ts.buckets); n == 0 || ts.buckets[n-1].hour != hour {
		ts.buckets = append(ts.buckets, statBucket{hour: hour})
	}
	b := &ts.buckets[len(ts.buckets)-1]
	switch event {
	case EventSent:
		b.sent++
		ts.last = t
	case EventLimited:
		b.limited++
	case EventMuted:
		b.muted++
	case EventFailed:
		if channel == "" || len(channel) > 200 {
			channel = "other"
		}
		if b.failed == nil {
			b.failed = map[string]int{}
		}
		if _, ok := b.failed[channel]; !ok && len(b.failed) >= maxStatChannels {
			channel = "other"
		}
		b.failed[channel]++
	}
}

func (s *Stats) dropOldestLocked() {
	var oldest string
	var at time.Time
	for k, ts := range s.topics {
		if oldest == "" || ts.seen.Before(at) {
			oldest, at = k, ts.seen
		}
	}
	delete(s.topics, oldest)
}

// prune drops the buckets older than 7 days before hour, and those after it (a clock set back).
func (ts *topicStats) prune(hour int64) {
	ts.buckets = slices.DeleteFunc(ts.buckets, func(b statBucket) bool { return b.hour <= hour-statHours || b.hour > hour })
}

// View is the counters of every topic with something in the last 7 days.
func (s *Stats) View() map[string]TopicCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	hour := s.now().Unix() / 3600
	out := map[string]TopicCounts{}
	for k, ts := range s.topics {
		ts.prune(hour)
		if len(ts.buckets) == 0 {
			delete(s.topics, k)
			continue
		}
		var c TopicCounts
		c.Last = ts.last
		for _, b := range ts.buckets {
			day := b.hour > hour-24
			add := func(n *Count, v int) {
				n.Week += v
				if day {
					n.Day += v
				}
			}
			add(&c.Sent, b.sent)
			add(&c.Limited, b.limited)
			add(&c.Muted, b.muted)
			for ch, v := range b.failed {
				if c.Failed == nil {
					c.Failed = map[string]Count{}
				}
				n := c.Failed[ch]
				add(&n, v)
				c.Failed[ch] = n
			}
		}
		out[k] = c
	}
	return out
}
