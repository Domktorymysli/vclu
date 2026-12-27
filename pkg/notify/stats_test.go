package notify

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const tg = "@vclu/telegram:rodzina"

// Counters per sender over the last day and 7 days: sent with the time of the last, failed per
// channel, limited, muted and dropped; older buckets go, and so does a sender with nothing left.
func TestStats_Counts(t *testing.T) {
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	s.Count("dom", EventSent, "", "")
	s.Count("dom", EventFailed, "push", "no cloud")
	s.Count("dom", EventFailed, tg, "down")
	s.Count("dom", EventFailed, tg, "down")
	s.Count("plugin:@jan/pralka", EventLimited, "", "")
	s.Count("plugin:@jan/pralka", EventMuted, "", "")
	s.Count("plugin:@jan/pralka", EventDropped, "", "")
	s.Count("dom", "other", "", "")        // not an event
	s.Count("x:y", EventSent, "", "")      // not a sender
	s.Count("dom", EventFailed, "Bad", "") // not a channel
	at = at.Add(30 * time.Hour)            // the first day is over
	s.Count("dom", EventSent, "", "")
	v := s.View()
	d := v["dom"]
	if d.Sent != (Count{Day: 1, Week: 2}) || !d.Last.Equal(at) || d.Failed["push"] != (Count{Week: 1}) ||
		d.Failed[tg] != (Count{Week: 2}) || len(v) != 2 {
		t.Errorf("dom %+v, all %+v", d, v)
	}
	if p := v["plugin:@jan/pralka"]; p.Limited != (Count{Week: 1}) || p.Muted != (Count{Week: 1}) || p.Dropped != (Count{Week: 1}) || p.Sent != (Count{}) {
		t.Errorf("plugin %+v", p)
	}
	at = at.Add(7*24*time.Hour - 29*time.Hour) // the first hour is out of the week
	if d := s.View()["dom"]; d.Sent != (Count{Week: 1}) || d.Failed != nil {
		t.Errorf("after a week %+v", d)
	}
	if _, ok := s.View()["plugin:@jan/pralka"]; ok {
		t.Error("a sender with nothing in the week is still listed")
	}
}

// Channels: deliveries and failures over a day and a week, the last error one line of at most
// 200 characters; a channel's test (no sender) counts for the channel only.
func TestStats_Channels(t *testing.T) {
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	s.Count("alarm", EventDelivered, tg, "")
	s.Count("alarm", EventFailed, tg, "api\ndown "+strings.Repeat("x", 300))
	s.Count("", EventDelivered, "email", "")
	s.Count("", EventSent, "", "") // a test is no sender's
	at = at.Add(time.Hour)
	c := s.Channels()
	if c[tg].Sent.Day != 1 || c[tg].Failed.Day != 1 || len([]rune(c[tg].LastError)) != maxErrorText ||
		strings.Contains(c[tg].LastError, "\n") || c[tg].LastErrorAt.IsZero() || c["email"].Sent.Week != 1 {
		t.Errorf("channels %+v", c)
	}
	if v := s.View(); len(v) != 1 || v["alarm"].Failed[tg].Day != 1 || v["alarm"].Sent.Day != 0 {
		t.Errorf("senders %+v", v)
	}
	at = at.Add(8 * 24 * time.Hour)
	if c := s.Channels(); c[tg].Sent.Week != 0 || c[tg].LastError == "" {
		t.Errorf("a week later the last error stays: %+v", c)
	}
}

// A fixed number of senders and of channels per bucket: the sender heard from longest ago goes.
func TestStats_Bounded(t *testing.T) {
	at := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	for i := range maxStatSenders + 10 {
		at = at.Add(time.Second)
		s.Count(fmt.Sprintf("t%d", i), EventSent, "", "")
	}
	v := s.View()
	if _, ok := v["t0"]; len(v) != maxStatSenders || ok {
		t.Errorf("%d senders, the oldest kept: %v", len(v), ok)
	}
	for i := range maxStatChannels + 5 {
		s.Count("dom", EventFailed, fmt.Sprintf("@jan/x:c%d", i), "x")
	}
	if f := s.View()["dom"].Failed; len(f) != maxStatChannels+1 || f["other"].Day != 5 {
		t.Errorf("channels %d, other %+v", len(f), f["other"])
	}
	if c := s.Channels(); len(c) != maxStatChannels {
		t.Errorf("%d channels kept", len(c))
	}
}

// A clock set back (an RPi's clock before NTP) keeps the buckets to a week, in order.
func TestStats_ClockBack(t *testing.T) {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	s := newStats(func() time.Time { return at })
	s.Count("dom", EventSent, "", "")
	at = time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	for range 2 * statHours {
		at = at.Add(time.Hour)
		s.Count("dom", EventSent, "", "")
	}
	if n := len(s.bySender["dom"].buckets); n > statHours {
		t.Errorf("%d buckets", n)
	}
	if d := s.View()["dom"]; d.Sent != (Count{Day: 24, Week: statHours}) {
		t.Errorf("dom %+v", d)
	}
}
