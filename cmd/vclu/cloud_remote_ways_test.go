package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

// The cloud's dashboards message and snapshot never carry anything of a dashboard with
// :remote({ cloud = false }) (#473): no id, no name; one with lan = false goes as before.
func TestCloudDashboardsRemoteWays(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		local lamp = { _lastState = 0, get = function(s) return s._lastState end, set = function() end, onChange = function() return function() end end }
		expose(lamp, "light", { id = "lamp", name = "Lampa" }):remote()
		Dashboard.new('dom'):name('Dom'):remote():section('S', 'i'):build()
		Dashboard.new('sejf'):name('Sejfowy'):icon('safe'):remote({ cloud = false }):roles('ochrona')
			:section('S', 'i'):toggle('t', 'Lampa', 'lamp', function() return false end, function() end):build()
		Dashboard.new('zdalny'):name('Zdalny'):remote({ lan = false }):section('S', 'i'):build()
	`); err != nil {
		t.Fatal(err)
	}
	list := cloudDashboards(engine)()
	msg, _ := json.Marshal(proto.Dashboards{Type: proto.TypeDashboards, Dashboards: list})
	if len(list) != 2 || list[0].ID != "dom" || list[1].ID != "zdalny" {
		t.Errorf("dashboards message %s; want dom and zdalny", msg)
	}
	if strings.Contains(string(msg), "sejf") || strings.Contains(string(msg), "Sejfowy") || strings.Contains(string(msg), "ochrona") {
		t.Errorf("the LAN-only dashboard reaches the cloud: %s", msg)
	}
	objs, err := cloudObjects(engine, nil)()
	snap, _ := json.Marshal(proto.Snapshot{Type: proto.TypeSnapshot, Objects: objs})
	if err != nil || len(objs) != 1 || strings.Contains(string(snap), "sejf") || strings.Contains(string(snap), "Sejfowy") {
		t.Errorf("snapshot %s %v", snap, err)
	}

	// a reload that takes cloud = false away puts it back on the list
	if _, err := engine.Execute(`Dashboard.new('sejf'):name('Sejfowy'):remote():section('S', 'i'):build()`); err != nil {
		t.Fatal(err)
	}
	if list := cloudDashboards(engine)(); len(list) != 3 {
		t.Errorf("after the change: %+v", list)
	}
}
