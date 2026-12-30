package notify

import (
	"regexp"
	"strings"

	"github.com/Domktorymysli/vclu/pkg/logstream"
)

// logDenied are sources whose errors reach the bell another way, or come from it.
var logDenied = map[string]bool{"AUTH": true, "NOTIFY": true, "LUA": true}

var (
	goFileRe   = regexp.MustCompile(`^\S+\.go:\d+:\s+`)
	levelTagRe = regexp.MustCompile(`^\[(?i:error)\]\s*`)
	sourceRe   = regexp.MustCompile(`^\[([^\]]+)\]\s*`)
	digitsRe   = regexp.MustCompile(`CLU\d+|\d+`)
)

// FromLog is the entry for a log line tagged [ERROR]; false for any other line.
func FromLog(le logstream.LogEntry) (Entry, bool) {
	if le.TagLevel != LevelError {
		return Entry{}, false
	}
	msg := goFileRe.ReplaceAllString(strings.TrimSpace(le.Message), "")
	msg = levelTagRe.ReplaceAllString(msg, "")
	source := ""
	if m := sourceRe.FindStringSubmatch(msg); m != nil {
		source = m[1]
		msg = strings.TrimSpace(msg[len(m[0]):])
	} else if !strings.EqualFold(le.Source, "error") {
		source = le.Source
	}
	if logDenied[strings.ToUpper(source)] || msg == "" {
		return Entry{}, false
	}
	text, params := MsgLog, map[string]string{"source": source}
	if source == "" {
		text, params = MsgLogPlain, nil
	}
	return Entry{
		Kind:   KindEvent,
		Source: SourceLog,
		Level:  LevelError,
		Key:    "log:" + source + ":" + clip(withoutNumbers(msg)),
		Msg:    text,
		Params: params,
		Detail: msg,
		Link:   "/debug",
	}, true
}

// withoutNumbers makes one text of lines that differ in numbers only; a CLU's serial stays, so
// two CLUs are two entries.
func withoutNumbers(msg string) string {
	return digitsRe.ReplaceAllStringFunc(msg, func(m string) string {
		if strings.HasPrefix(m, "CLU") {
			return m
		}
		return "#"
	})
}

// LogHook is a logstream subscriber adding tagged errors to n. Log entries never reach Lua
// (ToLua false) and a handler's own errors are [NOTIFY], so a handler cannot feed itself.
func LogHook(n Notifier) func(logstream.LogEntry) {
	return func(le logstream.LogEntry) {
		if e, ok := FromLog(le); ok {
			n.Add(e)
		}
	}
}
