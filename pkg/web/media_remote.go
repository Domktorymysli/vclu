package web

import (
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/media"
	"github.com/gin-gonic/gin"
)

// Remote /media/ (#441): through the tunnel and on the LAN listener a picture goes only to a
// viewer a remote dashboard names it for, within limits per member and per home.

// The limits are in the code: nothing a module or plugin sets raises them.
const (
	mediaMemberRequests = 60
	mediaMemberBytes    = 30 << 20
	mediaHomeRequests   = 300
	mediaHomeBytes      = 150 << 20
	mediaHomeAtOnce     = 4
	mediaMemberAtOnce   = 2
	mediaSlotWait       = 2 * time.Second  // a request waits this long for a free slot
	mediaWriteFor       = 30 * time.Second // to send one picture
	mediaWindow         = time.Hour
	mediaMembersMax     = 4096 // members counted at once
)

// handleRemoteMediaFile serves /media/<hash>.<ext>[?w=<width>] to a remote viewer. A picture
// not allowed and one that does not exist get the same 404.
func (s *Server) handleRemoteMediaFile(c *gin.Context) {
	w, ok := mediaWidth(c.Request.URL.RawQuery)
	if !ok {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	file := c.Param("file")
	if s.media == nil || !media.ValidFile(file) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	lim, member := s.remoteMediaLimits(), limitKey(c)
	ok, busy := lim.begin(member)
	for wait := time.Now().Add(mediaSlotWait); !ok && busy && time.Now().Before(wait) && c.Request.Context().Err() == nil; {
		time.Sleep(50 * time.Millisecond)
		ok, busy = lim.begin(member)
	}
	if !ok {
		if !busy {
			lim.refused(member)
		}
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	defer lim.done(member)
	got, found := s.media.LookupRemote(file, w)
	// a picture not stored is checked like one not allowed: the same answer after the same work
	if !s.remoteMayViewMedia(c, got.Names) || !found {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	f, fi, err := s.media.Open(got.Path)
	if err != nil {
		log.Printf("[MEDIA] %s: %v", file, err)
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	if fi.Size() > media.MaxServed {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if c.Request.Method == http.MethodGet && !lim.take(member, fi.Size()) {
		lim.refused(member)
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	h := c.Writer.Header()
	h.Set("Content-Type", got.Type)
	h.Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	h.Set("X-Content-Type-Options", "nosniff")
	if got.Pending {
		h.Set("Cache-Control", "private, max-age=300") // the original until its copy is made
	} else {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	// a reader that stops does not keep the slot
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(mediaWriteFor))
	c.Status(http.StatusOK)
	if c.Request.Method == http.MethodGet {
		_, _ = io.Copy(c.Writer, f)
	}
}

// mediaWidth reads the query: none (the original) or exactly w=<one of media.Widths>.
func mediaWidth(raw string) (int, bool) {
	if raw == "" {
		return 0, true
	}
	for _, w := range media.Widths {
		if raw == "w="+strconv.Itoa(w) {
			return w, true
		}
	}
	return 0, false
}

// remoteMayViewMedia says whether a remote dashboard this viewer may open names one of names.
func (s *Server) remoteMayViewMedia(c *gin.Context, names []string) bool {
	uses, _ := s.cachedRemoteMediaUses(false)
	if s.mediaUsedFor(c, names, uses) {
		return true
	}
	uses, asked := s.cachedRemoteMediaUses(true)
	return asked && s.mediaUsedFor(c, names, uses)
}

func (s *Server) remoteMediaLimits() *mediaLimiter {
	s.mediaLimitsOnce.Do(func() {
		if s.mediaLimits == nil {
			s.mediaLimits = newMediaLimiter(time.Now)
		}
	})
	return s.mediaLimits
}

// mediaLimiter counts remote /media/ requests and bytes per member and per home in windows of
// an hour from each one's first request (fixed windows: up to twice a limit across a boundary),
// and the requests served at once.
type mediaLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	home    mediaCount
	members map[string]*mediaCount
	atOnce  int
	logged  map[string]time.Time // when a member's refusal was last logged
}

type mediaCount struct {
	start time.Time
	reqs  int
	bytes int64
	busy  int // served now (members only)
}

func newMediaLimiter(now func() time.Time) *mediaLimiter {
	return &mediaLimiter{now: now, members: map[string]*mediaCount{}, logged: map[string]time.Time{}}
}

func (m *mediaCount) roll(now time.Time) {
	if now.Sub(m.start) >= mediaWindow {
		*m = mediaCount{start: now, busy: m.busy}
	}
}

// begin counts a request of member; ok false when a limit is reached, busy when only the
// requests at once are (a slot may free soon). done follows an ok.
func (l *mediaLimiter) begin(member string) (ok, busy bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.home.roll(now)
	m := l.memberLocked(member, now)
	if m == nil || m.reqs >= mediaMemberRequests || m.bytes >= mediaMemberBytes ||
		l.home.reqs >= mediaHomeRequests || l.home.bytes >= mediaHomeBytes {
		return false, false
	}
	if l.atOnce >= mediaHomeAtOnce || m.busy >= mediaMemberAtOnce {
		return false, true
	}
	m.reqs++
	m.busy++
	l.home.reqs++
	l.atOnce++
	return true, false
}

func (l *mediaLimiter) done(member string) {
	l.mu.Lock()
	l.atOnce--
	if m, ok := l.members[member]; ok {
		m.busy--
	}
	l.mu.Unlock()
}

// take counts n bytes about to go to member; false when they would pass a limit.
func (l *mediaLimiter) take(member string, n int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.home.roll(now)
	m := l.memberLocked(member, now)
	if m == nil || m.bytes+n > mediaMemberBytes || l.home.bytes+n > mediaHomeBytes {
		return false
	}
	m.bytes += n
	l.home.bytes += n
	return true
}

// memberLocked is member's count in its window; nil when too many members are counted.
func (l *mediaLimiter) memberLocked(member string, now time.Time) *mediaCount {
	m, ok := l.members[member]
	if !ok {
		if len(l.members) >= mediaMembersMax {
			for k, v := range l.members {
				if now.Sub(v.start) >= mediaWindow && v.busy == 0 {
					delete(l.members, k)
				}
			}
			if len(l.members) >= mediaMembersMax {
				return nil
			}
		}
		m = &mediaCount{start: now}
		l.members[member] = m
	}
	m.roll(now)
	return m
}

// refused logs a refusal once an hour per member.
func (l *mediaLimiter) refused(member string) {
	l.mu.Lock()
	now := l.now()
	last, ok := l.logged[member]
	if ok && now.Sub(last) < mediaWindow {
		l.mu.Unlock()
		return
	}
	if len(l.logged) >= mediaMembersMax {
		for k, v := range l.logged {
			if now.Sub(v) >= mediaWindow {
				delete(l.logged, k)
			}
		}
		if len(l.logged) >= mediaMembersMax {
			l.mu.Unlock()
			return
		}
	}
	l.logged[member] = now
	l.mu.Unlock()
	log.Printf("[MEDIA] %s: over the hourly limit of pictures for the apps (%d requests, %d MB a member; %d, %d MB, %d at once a home)",
		member, mediaMemberRequests, mediaMemberBytes>>20, mediaHomeRequests, mediaHomeBytes>>20, mediaHomeAtOnce)
}
