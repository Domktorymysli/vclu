package lua

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"time"
	"unicode/utf8"
)

// The phone vclu runs on, through Termux:API (#426). A plugin names an operation; Go picks the
// command and passes its arguments as argv, so nothing from Lua reaches a shell.
const (
	phoneTimeout      = 15 * time.Second
	phoneMaxOutput    = 64 << 10
	phoneMaxInFlight  = 2   // calls of one plugin at a time
	phoneMaxText      = 160 // characters of an SMS (at most 3 billed parts with Polish letters) or of speech
	phoneSMSPerHour   = 10  // SMS of one plugin in any hour
	phoneSMSWindow    = time.Hour
	phoneNotAvailable = "not available: vclu does not run in Termux"
)

var phoneNumber = regexp.MustCompile(`^\+?[0-9]{3,15}$`)

// phoneOps: operation -> permission and command.
var phoneOps = map[string]struct{ perm, cmd string }{
	"battery": {"phone", "termux-battery-status"},
	"speak":   {"phone", "termux-tts-speak"},
	"sms":     {"sms", "termux-sms-send"},
}

// phoneArgs: the argv after the command; "--" ends the scripts' options, so text starting
// with "-" is text.
func phoneArgs(op string, args []string) ([]string, error) {
	text := func(s string) error {
		if !utf8.ValidString(s) || s == "" {
			return fmt.Errorf("empty text")
		}
		if n := utf8.RuneCountInString(s); n > phoneMaxText {
			return fmt.Errorf("text of %d characters, at most %d", n, phoneMaxText)
		}
		return nil
	}
	switch op {
	case "battery":
		return nil, nil
	case "speak":
		if len(args) != 1 {
			return nil, fmt.Errorf("speak takes a text")
		}
		if err := text(args[0]); err != nil {
			return nil, err
		}
		return []string{"--", args[0]}, nil
	case "sms":
		if len(args) != 2 {
			return nil, fmt.Errorf("sms takes a number and a text")
		}
		if !phoneNumber.MatchString(args[0]) {
			return nil, fmt.Errorf("%q is not a phone number (digits, + in front, one number)", args[0])
		}
		if err := text(args[1]); err != nil {
			return nil, err
		}
		return []string{"-n", args[0], "--", args[1]}, nil
	}
	return nil, fmt.Errorf("unknown phone operation %q", op)
}

// runTermux runs a Termux:API command; the termux-api helper waits for the app forever when it
// is missing, so the timeout ends that.
func runTermux(ctx context.Context, name string, args []string) ([]byte, error) {
	if os.Getenv("TERMUX_VERSION") == "" {
		return nil, errors.New(phoneNotAvailable)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s not found: pkg install termux-api, and the Termux:API app", name)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	killGroup(cmd)
	cmd.WaitDelay = time.Second
	var out, stderr bytes.Buffer
	cmd.Stdout = &limitWriter{w: &out, n: phoneMaxOutput}
	cmd.Stderr = &limitWriter{w: &stderr, n: 4 << 10}
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s did not answer in %s: is the Termux:API app installed?", name, phoneTimeout)
	}
	if err != nil {
		if msg := bytes.TrimSpace(stderr.Bytes()); len(msg) > 0 {
			return nil, fmt.Errorf("%s: %s", name, msg)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out.Bytes(), nil
}

type limitWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		l.w.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// smsAllowed records an SMS of the plugin when it is within the hourly limit. Caller holds p.mu.
func (p *PluginIO) smsAllowed(plugin string, now time.Time) bool {
	kept := p.smsSent[plugin][:0]
	for _, at := range p.smsSent[plugin] {
		if now.Sub(at) < phoneSMSWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= phoneSMSPerHour {
		p.smsSent[plugin] = kept
		return false
	}
	p.smsSent[plugin] = append(kept, now)
	return true
}

// Phone runs one operation off the run loop; the answer (the command's output or an error)
// comes as one event of the returned handle.
func (p *PluginIO) Phone(plugin, op string, args []string) (int, error) {
	o, ok := phoneOps[op]
	if !ok {
		return 0, fmt.Errorf("unknown phone operation %q", op)
	}
	argv, err := phoneArgs(op, args)
	if err != nil {
		return 0, err
	}
	h, err := p.add(plugin, "phone", func(g pluginIOGrant) error {
		allowed := g.phone
		if o.perm == "sms" {
			allowed = g.sms
		}
		if err := needs(allowed, plugin, o.perm); err != nil {
			return err
		}
		n := 0
		for _, h := range p.handles {
			if h.plugin == plugin && h.kind == "phone" {
				n++
			}
		}
		if n >= phoneMaxInFlight {
			return fmt.Errorf("%s waits for %d phone calls already", plugin, n)
		}
		if o.perm == "sms" && !p.smsAllowed(plugin, time.Now()) {
			return fmt.Errorf("%s sent %d SMS in the last hour, the most a plugin may", plugin, phoneSMSPerHour)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	p.mu.Lock() // SetGrant reads it
	h.perm = o.perm
	p.mu.Unlock()
	run := p.runPhone
	if run == nil {
		run = runTermux
	}
	go p.pump(h)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), phoneTimeout)
		defer cancel()
		go func() {
			select {
			case <-h.done: // the plugin went away: the command is not waited for
				cancel()
			case <-ctx.Done():
			}
		}()
		out, err := run(ctx, o.cmd, argv)
		e := ioEvent{data: out}
		if err != nil {
			e = ioEvent{err: err.Error()}
		} else if out == nil {
			e.data = []byte{}
		}
		h.q.push2(e, false, true)
	}()
	return h.id, nil
}
