package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/matter"
)

type fakeMatter struct{}

func (fakeMatter) Status() matter.Status {
	return matter.Status{Enabled: true, Running: true, Name: "vclu", Port: 5540, Devices: 3, Fabrics: 1, WindowOpen: true}
}

// Pairing is what the bridge would give the panel: vclu_matter must never ask for it.
func (fakeMatter) Pairing() (matter.Pairing, error) {
	return matter.Pairing{QR: "MT:Y.K90AFN00KA0648G00", Manual: "34970112332", WindowOpen: true}, nil
}

// vclu_matter gives the status to any bot, the pairing codes to none, also with Dev Mode.
func TestMatterTool(t *testing.T) {
	srv := phase2Harness(&mockLuaExecutor{}, nil)
	_, text := mediaCall(t, context.Background(), srv.handleMatter, nil)
	if !strings.Contains(text, "not available") {
		t.Fatalf("without the bridge: %s", text)
	}
	srv.SetMatter(fakeMatter{})

	plain := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "b", Name: "Plain", Profiles: []string{"full-access"}})
	for name, ctx := range map[string]context.Context{"dev bot": devBotCtx(false), "plain bot": plain} {
		_, text = mediaCall(t, ctx, srv.handleMatter, nil)
		if !strings.Contains(text, `"running":true`) || !strings.Contains(text, `"devices":3`) {
			t.Fatalf("%s: %s", name, text)
		}
		if strings.Contains(text, "34970112332") || strings.Contains(text, "MT:") {
			t.Fatalf("%s gets the pairing code: %s", name, text)
		}
		if strings.Contains(strings.ToLower(text), "verifier") || strings.Contains(strings.ToLower(text), "passcode") {
			t.Fatalf("a secret's name in %s", text)
		}
	}
}
