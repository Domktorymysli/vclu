package camera

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A camera with auth "digest" gets its snapshot through the shared Digest helper (#232).
func TestDigestSnapshot(t *testing.T) {
	param := regexp.MustCompile(`(\w+)="?([^",]*)"?`)
	h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := map[string]string{}
		for _, m := range param.FindAllStringSubmatch(strings.TrimPrefix(r.Header.Get("Authorization"), "Digest "), -1) {
			p[m[1]] = m[2]
		}
		want := h(h("admin:cam:secret") + ":n:" + p["nc"] + ":" + p["cnonce"] + ":auth:" + h("GET:"+r.URL.RequestURI()))
		if p["response"] != want {
			w.Header().Set("WWW-Authenticate", `Digest realm="cam", nonce="n", qop="auth"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg"))
	}))
	defer srv.Close()

	m := NewManager()
	m.Register(&Camera{ID: "gate", URL: srv.URL + "/ISAPI/Streaming/channels/101/picture", Auth: "digest", Username: "admin", Password: "secret"})
	m.Register(&Camera{ID: "bad", URL: srv.URL + "/x", Auth: "digest", Username: "admin", Password: "nope"})
	if data, ct, err := m.GetSnapshot("gate"); err != nil || string(data) != "jpeg" || ct != "image/jpeg" {
		t.Errorf("gate: %q %q %v", data, ct, err)
	}
	if _, _, err := m.GetSnapshot("bad"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("wrong password: %v", err)
	}
}

// camServer is a camera answering a snapshot numbered by how often it was asked; block, when
// set, holds every answer until it is closed.
func camServer(t *testing.T, block chan struct{}) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if block != nil {
			<-block
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = fmt.Fprintf(w, "jpeg%d", n)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// A plain snapshot is 3 s old at most, a fresh one 0.5 s (at home) or 1 s (through the cloud);
// every viewer shares the one cache.
func TestSnapshotFreshCache(t *testing.T) {
	srv, hits := camServer(t, nil)
	now := time.Unix(1000, 0)
	m := NewManager()
	m.Now = func() time.Time { return now }
	m.Register(&Camera{ID: "gate", URL: srv.URL})

	get := func(maxAge time.Duration) string {
		t.Helper()
		data, _, err := m.Snapshot("gate", maxAge)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := get(CacheTTL); got != "jpeg1" {
		t.Fatalf("first: %s", got)
	}
	now = now.Add(400 * time.Millisecond)
	if got := get(FreshLAN); got != "jpeg1" {
		t.Errorf("fresh after 0.4 s asked the camera again: %s", got)
	}
	now = now.Add(200 * time.Millisecond)
	if got := get(FreshLAN); got != "jpeg2" {
		t.Errorf("fresh at home after 0.6 s: %s", got)
	}
	now = now.Add(600 * time.Millisecond)
	if got := get(FreshRemote); got != "jpeg2" {
		t.Errorf("fresh through the cloud after 0.6 s: %s", got)
	}
	if got := get(FreshLAN); got != "jpeg3" {
		t.Errorf("another viewer's fresh at home after 0.6 s: %s", got)
	}
	now = now.Add(2 * time.Second)
	if got := get(CacheTTL); got != "jpeg3" {
		t.Errorf("plain after 2 s: %s", got)
	}
	now = now.Add(1500 * time.Millisecond)
	if got := get(CacheTTL); got != "jpeg4" {
		t.Errorf("plain after 3.5 s: %s", got)
	}
	if hits.Load() != 4 {
		t.Errorf("camera asked %d times", hits.Load())
	}
}

// Requests arriving while a snapshot is fetched wait for that fetch: the camera is asked once.
func TestSnapshotOneFetch(t *testing.T) {
	block := make(chan struct{})
	srv, hits := camServer(t, block)
	m := NewManager()
	m.Register(&Camera{ID: "gate", URL: srv.URL})

	const n = 8
	got := make(chan string, n)
	for range n {
		go func() {
			data, _, err := m.Snapshot("gate", FreshLAN)
			if err != nil {
				got <- err.Error()
				return
			}
			got <- string(data)
		}()
	}
	for hits.Load() < 1 || m.waiting("gate") < n-1 {
		runtime.Gosched()
	}
	close(block)
	for range n {
		if s := <-got; s != "jpeg1" {
			t.Errorf("answer %q", s)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("camera asked %d times", hits.Load())
	}
}

// A stream's address carries the stream's credentials, URL-encoded; without a name the first
// stream; an unknown name or a camera without streams has none.
func TestStreamURL(t *testing.T) {
	m := NewManager()
	m.Register(&Camera{ID: "gate", URL: "http://cam/x", Username: "admin", Password: "admin-pass",
		Streams: []Stream{
			{Name: "main", URL: "rtsp://192.168.0.203:554/Streaming/channels/101"},
			{Name: "sub", URL: "rtsp://192.168.0.203:554/cam/realmonitor?channel=1&subtype=1"},
		},
		StreamUsername: "view", StreamPassword: "p@ss:w/rd?"})
	m.Register(&Camera{ID: "open", URL: "http://cam/y", Streams: []Stream{{Name: "main", URL: "rtsp://10.0.0.5/live"}}})
	m.Register(&Camera{ID: "still", URL: "http://cam/z"})

	for _, tc := range []struct{ id, name, want string }{
		{"gate", "", "rtsp://view:p%40ss%3Aw%2Frd%3F@192.168.0.203:554/Streaming/channels/101"},
		{"gate", "main", "rtsp://view:p%40ss%3Aw%2Frd%3F@192.168.0.203:554/Streaming/channels/101"},
		{"gate", "sub", "rtsp://view:p%40ss%3Aw%2Frd%3F@192.168.0.203:554/cam/realmonitor?channel=1&subtype=1"},
		{"open", "", "rtsp://10.0.0.5/live"},
	} {
		got, ok := m.StreamURL(tc.id, tc.name)
		if !ok || got != tc.want {
			t.Errorf("%s %q: %q %v, want %q", tc.id, tc.name, got, ok, tc.want)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := u.User.Password(); tc.id == "gate" && (u.User.Username() != "view" || p != "p@ss:w/rd?") {
			t.Errorf("credentials do not parse back: %v", u.User)
		}
	}
	for _, tc := range []struct{ id, name string }{{"gate", "third"}, {"still", ""}, {"nope", ""}} {
		if got, ok := m.StreamURL(tc.id, tc.name); ok {
			t.Errorf("%s %q: %q", tc.id, tc.name, got)
		}
	}
	if !m.HasStreams("gate") || m.HasStreams("still") || m.HasStreams("nope") {
		t.Error("HasStreams")
	}
}

// Registering a camera logs its id, never its addresses or credentials.
func TestRegisterLogsNoCredentials(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	m := NewManager()
	m.Register(&Camera{ID: "gate", URL: "http://192.168.0.203/pic", Auth: "digest", Username: "admin", Password: "s3cret",
		Streams: []Stream{{Name: "main", URL: "rtsp://192.168.0.203/101"}}, StreamUsername: "view", StreamPassword: "v1ew"})
	_, _ = m.StreamURL("gate", "main")
	for _, s := range []string{"s3cret", "v1ew", "admin", "rtsp://"} {
		if strings.Contains(buf.String(), s) {
			t.Errorf("log has %q: %s", s, buf.String())
		}
	}
	if !strings.Contains(buf.String(), "gate") {
		t.Errorf("log: %s", buf.String())
	}
}

// A snapshot larger than MaxSnapshot is an error, whatever the auth; MaxSnapshot itself passes.
func TestSnapshotSizeCap(t *testing.T) {
	size := MaxSnapshot
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.URL.Path == "/digest" {
			w.Header().Set("WWW-Authenticate", `Digest realm="cam", nonce="n1", qop="auth"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Has("length") {
			w.Header().Set("Content-Length", strconv.Itoa(size))
		}
		_, _ = w.Write(make([]byte, size))
	}))
	t.Cleanup(srv.Close)
	m := NewManager()
	for _, auth := range []string{"", "basic", "digest", "?length"} {
		m.Register(&Camera{ID: "cam", URL: srv.URL + "/" + auth, Auth: auth, Username: "u", Password: "p"})
		size = MaxSnapshot
		if data, _, err := m.Snapshot("cam", 0); err != nil || len(data) != MaxSnapshot {
			t.Errorf("%q at the cap: %d %v", auth, len(data), err)
		}
		size = MaxSnapshot + 1
		if data, _, err := m.Snapshot("cam", 0); err == nil || data != nil {
			t.Errorf("%q over the cap: %d %v", auth, len(data), err)
		}
	}
}

// A snapshot no one asked for in SnapshotIdle leaves the cache: images stay in memory only while
// someone watches.
func TestSnapshotIdleLeavesCache(t *testing.T) {
	srv, _ := camServer(t, nil)
	now := time.Unix(1000, 0)
	m := NewManager()
	m.Now = func() time.Time { return now }
	ids := []string{"a", "b", "c", "d"}
	for _, id := range ids {
		m.Register(&Camera{ID: id, URL: srv.URL})
	}
	for range 5 {
		for _, id := range ids {
			if _, _, err := m.Snapshot(id, CacheTTL); err != nil {
				t.Fatal(err)
			}
		}
		now = now.Add(time.Second)
	}
	if n := m.cached(); n != len(ids) {
		t.Fatalf("cached %d", n)
	}
	// "a" is still watched; the others are not
	now = now.Add(SnapshotIdle - 30*time.Second)
	if _, _, err := m.Snapshot("a", CacheTTL); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	_, _, _ = m.Snapshot("nope", CacheTTL)
	if n := m.cached(); n != 1 {
		t.Errorf("after the others' idle window: cached %d", n)
	}
	now = now.Add(SnapshotIdle)
	_, _, _ = m.Snapshot("nope", CacheTTL)
	if n := m.cached(); n != 0 {
		t.Errorf("after the idle window: cached %d", n)
	}
}

// A cached snapshot is served without copying it: every viewer gets the one image.
func TestSnapshotCachedNoCopy(t *testing.T) {
	big := make([]byte, 500<<10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(big)
	}))
	t.Cleanup(srv.Close)
	m := NewManager()
	m.Register(&Camera{ID: "cam", URL: srv.URL})
	first, _, err := m.Snapshot("cam", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		data, _, _ := m.Snapshot("cam", time.Hour)
		if &data[0] != &first[0] {
			t.Fatal("a copy")
		}
	})
	if allocs != 0 {
		t.Errorf("%v allocations per cached snapshot", allocs)
	}
}

func BenchmarkSnapshotCached(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 500<<10))
	}))
	b.Cleanup(srv.Close)
	m := NewManager()
	m.Register(&Camera{ID: "cam", URL: srv.URL})
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := m.Snapshot("cam", time.Hour); err != nil {
			b.Fatal(err)
		}
	}
}

// A watched camera's snapshot leaves the cache after the idle window with no further request.
func TestSnapshotIdleWithoutRequests(t *testing.T) {
	srv, _ := camServer(t, nil)
	m := NewManager()
	m.idleFor = 50 * time.Millisecond
	m.Register(&Camera{ID: "gate", URL: srv.URL})
	for range 3 {
		if _, _, err := m.Snapshot("gate", 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if m.cached() != 1 {
		t.Fatalf("while watched: cached %d", m.cached())
	}
	deadline := time.Now().Add(2 * time.Second)
	for m.cached() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.cached() != 0 {
		t.Fatalf("after the idle window: cached %d", m.cached())
	}
	m.mu.Lock()
	armed := m.sweeper != nil
	m.mu.Unlock()
	if armed {
		t.Error("the timer is armed with an empty cache")
	}

	// Clear stops it
	if _, _, err := m.Snapshot("gate", 0); err != nil {
		t.Fatal(err)
	}
	m.Clear()
	m.mu.Lock()
	armed = m.sweeper != nil
	m.mu.Unlock()
	if armed {
		t.Error("the timer is armed after Clear")
	}
}

// The timer's sweep keeps a snapshot asked for since and says when it goes idle (the manager's
// clock).
func TestSnapshotSweepNext(t *testing.T) {
	srv, _ := camServer(t, nil)
	now := time.Unix(1000, 0)
	m := NewManager()
	m.Now = func() time.Time { return now }
	m.Register(&Camera{ID: "a", URL: srv.URL})
	m.Register(&Camera{ID: "b", URL: srv.URL})
	_, _, _ = m.Snapshot("a", CacheTTL)
	_, _, _ = m.Snapshot("b", CacheTTL)
	now = now.Add(SnapshotIdle - 10*time.Second)
	_, _, _ = m.Snapshot("b", CacheTTL)
	now = now.Add(10 * time.Second)
	m.mu.Lock()
	next := m.sweepLocked(now)
	n := len(m.cache)
	m.mu.Unlock()
	if n != 1 || next != SnapshotIdle-10*time.Second {
		t.Errorf("cached %d, next in %v", n, next)
	}
	m.Clear()
}
