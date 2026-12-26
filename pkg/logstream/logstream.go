package logstream

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// LogEntry represents a single log entry
type LogEntry struct {
	ID      int64     `json:"id"`
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`  // info, warning, error
	Source  string    `json:"source"` // MQTT, HomeKit, BROADCAST, etc.
	Message string    `json:"message"`
	// TagLevel is the line's level tag ([ERROR] -> "error"), "" without one; Level guesses by words
	TagLevel string `json:"tag_level,omitempty"`
}

// LogStream captures logs and broadcasts to SSE clients
type LogStream struct {
	buffer    []LogEntry
	bufferMax int
	bufferIdx int
	count     int // actual number of entries in buffer
	nextID    int64
	mu        sync.RWMutex

	original   io.Writer
	minLevel   atomic.Int32 // lines below it are not written to original
	debugUntil atomic.Int64 // unix nano: debug lines are kept until then (KeepDebug)
	now        func() time.Time

	clients   map[chan LogEntry]struct{}
	clientsMu sync.RWMutex

	sources   map[string]struct{}
	sourcesMu sync.RWMutex

	written *countingWriter // wraps original: counts only what reaches it

	hooksMu sync.Mutex
	hooks   atomic.Pointer[[]*hook] // copied on change, read without a lock
}

// Levels for SetLevel; the ring buffer keeps info and above, debug only at level debug or
// while KeepDebug asked for it.
const (
	LevelDebug int32 = iota
	LevelInfo
	LevelWarn
	LevelError
)

// ParseLevel turns debug, info, warn (warning) or error into a level; "" is info.
func ParseLevel(s string) (int32, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return LevelDebug, nil
	case "", "info":
		return LevelInfo, nil
	case "warn", "warning":
		return LevelWarn, nil
	case "error":
		return LevelError, nil
	}
	return LevelInfo, fmt.Errorf("unknown log level %q, use debug, info, warn or error", s)
}

// SetLevel sets the lowest level written to the original writer; an unknown one sets info.
func (ls *LogStream) SetLevel(s string) error {
	lvl, err := ParseLevel(s)
	ls.minLevel.Store(lvl)
	return err
}

// DebugWindow is how long KeepDebug keeps debug lines.
const DebugWindow = 15 * time.Minute

// KeepDebug keeps debug lines in the buffer for DebugWindow from now; on tells whether they
// were kept already (an earlier window or level debug).
func (ls *LogStream) KeepDebug() (until time.Time, on bool) {
	now := ls.now()
	until = now.Add(DebugWindow)
	// one Swap: of two calls at once only one sees no window before it
	old := ls.debugUntil.Swap(until.UnixNano())
	return until, ls.DebugAlways() || now.UnixNano() < old
}

// StopDebug ends the window KeepDebug started.
func (ls *LogStream) StopDebug() { ls.debugUntil.Store(0) }

// DebugUntil is the end of the window KeepDebug started, zero when none is open.
func (ls *LogStream) DebugUntil() time.Time {
	u := ls.debugUntil.Load()
	if u == 0 || ls.now().UnixNano() >= u {
		return time.Time{}
	}
	return time.Unix(0, u)
}

// Remaining is the time left of the window KeepDebug started, 0 when none is open.
func (ls *LogStream) Remaining() time.Duration {
	if u := ls.DebugUntil(); !u.IsZero() {
		return u.Sub(ls.now())
	}
	return 0
}

// DebugAlways tells whether level debug keeps every debug line anyway.
func (ls *LogStream) DebugAlways() bool { return ls.minLevel.Load() == LevelDebug }

func (ls *LogStream) debugKept() bool {
	return ls.DebugAlways() || ls.now().UnixNano() < ls.debugUntil.Load()
}

// levelTagRegex finds the first [TAG] after the timestamp and the optional file:line of log.Lshortfile.
var levelTagRegex = regexp.MustCompile(`^(?:\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}\s+)?(?:\S+\.go:\d+:\s+)?\[([^\]]+)\]`)

// tagLevel is the line's level tag, -1 without one.
func tagLevel(line string) int32 {
	if m := levelTagRegex.FindStringSubmatch(line); m != nil {
		switch strings.ToUpper(m[1]) {
		case "DEBUG":
			return LevelDebug
		case "INFO":
			return LevelInfo
		case "WARN", "WARNING":
			return LevelWarn
		case "ERROR":
			return LevelError
		}
	}
	return -1
}

var tagLevelNames = map[int32]string{LevelDebug: "debug", LevelInfo: "info", LevelWarn: "warning", LevelError: "error"}

// lineLevel is the level of a line for stdout: its level tag, else what parseLine found.
func lineLevel(line string, entry LogEntry) int32 {
	if l := tagLevel(line); l >= 0 {
		return l
	}
	// A recovered panic ("[RUNTIME] panic in work item ...") says neither error nor failed.
	if entry.Level == "error" || strings.Contains(strings.ToLower(line), "panic") {
		return LevelError
	}
	if entry.Level == "warning" {
		return LevelWarn
	}
	return LevelInfo
}

// Regex to parse log lines and extract source
var sourceRegex = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} \[([^\]]+)\]`)
var timestampRegex = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}\s*`)

// NewLogStream creates a new log stream
func NewLogStream(original io.Writer, bufferSize int) *LogStream {
	written := &countingWriter{w: original, now: time.Now}
	ls := &LogStream{
		buffer:    make([]LogEntry, bufferSize),
		bufferMax: bufferSize,
		bufferIdx: 0,
		count:     0,
		nextID:    1,
		original:  written,
		written:   written,
		clients:   make(map[chan LogEntry]struct{}),
		sources:   make(map[string]struct{}),
		now:       time.Now,
	}
	ls.minLevel.Store(LevelInfo)
	return ls
}

// Write implements io.Writer - captures log output
func (ls *LogStream) Write(p []byte) (n int, err error) {
	line := strings.TrimSpace(string(p))
	if line == "" {
		return ls.original.Write(p)
	}

	tag := tagLevel(line)
	// a debug line nobody asked for is dropped before it is parsed
	if tag == LevelDebug && !ls.debugKept() {
		return len(p), nil
	}
	entry := ls.parseLine(line)
	entry.TagLevel = tagLevelNames[tag]
	n, err = len(p), nil
	if lineLevel(line, entry) >= ls.minLevel.Load() {
		n, err = ls.original.Write(p)
	}

	// Add to ring buffer
	ls.mu.Lock()
	entry.ID = ls.nextID
	ls.nextID++
	ls.buffer[ls.bufferIdx] = entry
	ls.bufferIdx = (ls.bufferIdx + 1) % ls.bufferMax
	if ls.count < ls.bufferMax {
		ls.count++
	}
	ls.mu.Unlock()

	// Track source
	if entry.Source != "" {
		ls.sourcesMu.Lock()
		ls.sources[entry.Source] = struct{}{}
		ls.sourcesMu.Unlock()
	}

	// Broadcast to SSE clients (non-blocking)
	ls.clientsMu.RLock()
	for ch := range ls.clients {
		select {
		case ch <- entry:
		default:
			// Channel full, skip this client
		}
	}
	ls.clientsMu.RUnlock()

	if hs := ls.hooks.Load(); hs != nil {
		for _, h := range *hs {
			h.fn(entry)
		}
	}
	return n, err
}

type hook struct{ fn func(LogEntry) }

// AddHook calls fn with every entry kept, on the goroutine that logged it and under the log
// package's lock: fn must not log or block. The func returned stops it.
func (ls *LogStream) AddHook(fn func(LogEntry)) func() {
	h := &hook{fn}
	ls.setHooks(func(hs []*hook) []*hook { return append(hs, h) })
	return func() {
		ls.setHooks(func(hs []*hook) []*hook {
			out := hs[:0]
			for _, x := range hs {
				if x != h {
					out = append(out, x)
				}
			}
			return out
		})
	}
}

func (ls *LogStream) setHooks(change func([]*hook) []*hook) {
	ls.hooksMu.Lock()
	defer ls.hooksMu.Unlock()
	var hs []*hook
	if old := ls.hooks.Load(); old != nil {
		hs = append(hs, *old...)
	}
	hs = change(hs)
	ls.hooks.Store(&hs)
}

// parseLine parses a log line into a LogEntry
func (ls *LogStream) parseLine(line string) LogEntry {
	entry := LogEntry{
		Time:    time.Now(),
		Level:   "info",
		Message: line,
	}

	// Try to extract source from [SOURCE] prefix
	matches := sourceRegex.FindStringSubmatch(line)
	if len(matches) > 1 {
		entry.Source = matches[1]
		// Remove timestamp and source from message
		entry.Message = sourceRegex.ReplaceAllString(line, "")
		entry.Message = strings.TrimSpace(entry.Message)
	} else {
		// Remove just the timestamp
		entry.Message = timestampRegex.ReplaceAllString(line, "")
		entry.Message = strings.TrimSpace(entry.Message)
	}

	// Determine level heuristically
	lineLower := strings.ToLower(line)
	if strings.Contains(lineLower, "error") || strings.Contains(lineLower, "failed") ||
		strings.Contains(lineLower, "fatal") {
		entry.Level = "error"
	} else if strings.Contains(lineLower, "warning") || strings.Contains(lineLower, "warn") {
		entry.Level = "warning"
	}

	return entry
}

// GetHistory returns buffered log entries (oldest first)
func (ls *LogStream) GetHistory() []LogEntry {
	ls.mu.RLock()
	defer ls.mu.RUnlock()

	if ls.count == 0 {
		return nil
	}

	result := make([]LogEntry, ls.count)

	if ls.count < ls.bufferMax {
		// Buffer not full yet, entries start at 0
		copy(result, ls.buffer[:ls.count])
	} else {
		// Buffer is full, wrap around
		// Oldest entries start at bufferIdx
		firstPart := ls.buffer[ls.bufferIdx:]
		secondPart := ls.buffer[:ls.bufferIdx]
		copy(result, firstPart)
		copy(result[len(firstPart):], secondPart)
	}

	return result
}

// Subscribe returns a channel for receiving new logs
func (ls *LogStream) Subscribe() chan LogEntry {
	ch := make(chan LogEntry, 100) // Buffer to prevent blocking

	ls.clientsMu.Lock()
	ls.clients[ch] = struct{}{}
	ls.clientsMu.Unlock()

	return ch
}

// Unsubscribe removes a client channel
func (ls *LogStream) Unsubscribe(ch chan LogEntry) {
	ls.clientsMu.Lock()
	delete(ls.clients, ch)
	ls.clientsMu.Unlock()
	close(ch)
}

// GetSources returns list of unique sources seen
func (ls *LogStream) GetSources() []string {
	ls.sourcesMu.RLock()
	defer ls.sourcesMu.RUnlock()

	result := make([]string, 0, len(ls.sources))
	for source := range ls.sources {
		result = append(result, source)
	}
	return result
}

// ClientCount returns the number of connected SSE clients
func (ls *LogStream) ClientCount() int {
	ls.clientsMu.RLock()
	defer ls.clientsMu.RUnlock()
	return len(ls.clients)
}

// EntryCount returns the number of entries in the buffer
func (ls *LogStream) EntryCount() int {
	ls.mu.RLock()
	defer ls.mu.RUnlock()
	return ls.count
}
