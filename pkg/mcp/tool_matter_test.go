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
func (fakeMatter) Pairing() (matter.Pairing, error) {
	return matter.Pairing{QR: "MT:Y.K90AFN00KA0648G00", Manual: "34970112332", WindowOpen: true}, nil
}

// vclu_matter gives the status to any bot, the pairing codes only with Dev Mode.
func TestMatterTool(t *testing.T) {
	srv := phase2Harness(&mockLuaExecutor{}, nil)
	_, text := mediaCall(t, context.Background(), srv.handleMatter, nil)
	if !strings.Contains(text, "not available") {
		t.Fatalf("without the bridge: %s", text)
	}
	srv.SetMatter(fakeMatter{})

	_, text = mediaCall(t, devBotCtx(false), srv.handleMatter, nil)
	if !strings.Contains(text, `"running":true`) || !strings.Contains(text, `"devices":3`) || !strings.Contains(text, "34970112332") ||
		!strings.Contains(text, "MT:Y.K90AFN00KA0648G00") {
		t.Fatalf("dev bot: %s", text)
	}
	plain := context.WithValue(context.Background(), botKey, &config.MCPBot{ID: "b", Name: "Plain", Profiles: []string{"full-access"}})
	_, text = mediaCall(t, plain, srv.handleMatter, nil)
	if !strings.Contains(text, `"running":true`) || strings.Contains(text, "34970112332") || strings.Contains(text, "MT:") {
		t.Fatalf("bot without Dev Mode: %s", text)
	}
	if strings.Contains(strings.ToLower(text), "verifier") || strings.Contains(strings.ToLower(text), "passcode") {
		t.Fatalf("a secret's name in %s", text)
	}
}
