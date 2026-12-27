package notify

import (
	"slices"
	"sync"
	"time"
	"unicode"
)

// Counters of Notify's notifications per sender and per channel, for the Powiadomienia page:
// kept in memory only (a restart starts them again), in hourly buckets of the last 7 days.

// Events Notify.lua counts (__go_notify_count).
const (
	EventSent      = "sent"      // at least one channel took it
	EventDelivered = "delivered" // one channel delivered it
	EventFailed    = "failed"    // one channel's delivery did not go (after its retry)
	EventLimited   = "limited"   // over the sender's limit
	EventMuted     = "muted"     // its sender is muted
	EventDropped   = "dropped"   // its route has no channel for it (empty, or high only)
)

const (
	maxStatSenders  = 100
	maxStatChannels = 32 // per sender's bucket and channels kept; more are counted as "other"
	maxErrorText    = 200
	statHours       = 7 * 24
)

// Count is a counter over the last day and the last 7 days.
type Count struct {
	Day  int `json:"day"`
	Week int `json:"week"`
}

// SenderCounts is what the page shows for one sender.
type SenderCounts struct {
	Sent    Count            `json:"sent"`
	Last    time.Time        `json:"last,omitzero"`    // the last one sent
	Failed  map[string]Count `json:"failed,omitempty"` // per channel
	Limited Count            `json:"limited"`
	Muted   Count            `json:"muted"`
	Dropped Count            `json:"dropped"`
}

// ChannelCounts is what the page shows for one channel: deliveries, failures and the last error.
type ChannelCounts struct {
	Sent        Count     `json:"sent"`
	Failed      Count     `json:"failed"`
	LastSent    time.Time `json:"lastSent,omitzero"`
	LastError   string    `json:"lastError,omitempty"`
	LastErrorAt time.Time `json:"lastErrorAt,omitzero"`
}

type statBucket struct {
	hour                          int64
	sent, limited, muted, dropped int
	failed                        map[string]int
}

type senderStats struct {
	buckets []statBucket // oldest first, at most statHours
	last    time.Time    // the last one sent
	seen    time.Time    // the last event: the oldest is dropped when the table is full
}

type channelBucket struct {
	hour         int64
	sent, failed int
}

type channelStats struct {
	buckets           []channelBucket
	lastSent, lastErr time.Time
	err               string
	seen              time.Time
}

// Stats counts events per sender and per channel; a fixed number of each, buckets older than
// 7 days dropped.
type Stats struct {
	mu        sync.Mutex
	now       func() time.Time
	since     time.Time
	bySender  map[string]*senderStats
	byChannel map[string]*channelStats
}

func newStats(now func() time.Time) *Stats {
	return &Stats{now: now, since: now(), bySender: map[string]*senderStats{}, byChannel: map[string]*channelStats{}}
}

// Since is when counting started (the start of vclu).
func (s *Stats) Since() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.since
}

// Count adds one event of sender ("" for a channel's test: the channel's counters only);
// channel and why name a delivery's channel and a failure's reason.
func (s *Stats) Count(sender, event, channel, why string) {
	switch event {
	case EventSent, EventLimited, EventMuted, EventDropped:
		if !ValidSender(sender) {
			return
		}
	case EventDelivered, EventFailed:
		if sender != "" && !ValidSender(sender) || !ValidChannel(channel) {
			return
		}
	default:
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	hour := t.Unix() / 3600
	if event == EventDelivered || event == EventFailed {
		s.countChannelLocked(t, hour, event, channel, why)
		if event == EventDelivered || sender == "" {
			return
		}
	}
	ss := s.bySender[sender]
	if ss == nil {
		if len(s.bySender) >= maxStatSenders {
			dropOldest(s.bySender, func(v *senderStats) time.Time { return v.seen })
		}
		ss = &senderStats{}
		s.bySender[sender] = ss
	}
	ss.seen = t
	ss.prune(hour)
	if n := len(ss.buckets); n == 0 || ss.buckets[n-1].hour != hour {
		ss.buckets = append(ss.buckets, statBucket{hour: hour})
	}
	b := &ss.buckets[len(ss.buckets)-1]
	switch event {
	case EventSent:
		b.sent++
		ss.last = t
	case EventLimited:
		b.limited++
	case EventMuted:
		b.muted++
	case EventDropped:
		b.dropped++
	case EventFailed:
		if b.failed == nil {
			b.failed = map[string]int{}
		}
		if _, ok := b.failed[channel]; !ok && len(b.failed) >= maxStatChannels {
			channel = "other"
		}
		b.failed[channel]++
	}
}

func (s *Stats) countChannelLocked(t time.Time, hour int64, event, channel, why string) {
	cs := s.byChannel[channel]
	if cs == nil {
		if len(s.byChannel) >= maxStatChannels {
			dropOldest(s.byChannel, func(v *channelStats) time.Time { return v.seen })
		}
		cs = &channelStats{}
		s.byChannel[channel] = cs
	}
	cs.seen = t
	cs.buckets = slices.DeleteFunc(cs.buckets, func(b channelBucket) bool { return b.hour <= hour-statHours || b.hour > hour })
	if n := len(cs.buckets); n == 0 || cs.buckets[n-1].hour != hour {
		cs.buckets = append(cs.buckets, channelBucket{hour: hour})
	}
	b := &cs.buckets[len(cs.buckets)-1]
	if event == EventDelivered {
		b.sent++
		cs.lastSent = t
		return
	}
	b.failed++
	cs.lastErr, cs.err = t, errorText(why)
}

// errorText: a channel's reason, one line of at most maxErrorText characters.
func errorText(why string) string {
	out := make([]rune, 0, min(len(why), maxErrorText))
	for _, r := range why {
		if len(out) >= maxErrorText {
			break
		}
		if unicode.IsControl(r) || r == '�' {
			r = ' '
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return "failed"
	}
	return string(out)
}

func dropOldest[T any](m map[string]T, seen func(T) time.Time) {
	var oldest string
	var at time.Time
	for k, v := range m {
		if oldest == "" || seen(v).Before(at) {
			oldest, at = k, seen(v)
		}
	}
	delete(m, oldest)
}

// prune drops the buckets older than 7 days before hour, and those after it (a clock set back).
func (ss *senderStats) prune(hour int64) {
	ss.buckets = slices.DeleteFunc(ss.buckets, func(b statBucket) bool { return b.hour <= hour-statHours || b.hour > hour })
}

// senders is the senders counted, for the page's list.
func (s *Stats) senders() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.bySender))
	for k := range s.bySender {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// View is the counters of every sender with something in the last 7 days.
func (s *Stats) View() map[string]SenderCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	hour := s.now().Unix() / 3600
	out := map[string]SenderCounts{}
	for k, ss := range s.bySender {
		ss.prune(hour)
		if len(ss.buckets) == 0 {
			delete(s.bySender, k)
			continue
		}
		var c SenderCounts
		c.Last = ss.last
		for _, b := range ss.buckets {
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
			add(&c.Dropped, b.dropped)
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

// Channels is the counters of every channel with something in the last 7 days.
func (s *Stats) Channels() map[string]ChannelCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	hour := s.now().Unix() / 3600
	out := map[string]ChannelCounts{}
	for k, cs := range s.byChannel {
		cs.buckets = slices.DeleteFunc(cs.buckets, func(b channelBucket) bool { return b.hour <= hour-statHours || b.hour > hour })
		if len(cs.buckets) == 0 && cs.err == "" {
			delete(s.byChannel, k)
			continue
		}
		c := ChannelCounts{LastSent: cs.lastSent, LastError: cs.err, LastErrorAt: cs.lastErr}
		for _, b := range cs.buckets {
			c.Sent.Week += b.sent
			c.Failed.Week += b.failed
			if b.hour > hour-24 {
				c.Sent.Day += b.sent
				c.Failed.Day += b.failed
			}
		}
		out[k] = c
	}
	return out
}
