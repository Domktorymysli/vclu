package notify

import (
	"fmt"
	"testing"
	"time"
)

// Counters per topic over the last day and 7 days: sent with the time of the last, failed per
// channel, limited and muted; older buckets go, and so does a topic with nothing left.
func TestStats_Counts(t *testing.T) {
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	s.Count("dom", EventSent, "")
	s.Count("dom", EventFailed, "push")
	s.Count("dom", EventFailed, tg)
	s.Count("dom", EventFailed, tg)
	s.Count("plugin:@jan/pralka", EventLimited, "")
	s.Count("plugin:@jan/pralka", EventMuted, "")
	s.Count("dom", "delivered", "") // not an event
	s.Count("x:y", EventSent, "")   // not a topic
	at = at.Add(30 * time.Hour)     // the first day is over
	s.Count("dom", EventSent, "")
	v := s.View()
	d := v["dom"]
	if d.Sent != (Count{Day: 1, Week: 2}) || !d.Last.Equal(at) || d.Failed["push"] != (Count{Week: 1}) ||
		d.Failed[tg] != (Count{Week: 2}) || len(v) != 2 {
		t.Errorf("dom %+v, all %+v", d, v)
	}
	if p := v["plugin:@jan/pralka"]; p.Limited != (Count{Week: 1}) || p.Muted != (Count{Week: 1}) || p.Sent != (Count{}) {
		t.Errorf("plugin %+v", p)
	}
	at = at.Add(7*24*time.Hour - 29*time.Hour) // the first hour is out of the week
	if d := s.View()["dom"]; d.Sent != (Count{Week: 1}) || d.Failed != nil {
		t.Errorf("after a week %+v", d)
	}
	if _, ok := s.View()["plugin:@jan/pralka"]; ok {
		t.Error("a topic with nothing in the week is still listed")
	}
}

// A fixed number of topics and of channels per bucket: the topic heard from longest ago goes.
func TestStats_Bounded(t *testing.T) {
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	for i := range maxStatTopics + 10 {
		at = at.Add(time.Second)
		s.Count(fmt.Sprintf("t%d", i), EventSent, "")
	}
	v := s.View()
	if _, ok := v["t0"]; len(v) != maxStatTopics || ok {
		t.Errorf("%d topics, the oldest kept: %v", len(v), ok)
	}
	for i := range maxStatChannels + 5 {
		s.Count("dom", EventFailed, fmt.Sprintf("@jan/x:c%d", i))
	}
	if f := s.View()["dom"].Failed; len(f) != maxStatChannels+1 || f["other"].Day != 5 {
		t.Errorf("channels %d, other %+v", len(f), f["other"])
	}
}

// A clock set back (an RPi's clock before NTP) keeps the buckets to a week, in order.
func TestStats_ClockBack(t *testing.T) {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	s.Count("dom", EventSent, "")
	at = time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	for range 2 * statHours {
		at = at.Add(time.Hour)
		s.Count("dom", EventSent, "")
	}
	if n := len(s.topics["dom"].buckets); n > statHours {
		t.Errorf("%d buckets", n)
	}
	if d := s.View()["dom"]; d.Sent != (Count{Day: 24, Week: statHours}) {
		t.Errorf("dom %+v", d)
	}
}
