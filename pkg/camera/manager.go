// Package camera provides a snapshot proxy for IP cameras.
// Cameras are registered from Lua with URL + credentials.
// Go fetches snapshots (with Digest Auth if needed) and serves
// them via /api/camera/:id/snapshot — no credentials exposed to browser.
// A camera's RTSP streams are only named here: the apps on the LAN get their address
// (StreamURL) and play them from the camera itself; video never goes through vCLU.
package camera

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/httpdigest"
)

// Camera holds the config for a single camera.
type Camera struct {
	ID       string
	URL      string
	Auth     string // "digest", "basic", or "" (none)
	Username string
	Password string
	// Streams are the camera's RTSP streams without credentials, in the order the apps
	// offer them (Camera.lua sorts them: main, sub, third, then the rest by name).
	Streams []Stream
	// StreamUsername and StreamPassword go into a stream's address (Camera.lua falls back to
	// Username and Password).
	StreamUsername string
	StreamPassword string
}

// Stream is one RTSP stream of a camera.
type Stream struct {
	Name string
	URL  string
}

// How old a snapshot may be: a plain request, the quick view (fresh=1) at home and through
// the cloud. Every viewer shares the cache, so a camera is asked at most this often.
const (
	CacheTTL    = 3 * time.Second
	FreshLAN    = 500 * time.Millisecond
	FreshRemote = time.Second
)

// MaxSnapshot is the largest snapshot a camera may answer (a 4K JPEG is 1-2 MB).
const MaxSnapshot = 4 << 20

// SnapshotIdle is how long a cached snapshot no one asks for is kept: images stay in memory
// only while someone watches.
const SnapshotIdle = 2 * time.Minute

// CachedSnapshot holds a fetched image with expiry.
type CachedSnapshot struct {
	Data        []byte // shared by every viewer: never modified
	ContentType string
	FetchedAt   time.Time
	ServedAt    time.Time // last asked for (SnapshotIdle)
}

// Manager manages camera registrations and snapshot fetching.
type Manager struct {
	// Now is the clock of the cache (tests set it before use); nil is time.Now.
	Now func() time.Time

	mu      sync.Mutex
	cameras map[string]*Camera
	cache   map[string]*CachedSnapshot
	flights map[string]*flight // a fetch in progress per camera: the others wait for it
	client  *http.Client
	sweeper *time.Timer   // armed while the cache holds a snapshot (sweepLater)
	idleFor time.Duration // SnapshotIdle when 0 (tests shorten it)
}

// flight is one fetch of a camera's snapshot that every request arriving meanwhile shares.
type flight struct {
	done    chan struct{}
	waiters int // requests waiting for it (tests)
	snap    *CachedSnapshot
	err     error
}

// NewManager creates a new camera manager.
func NewManager() *Manager {
	return &Manager{
		cameras: make(map[string]*Camera),
		cache:   make(map[string]*CachedSnapshot),
		flights: make(map[string]*flight),
		client: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
				MaxIdleConnsPerHost: 2,
				IdleConnTimeout:     30 * time.Second,
			},
		},
	}
}

// Register adds or updates a camera.
func (m *Manager) Register(cam *Camera) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cameras[cam.ID] = cam
	delete(m.cache, cam.ID) // invalidate cache
	// never the URLs or credentials: a stream's address is the camera's
	auth := cam.Auth
	if auth == "" {
		auth = "no"
	}
	log.Printf("[CAMERA] registered: %s (%s auth, %d streams)", cam.ID, auth, len(cam.Streams))
}

// Unregister removes a camera.
func (m *Manager) Unregister(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cameras, id)
	delete(m.cache, id)
}

// Clear removes all cameras (called on Lua reload).
func (m *Manager) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cameras = make(map[string]*Camera)
	m.cache = make(map[string]*CachedSnapshot)
	m.flights = make(map[string]*flight)
	if m.sweeper != nil {
		m.sweeper.Stop()
		m.sweeper = nil
	}
}

// List returns all registered camera IDs.
func (m *Manager) List() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.cameras))
	for id := range m.cameras {
		ids = append(ids, id)
	}
	return ids
}

// GetSnapshot returns the cached or freshly fetched snapshot for a camera.
func (m *Manager) GetSnapshot(id string) ([]byte, string, error) {
	return m.Snapshot(id, CacheTTL)
}

// Snapshot returns the camera's snapshot, fetched again when the cached one is maxAge old.
// Requests arriving while it is fetched wait for that fetch: the camera is asked once.
func (m *Manager) Snapshot(id string, maxAge time.Duration) ([]byte, string, error) {
	m.mu.Lock()
	now := m.now()
	m.sweepLocked(now)
	cam, ok := m.cameras[id]
	if !ok {
		m.mu.Unlock()
		return nil, "", fmt.Errorf("camera not found: %s", id)
	}
	if c, ok := m.cache[id]; ok && now.Sub(c.FetchedAt) < maxAge {
		c.ServedAt = now
		m.mu.Unlock()
		return c.Data, c.ContentType, nil
	}
	if f, ok := m.flights[id]; ok {
		f.waiters++
		m.mu.Unlock()
		<-f.done
		if f.err != nil {
			return nil, "", f.err
		}
		return f.snap.Data, f.snap.ContentType, nil
	}
	f := &flight{done: make(chan struct{})}
	m.flights[id] = f
	m.mu.Unlock()

	var data []byte
	var contentType string
	err := fmt.Errorf("camera %s: fetch did not finish", id)
	// released even if the fetch panics: waiters and later requests must never hang on it
	defer func() {
		m.mu.Lock()
		if m.flights[id] == f {
			delete(m.flights, id)
		}
		if err == nil {
			at := m.now()
			f.snap = &CachedSnapshot{Data: data, ContentType: contentType, FetchedAt: at, ServedAt: at}
			if m.cameras[id] == cam { // not re-registered or cleared meanwhile
				m.cache[id] = f.snap
				m.sweepLater()
			}
		}
		f.err = err
		m.mu.Unlock()
		close(f.done)
	}()
	data, contentType, err = m.fetchSnapshot(cam)
	err = withoutURL(err)
	return data, contentType, err
}

func (m *Manager) idle() time.Duration {
	if m.idleFor > 0 {
		return m.idleFor
	}
	return SnapshotIdle
}

// sweepLocked drops the snapshots no one asked for in idle(); it returns how soon the next
// one goes idle (0: the cache is empty). m.mu held.
func (m *Manager) sweepLocked(now time.Time) time.Duration {
	var next time.Duration
	for id, c := range m.cache {
		left := m.idle() - now.Sub(c.ServedAt)
		if left <= 0 {
			delete(m.cache, id)
		} else if next == 0 || left < next {
			next = left
		}
	}
	return next
}

// sweepLater arms the timer that drops idle snapshots when no request comes; it runs only
// while the cache holds one. m.mu held.
func (m *Manager) sweepLater() {
	if m.sweeper == nil {
		m.sweeper = time.AfterFunc(m.idle(), m.sweep)
	}
}

func (m *Manager) sweep() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweeper = nil
	if next := m.sweepLocked(m.now()); next > 0 {
		m.sweeper = time.AfterFunc(next, m.sweep)
	}
}

// cached is how many snapshots the cache holds (tests).
func (m *Manager) cached() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cache)
}

// waiting is how many requests wait for the camera's fetch in progress (tests).
func (m *Manager) waiting(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if f, ok := m.flights[id]; ok {
		return f.waiters
	}
	return -1
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// HasStreams is whether the camera is registered with at least one stream.
func (m *Manager) HasStreams(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	cam, ok := m.cameras[id]
	return ok && len(cam.Streams) > 0
}

// StreamURL is the address of the camera's stream name ("" for the first one) with its
// credentials, false when the camera has no such stream. It carries the camera's password:
// only the apps' LAN listener hands it out, and it is never logged.
func (m *Manager) StreamURL(id, name string) (string, bool) {
	m.mu.Lock()
	cam, ok := m.cameras[id]
	m.mu.Unlock()
	if !ok || len(cam.Streams) == 0 {
		return "", false
	}
	for _, st := range cam.Streams {
		if name != "" && st.Name != name {
			continue
		}
		u, err := url.Parse(st.URL)
		if err != nil {
			return "", false
		}
		switch {
		case cam.StreamUsername == "" && cam.StreamPassword == "":
			u.User = nil
		case cam.StreamPassword == "":
			u.User = url.User(cam.StreamUsername)
		default:
			u.User = url.UserPassword(cam.StreamUsername, cam.StreamPassword)
		}
		return u.String(), true
	}
	return "", false
}

// fetchSnapshot fetches a snapshot from the camera, handling auth.
func (m *Manager) fetchSnapshot(cam *Camera) ([]byte, string, error) {
	switch cam.Auth {
	case "digest":
		return m.fetchDigest(cam)
	case "basic":
		return m.fetchBasic(cam)
	default:
		return m.fetchSimple(cam.URL)
	}
}

func (m *Manager) fetchSimple(url string) ([]byte, string, error) {
	resp, err := m.client.Get(url)
	if err != nil {
		return nil, "", fmt.Errorf("fetch failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	return readSnapshot(resp)
}

func (m *Manager) fetchBasic(cam *Camera) ([]byte, string, error) {
	req, err := http.NewRequest("GET", cam.URL, nil)
	if err != nil {
		return nil, "", err
	}
	req.SetBasicAuth(cam.Username, cam.Password)

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	return readSnapshot(resp)
}

func (m *Manager) fetchDigest(cam *Camera) ([]byte, string, error) {
	req, err := http.NewRequest("GET", cam.URL, nil)
	if err != nil {
		return nil, "", err
	}

	resp, err := httpdigest.Do(m.client, req, cam.Username, cam.Password)
	if err != nil {
		return nil, "", fmt.Errorf("digest auth request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("digest auth HTTP %d", resp.StatusCode)
	}

	return readSnapshot(resp)
}

// readSnapshot reads the answer's image, MaxSnapshot at most, in one allocation when the
// camera gives its length.
func readSnapshot(resp *http.Response) ([]byte, string, error) {
	var buf bytes.Buffer
	if n := resp.ContentLength; n > 0 && n <= MaxSnapshot {
		buf.Grow(int(n) + bytes.MinRead) // ReadFrom wants MinRead free for its last read
	}
	_, err := buf.ReadFrom(io.LimitReader(resp.Body, MaxSnapshot+1))
	if err != nil {
		return nil, "", fmt.Errorf("read body: %w", err)
	}
	data := buf.Bytes()
	if len(data) > MaxSnapshot {
		return nil, "", fmt.Errorf("snapshot larger than %d MB", MaxSnapshot>>20)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// withoutURL drops the camera's URL from a fetch error (*url.Error): it may carry credentials.
func withoutURL(err error) error {
	var ue *url.Error
	if err == nil || !errors.As(err, &ue) {
		return err
	}
	msg := ue.Op + ": " + ue.Err.Error()
	if outer := err.Error(); outer != ue.Error() {
		if p, ok := strings.CutSuffix(outer, ue.Error()); ok {
			msg = p + msg
		}
	}
	return errors.New(msg)
}
