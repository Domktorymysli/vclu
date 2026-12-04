package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A config that never said is decided once: on, with the app, when automations/ holds any (an
// upgrade stops nothing), off otherwise; disabled from an older config is off.
func TestDecideAutomations(t *testing.T) {
	write := func(dir, raw string) {
		if err := os.WriteFile(filepath.Join(dir, ".vclu.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fresh := t.TempDir()
	write(fresh, `{}`)
	if on, err := DecideAutomations(fresh); on || err != nil {
		t.Fatalf("new install: %v %v", on, err)
	}
	// written: an automation added later does not turn it on
	os.MkdirAll(filepath.Join(fresh, "automations"), 0o755)
	os.WriteFile(filepath.Join(fresh, "automations", "ganek.lua"), []byte("--"), 0o600)
	if on, _ := DecideAutomations(fresh); on {
		t.Fatal("decided again")
	}

	upgraded := t.TempDir()
	write(upgraded, `{"automations":{"latitude":52.1,"longitude":20.7}}`)
	os.MkdirAll(filepath.Join(upgraded, "automations"), 0o755)
	os.WriteFile(filepath.Join(upgraded, "automations", "ganek.lua"), []byte("--"), 0o600)
	if on, _ := DecideAutomations(upgraded); !on || !AutomationsAppOn(upgraded) {
		t.Fatal("an upgrade with automations turned them off")
	}
	if mc, _ := ReadMasterConfig(upgraded); mc.Automations.Latitude == nil {
		t.Fatal("the location was lost")
	}

	old := t.TempDir()
	write(old, `{"automations":{"disabled":true}}`)
	os.MkdirAll(filepath.Join(old, "automations"), 0o755)
	os.WriteFile(filepath.Join(old, "automations", "ganek.lua"), []byte("--"), 0o600)
	if on, _ := DecideAutomations(old); on {
		t.Fatal("disabled turned on")
	}

	none := t.TempDir()
	if on, _ := DecideAutomations(none); on {
		t.Fatal("on without a config")
	}
	if _, err := os.Stat(filepath.Join(none, ".vclu.json")); err == nil {
		t.Fatal("a config written before the wizard")
	}

	broken := t.TempDir()
	write(broken, `{`)
	os.MkdirAll(filepath.Join(broken, "automations"), 0o755)
	os.WriteFile(filepath.Join(broken, "automations", "ganek.lua"), []byte("--"), 0o600)
	if on, err := DecideAutomations(broken); !on || err == nil {
		t.Fatalf("an unreadable config turned kept automations off: %v %v", on, err)
	}

	if err := SetAutomations(old, true, false); err != nil {
		t.Fatal(err)
	}
	if mc, _ := ReadMasterConfig(old); !*mc.Automations.Enabled || mc.Automations.Disabled || AutomationsAppOn(old) {
		t.Fatalf("set: %+v", mc.Automations)
	}
}

func TestBotAutomationsMode(t *testing.T) {
	for in, want := range map[string]string{"": BotAutomationsOn, "on": BotAutomationsOn, "off": BotAutomationsOff, "only": BotAutomationsOnly, "x": BotAutomationsOff} {
		if got := (&MCPBot{Automations: in}).AutomationsMode(); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}
