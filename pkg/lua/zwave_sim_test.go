package lua

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Domktorymysli/vclu/pkg/zwave"
	sa "github.com/Domktorymysli/vclu/pkg/zwave/serialapi"
	"github.com/Domktorymysli/vclu/pkg/zwave/sim"
)

// End to end: a module includes a plug through the Go controller and the simulated stick,
// gets its object in the registry and switches it.
func TestZWaveModuleDrivesSimulatedStick(t *testing.T) {
	host, stick := net.Pipe()
	s := sim.New(stick, sim.Config{HomeID: 0xC0FFEE01, Region: sa.RegionEU})
	m := zwave.NewManager(t.TempDir(), zwave.Options{
		Dial:          func(ctx context.Context, kind, addr string) (io.ReadWriteCloser, error) { return host, nil },
		ReportTimeout: 300 * time.Millisecond,
		Logf:          t.Logf,
	})
	t.Cleanup(func() { m.Close(); s.Close() })

	engine := NewLuaEngine()
	t.Cleanup(func() { engine.Close() })
	engine.SetZWave(m)
	engine.StartTimers()

	plug := sim.NewPlug()
	s.QueueInclusion(plug)
	runLua(t, engine, `
		zw = ZWave.new("dom"):serial("/dev/sim")
		zw:onConnected(function() zw:include() end)
		zw:onIncluded(function(node) included = node.id end)
	`)
	until := func(what, expr string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			engine.ProcessTimers()
			if out, _ := engine.Execute(expr); out == "true" {
				return
			}
		}
		t.Fatalf("timed out waiting for %s", what)
	}
	until("the plug's switch object", `return tostring(included ~= nil and _registry["zwave.dom.n" .. included .. ".switch"] ~= nil)`)
	runLua(t, engine, `_registry["zwave.dom.n" .. included .. ".switch"]:switchOn()`)
	for deadline := time.Now().Add(10 * time.Second); !plug.On(); time.Sleep(10 * time.Millisecond) {
		engine.ProcessTimers()
		if time.Now().After(deadline) {
			t.Fatal("plug not switched on")
		}
	}
	until("the confirmed state", `return tostring(_registry["zwave.dom.n" .. included .. ".switch"]:getValue() == 1)`)
}
