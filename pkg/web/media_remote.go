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
	if !lim.begin(member) {
		lim.refused(member)
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	defer lim.done()
	got, found := s.media.LookupWidth(file, w)
	if !found || !s.remoteMayViewMedia(c, got.Names) {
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
// an hour from each one's first request, and the requests served at once.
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
}

func newMediaLimiter(now func() time.Time) *mediaLimiter {
	return &mediaLimiter{now: now, members: map[string]*mediaCount{}, logged: map[string]time.Time{}}
}

func (m *mediaCount) roll(now time.Time) {
	if now.Sub(m.start) >= mediaWindow {
		*m = mediaCount{start: now}
	}
}

// begin counts a request of member; false when a limit is reached. done follows a true.
func (l *mediaLimiter) begin(member string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.home.roll(now)
	m := l.memberLocked(member, now)
	if m == nil || m.reqs >= mediaMemberRequests || m.bytes >= mediaMemberBytes ||
		l.home.reqs >= mediaHomeRequests || l.home.bytes >= mediaHomeBytes || l.atOnce >= mediaHomeAtOnce {
		return false
	}
	m.reqs++
	l.home.reqs++
	l.atOnce++
	return true
}

func (l *mediaLimiter) done() {
	l.mu.Lock()
	l.atOnce--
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
				if now.Sub(v.start) >= mediaWindow {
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
