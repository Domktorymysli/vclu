package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/history"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

// Creating and switching an automation leaves a trace in the house history, with who did it.
func TestAutomationEventsInHistory(t *testing.T) {
	cfg := history.DefaultConfig()
	cfg.Dir = t.TempDir()
	hist := history.New(cfg, nil)
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "created", Actor: "user:tytus"})
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "enabled", Actor: "agent:bot1"})

	got := hist.Query(history.Query{Path: "automations/ganek"})
	if len(got) != 2 {
		t.Fatalf("entries %+v", got)
	}
	byValue := map[any]history.Entry{}
	for _, e := range got {
		byValue[e.Value] = e
	}
	if e := byValue["created"]; e.Actor != "user:tytus" || e.Origin != "web" {
		t.Errorf("created: %+v", e)
	}
	if e := byValue["on"]; e.Old != "off" || e.Actor != "agent:bot1" || e.Origin != "mcp" {
		t.Errorf("enabled: %+v", e)
	}
}

// Switching off reads on -> off; a pause of all of them goes under automations; the app's
// people are remote, vclu itself system; without history nothing is recorded.
func TestAutomationEventsOrigins(t *testing.T) {
	recordAutomationEvent(nil, automation.Event{ID: "ganek", Action: "created", Actor: "user:tytus"})
	cfg := history.DefaultConfig()
	cfg.Dir = t.TempDir()
	hist := history.New(cfg, nil)
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "disabled", Actor: "cloud:7"})
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "deleted", Actor: "vclu"})
	recordAutomationEvent(hist, automation.Event{ID: "ganek", Action: "ran", Actor: "cloud:12"})
	recordAutomationEvent(hist, automation.Event{Action: "paused", Actor: "vclu"})
	recordAutomationEvent(hist, automation.Event{Action: "resumed", Actor: "user:tytus"})

	byValue := map[any]history.Entry{}
	for _, e := range hist.Query(history.Query{Path: "automations/ganek"}) {
		byValue[e.Value] = e
	}
	if e := byValue["off"]; e.Old != "on" || e.Origin != "remote" {
		t.Errorf("disabled: %+v", e)
	}
	if e := byValue["ran"]; e.Actor != "cloud:12" || e.Origin != "remote" { // by a phrase someone said
		t.Errorf("ran: %+v", e)
	}
	if e := byValue["deleted"]; e.Old != "-" || e.Origin != "system" {
		t.Errorf("deleted: %+v", e)
	}
	all := map[any]history.Entry{}
	for _, e := range hist.Query(history.Query{Path: "automations"}) {
		all[e.Value] = e
	}
	if e := all["paused"]; e.Old != "running" || e.Origin != "system" {
		t.Errorf("paused: %+v", e)
	}
	if e := all["running"]; e.Old != "paused" || e.Origin != "web" {
		t.Errorf("resumed: %+v", e)
	}
}

func writeAutomationsConfig(t *testing.T, dir string, a *config.VCLUAutomationsConfig) {
	t.Helper()
	raw, _ := json.Marshal(config.VCLUConfig{Automations: a})
	if err := os.WriteFile(filepath.Join(dir, ".vclu.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func startTestAutomations(t *testing.T, dir string) *automation.Engine {
	t.Helper()
	le := lua.NewLuaEngine()
	t.Cleanup(le.Close)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	return startAutomations(dir, le, nil, nil, nil, stop)
}

// Switched off in the configuration (also the older disabled), the engine runs empty, so the
// panel can switch it on.
func TestStartAutomationsDisabled(t *testing.T) {
	off := false
	for _, c := range []*config.VCLUAutomationsConfig{{Disabled: true}, {Enabled: &off}} {
		dir := t.TempDir()
		writeAutomationsConfig(t, dir, c)
		e := startTestAutomations(t, dir)
		if e == nil || e.On() {
			t.Fatalf("%+v: %v", c, e)
		}
	}
}

// A config that never said is decided on the first start: on where automations are kept.
func TestStartAutomationsDecides(t *testing.T) {
	dir := t.TempDir()
	writeAutomationsConfig(t, dir, &config.VCLUAutomationsConfig{})
	if e := startTestAutomations(t, dir); e == nil || e.On() {
		t.Fatal("a new install started on")
	}
	kept := t.TempDir()
	writeAutomationsConfig(t, kept, &config.VCLUAutomationsConfig{})
	if err := os.MkdirAll(filepath.Join(kept, "automations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "automations", "ganek.lua"), []byte("--"), 0o644); err != nil {
		t.Fatal(err)
	}
	if e := startTestAutomations(t, kept); e == nil || !e.On() || !config.AutomationsAppOn(kept) {
		t.Fatal("an upgrade turned them off")
	}
}

// Automations without a folder of their own do not start.
func TestStartAutomationsNoFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "automations"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if e := startTestAutomations(t, dir); e != nil {
		t.Fatal("started without a folder")
	}
}

// The configured location gives the sun times; without it at("sunset") is refused.
func TestStartAutomationsLocation(t *testing.T) {
	sunset := automation.Spec{ID: "zachod", Code: `at("sunset", function() end)`}
	dir := t.TempDir()
	e := startTestAutomations(t, dir)
	if e == nil {
		t.Fatal("not started")
	}
	if sim, err := e.Put(sunset, "user:test", false, true, nil); err != nil || !strings.Contains(sim.Error, "location") {
		t.Fatalf("without a location: %v %+v", err, sim)
	}

	dir = t.TempDir()
	lat, lon := 52.1, 20.6
	writeAutomationsConfig(t, dir, &config.VCLUAutomationsConfig{Latitude: &lat, Longitude: &lon})
	e = startTestAutomations(t, dir)
	if e == nil {
		t.Fatal("not started")
	}
	if sim, err := e.Put(sunset, "user:test", false, true, nil); err != nil || sim.Error != "" {
		t.Fatalf("with a location: %v %+v", err, sim)
	}
}

// A members list and a forgotten pairing go on to the next handler, also without automations.
func TestAutomationAccessHandlers(t *testing.T) {
	var got []string
	none := func() *automation.Engine { return nil }
	automationMembers(func(ms proto.Members) { got = append(got, "members") }, none)(proto.Members{})
	automationForgotten(func() { got = append(got, "forgotten") }, none)()
	automationMembers(nil, none)(proto.Members{})
	automationForgotten(nil, none)()
	if strings.Join(got, ",") != "members,forgotten" {
		t.Fatalf("%v", got)
	}

	e := startTestAutomations(t, t.TempDir())
	running := func() *automation.Engine { return e }
	automationMembers(func(proto.Members) { got = append(got, "members") }, running)(proto.Members{})
	automationForgotten(func() { got = append(got, "forgotten") }, running)()
	automationMembers(nil, running)(proto.Members{})
	if len(got) != 4 {
		t.Fatalf("%v", got)
	}
}
