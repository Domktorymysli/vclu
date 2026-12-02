package main

import (
	"testing"

	"github.com/Domktorymysli/vclu/pkg/automation"
	"github.com/Domktorymysli/vclu/pkg/history"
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
