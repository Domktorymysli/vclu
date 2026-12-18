package lua

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// fakeTermux records the commands a plugin's phone calls run and answers them.
type fakeTermux struct {
	mu    sync.Mutex
	calls [][]string
}

func (f *fakeTermux) run(_ context.Context, name string, args []string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string{name}, args...))
	f.mu.Unlock()
	if name == "termux-battery-status" {
		return []byte(`{"health":"GOOD","percentage":87,"plugged":"UNPLUGGED","status":"DISCHARGING","temperature":26.7}`), nil
	}
	return nil, nil
}

func (f *fakeTermux) list() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string{}, f.calls...)
}

// Without phone or sms a plugin gets a permission error, in Lua and in Go.
func TestPluginPhoneRefusedWithoutPermission(t *testing.T) {
	engine := sandboxEngine(t, "@t/none", `{api = 2, lan = true}`)
	for _, call := range []string{`p:phone():battery()`, `p:phone():speak("x")`, `p:phone():sms("123456", "x")`} {
		_, e := runPlugin(t, engine, "@t/none", `local p = Plugin:new("n") `+call)
		if !strings.Contains(e, "needs") {
			t.Errorf("%s: %s", call, e)
		}
	}
	// phone does not give sms
	engine = sandboxEngine(t, "@t/phone", `{api = 2, phone = true}`)
	if _, e := runPlugin(t, engine, "@t/phone", `local p = Plugin:new("n") p:phone():sms("123456", "x")`); !strings.Contains(e, `"sms"`) {
		t.Errorf("sms with phone only: %s", e)
	}
	io := NewPluginIO()
	io.SetGrant("@t/p", pluginIOGrant{phone: true})
	if _, err := io.Phone("@t/p", "sms", []string{"123456", "x"}); err == nil {
		t.Error("Go: sms without sms")
	}
	if _, err := io.Phone("@t/none", "battery", nil); err == nil {
		t.Error("Go: battery without phone")
	}
}

// The calls reach Termux:API with their arguments as argv and the answers reach the callbacks.
func TestPluginPhoneCalls(t *testing.T) {
	engine := sandboxEngine(t, "@t/phone", `{api = 2, phone = true, sms = true}`)
	fake := &fakeTermux{}
	engine.PluginIO().runPhone = fake.run
	engine.StartTimers()
	defer engine.StopTimers()
	if _, e := runPlugin(t, engine, "@t/phone", `
		local p = Plugin:new("phone")
		local ph = p:phone()
		ph:battery(function(b, err)
			p.battery = tostring(b and b.percentage) .. "|" .. tostring(b and b.charging) .. "|" ..
				tostring(b and b.temperature) .. "|" .. tostring(err)
			ph:speak("-n 1; rm -rf $HOME", function(ok, err)
				p.spoke = tostring(ok) .. "|" .. tostring(err)
				ph:sms("+48600100200", "Brak prądu `+"`"+`id`+"`"+` \"x\"", function(ok, err) p.sent = tostring(ok) .. "|" .. tostring(err) end)
			end)
		end)
		ph:sms("600 100 200", "x", function(ok, err) p.badNumber = tostring(err) end)
	`); e != "nil" {
		t.Fatal(e)
	}
	waitPlugin(t, engine, `tostring(Plugin._lookup("@t/phone").sent)`, "true|nil")
	waitPlugin(t, engine, `tostring(Plugin._lookup("@t/phone").battery)`, "87|false|26.7|nil")
	waitPlugin(t, engine, `tostring(Plugin._lookup("@t/phone").spoke)`, "true|nil")
	waitPlugin(t, engine, `tostring(Plugin._lookup("@t/phone").badNumber):match("not a phone number") ~= nil`, "true")
	want := [][]string{
		{"termux-battery-status"},
		{"termux-tts-speak", "--", "-n 1; rm -rf $HOME"},
		{"termux-sms-send", "-n", "+48600100200", "--", "Brak prądu `id` \"x\""},
	}
	if got := fake.list(); !reflect.DeepEqual(got, want) {
		t.Errorf("commands:\n%q\nwant\n%q", got, want)
	}
	for deadline := time.Now().Add(2 * time.Second); openHandles(engine.PluginIO()) != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d handles left after the calls", openHandles(engine.PluginIO()))
		}
	}
}

// The hourly SMS limit holds per plugin; another plugin has its own.
func TestPluginPhoneSMSLimit(t *testing.T) {
	io := NewPluginIO()
	io.runPhone = (&fakeTermux{}).run
	// answers are taken at once, so a finished call closes as on a run loop
	io.deliver = func(string, func(*lua.LState) (string, error)) (string, error) { return "", nil }
	io.SetGrant("@t/a", pluginIOGrant{sms: true})
	io.SetGrant("@t/b", pluginIOGrant{sms: true})
	sent := 0
	for i := 0; i < phoneSMSPerHour+3; i++ {
		if _, err := io.Phone("@t/a", "sms", []string{"123456", fmt.Sprint(i)}); err == nil {
			sent++
		} else if !strings.Contains(err.Error(), "in the last hour") && !strings.Contains(err.Error(), "waits for") {
			t.Fatalf("sms %d: %v", i, err)
		}
		// let the call finish, so the in-flight cap does not count instead of the hourly one
		for deadline := time.Now().Add(time.Second); openHandles(io) > 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		}
	}
	if sent != phoneSMSPerHour {
		t.Errorf("%d SMS sent, want %d", sent, phoneSMSPerHour)
	}
	if _, err := io.Phone("@t/b", "sms", []string{"123456", "x"}); err != nil {
		t.Errorf("another plugin: %v", err)
	}
	io.mu.Lock()
	io.smsSent["@t/a"][0] = time.Now().Add(-phoneSMSWindow - time.Second)
	io.mu.Unlock()
	if _, err := io.Phone("@t/a", "sms", []string{"123456", "x"}); err != nil {
		t.Errorf("after an hour: %v", err)
	}
}

// What a plugin passes is checked before anything runs.
func TestPhoneArgs(t *testing.T) {
	long := strings.Repeat("ą", phoneMaxText+1)
	for _, c := range []struct {
		op   string
		args []string
	}{
		{"sms", []string{"123,456", "x"}}, {"sms", []string{"-n", "x"}}, {"sms", []string{"123456", ""}},
		{"sms", []string{"123456", long}}, {"sms", []string{"123456"}}, {"speak", nil}, {"speak", []string{long}},
		{"shell", []string{"id"}},
	} {
		if _, err := phoneArgs(c.op, c.args); err == nil {
			t.Errorf("%s %q: not refused", c.op, c.args)
		}
	}
	if got, err := phoneArgs("speak", []string{strings.Repeat("ą", phoneMaxText)}); err != nil || len(got) != 2 {
		t.Errorf("text at the limit: %v", err)
	}
}

// Outside Termux a call answers at once, and a missing command says what to install.
func TestRunTermux(t *testing.T) {
	t.Setenv("TERMUX_VERSION", "")
	if _, err := runTermux(context.Background(), "termux-battery-status", nil); err == nil || err.Error() != phoneNotAvailable {
		t.Errorf("outside Termux: %v", err)
	}
	t.Setenv("TERMUX_VERSION", "0.118.3")
	t.Setenv("PATH", t.TempDir())
	if _, err := runTermux(context.Background(), "termux-battery-status", nil); err == nil || !strings.Contains(err.Error(), "pkg install termux-api") {
		t.Errorf("missing command: %v", err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]' \"$a\"; done\n"
	if err := os.WriteFile(filepath.Join(dir, "termux-tts-speak"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	out, err := runTermux(context.Background(), "termux-tts-speak", []string{"--", "a b; $(id)"})
	if err != nil || string(out) != "[--][a b; $(id)]" {
		t.Errorf("argv: %q %v", out, err)
	}
}

// The grant changing while a call starts is no data race (go test -race).
func TestPluginPhoneGrantChangeDuringCall(t *testing.T) {
	io := NewPluginIO()
	io.runPhone = (&fakeTermux{}).run
	io.deliver = func(string, func(*lua.LState) (string, error)) (string, error) { return "", nil }
	io.SetGrant("@t/p", pluginIOGrant{phone: true})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				io.SetGrant("@t/p", pluginIOGrant{phone: true})
			}
		}
	}()
	for i := 0; i < 200; i++ {
		io.Phone("@t/p", "battery", nil)
	}
	close(stop)
	wg.Wait()
}
