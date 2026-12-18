package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	vclulua "github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/omparser"
	"github.com/Domktorymysli/vclu/pkg/workspace"
)

// perfHouse is a data directory the size of a real house: a vCLU om.lua with
// user functions and 8 CLU proxies generated from an OM export.
type perfHouse struct {
	serverDir string
	ws        *workspace.Workspace
	se        *SandboxEngine
	live      *vclulua.LuaEngine
	srv       *MCPServer
	http      http.Handler
}

const perfKey = "vclu_mcp_perfkey"

func newPerfHouse(tb testing.TB) *perfHouse {
	tb.Helper()
	serverDir := tb.TempDir()
	a := filepath.Join(serverDir, "a")
	imports := filepath.Join(serverDir, "imports")
	for _, d := range []string{a, imports} {
		if err := os.MkdirAll(d, 0755); err != nil {
			tb.Fatal(err)
		}
	}

	var om strings.Builder
	om.WriteString("CLU520046772 = GATE:new(5000, 0xC0A800DA, 0xFFFFFF00, 0xC0A80001, \"\", \"\")\n")
	for i := range 8 {
		fmt.Fprintf(&om, "CLU21234567%d = OBJECT:new(1, 0xC0A800%02X, \"CLU21234567%d\")\n", i, 10+i, i)
	}
	for i := range 400 {
		fmt.Fprintf(&om, "var_%d = %d\nfunction onEvent_%d(x)\n  if x then var_%d = (var_%d or 0) + 1 end\n  return var_%d\nend\n", i, i, i, i, i, i)
	}
	om.WriteString("function OnInit()\n  CLU520046772:set(1, 10000)\nend\nCLU520046772:add_event(0, OnInit)\n")
	if err := os.WriteFile(filepath.Join(a, "om.lua"), []byte(om.String()), 0644); err != nil {
		tb.Fatal(err)
	}

	src, err := os.ReadFile("../omparser/testdata/CLU212345678_om.lua")
	if err != nil {
		tb.Fatal(err)
	}
	var proxies []string
	for i := range 8 {
		serial := fmt.Sprintf("CLU21234567%d", i)
		parsed, err := omparser.Parse(strings.ReplaceAll(string(src), "CLU212345678", serial))
		if err != nil {
			tb.Fatal(err)
		}
		code := omparser.GenerateProxy(parsed, omparser.DefaultConfig())
		proxies = append(proxies, code)
		if err := os.WriteFile(filepath.Join(imports, "proxy_"+serial[3:]+".lua"), []byte(code), 0644); err != nil {
			tb.Fatal(err)
		}
	}

	ws, err := workspace.New(serverDir)
	if err != nil {
		tb.Fatal(err)
	}
	runtimePath, err := filepath.Abs(filepath.Join("..", "lua", "runtime"))
	if err != nil {
		tb.Fatal(err)
	}
	se := NewSandboxEngine(runtimePath, a, serverDir, ws)

	// the live runtime with the same proxies, its loop running
	live := vclulua.NewLuaEngine()
	for _, p := range proxies {
		if _, err := live.Execute(p); err != nil {
			tb.Fatal(err)
		}
	}
	stop := make(chan struct{})
	go live.RunLoop(stop)
	time.Sleep(50 * time.Millisecond)
	tb.Cleanup(func() { close(stop); live.Close() })

	cfg := &mockConfigProvider{devMode: true, bots: []config.MCPBot{{
		ID: "perf", Name: "Perf", APIKeyHash: config.HashAPIKey(perfKey),
		Profiles: []string{"full-access"}, DevMode: true,
	}}}
	srv := NewMCPServer(&mockDeviceProvider{}, newMockAccessChecker(), cfg, &mockMetrics{})
	srv.SetEnabled(true)
	srv.sandboxLimiter = newRateLimiter(time.Minute, 1<<30)
	srv.SetLuaExecutor(live)
	srv.sandbox, srv.workspace = se, ws
	srv.audit = NewAuditLog(filepath.Join(serverDir, "workspace"))
	se.SetObjectSource(func() (string, error) {
		return live.ExecuteWithTimeout("SandboxObjects.export()", time.Second)
	})

	if err := ws.CreateDraft("modules/dashboards/perf.lua", perfDashboard); err != nil {
		tb.Fatal(err)
	}
	return &perfHouse{serverDir: serverDir, ws: ws, se: se, live: live, srv: srv, http: srv.Handler()}
}

// perfDashboard is a dashboard module, the kind most draft tests load.
const perfDashboard = `
local d = Dashboard.new("perf"):name("Perf")
d:section("Lights")
for i = 1, 30 do
  local v = 0
  d:toggle("t" .. i, "Light " .. i, "bulb", function() return v end, function(x) v = x end)
end
`

// call sends one tools/call over the MCP HTTP handler, as a client does.
func (h *perfHouse) call(tb testing.TB) (time.Duration, int, map[string]any) {
	tb.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vclu_draft_test","arguments":{"path":"modules/dashboards/perf.lua"}}}`
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+perfKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	start := time.Now()
	h.http.ServeHTTP(w, req)
	took := time.Since(start)
	out, _ := io.ReadAll(w.Body)
	var rpc struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &rpc); err != nil || len(rpc.Result.Content) == 0 {
		tb.Fatalf("bad response %d: %.500s", w.Code, out)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(rpc.Result.Content[0].Text), &res); err != nil {
		tb.Fatalf("tool said: %.500s", rpc.Result.Content[0].Text)
	}
	return took, len(out), res
}

// TestDraftTestLatency prints where one vclu_draft_test call spends its time,
// with an idle live loop and with one kept busy by a long callback.
// VCLU_PERF=1 go test ./pkg/mcp -run TestDraftTestLatency -v -count=1
func TestDraftTestLatency(t *testing.T) {
	if os.Getenv("VCLU_PERF") == "" {
		t.Skip("timing report: VCLU_PERF=1")
	}
	h := newPerfHouse(t)
	h.call(t) // warm up
	for i := range 5 {
		took, size, res := h.call(t)
		t.Logf("idle #%d: http %v, duration_ms %v, timing %v, %d B, success %v", i, took.Round(time.Millisecond), res["duration_ms"], res["timing"], size, res["success"])
		if res["success"] != true {
			t.Fatalf("%v", res["errors"])
		}
	}

	// a module callback that keeps the live loop busy for 3 s
	for i := range 3 {
		busy := make(chan struct{})
		go func() {
			close(busy)
			_, _ = h.live.ExecuteWithTimeout(`local t = os.clock() while os.clock() - t < 3 do end`, 10*time.Second)
		}()
		<-busy
		time.Sleep(20 * time.Millisecond) // the callback is running
		took, _, res := h.call(t)
		t.Logf("busy #%d: http %v, duration_ms %v, timing %v", i, took.Round(time.Millisecond), res["duration_ms"], res["timing"])
		time.Sleep(3 * time.Second)
	}
}

// go test ./pkg/mcp -run '^$' -bench DraftTestMCP -benchtime 20x
func BenchmarkDraftTestMCP(b *testing.B) {
	h := newPerfHouse(b)
	h.call(b)
	b.ResetTimer()
	for range b.N {
		h.call(b)
	}
}
