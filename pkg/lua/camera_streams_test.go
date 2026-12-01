package lua

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/camera"
)

// Camera.register's streams reach Go in a stable order (main, sub, third, then by name) with the
// streams' own credentials, else the snapshot's; a bad name or URL fails at the caller's line.
func TestCameraStreams(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	cm := camera.NewManager()
	engine.SetCameraManager(cm)

	mustExec(t, engine, `
		Camera.register("gate", {
			url = "http://192.168.0.203/ISAPI/Streaming/channels/102/picture", auth = "digest",
			username = "admin", password = "admin-pass",
			streamUsername = "view", streamPassword = "view-pass",
			streams = {
				zoom = "rtsp://192.168.0.203:554/Streaming/channels/201",
				third = "rtsp://192.168.0.203:554/Streaming/channels/103",
				main = "rtsp://192.168.0.203:554/Streaming/channels/101",
				aux = "rtsps://192.168.0.203:322/Streaming/channels/301",
				sub = "rtsp://192.168.0.203:554/Streaming/channels/102",
			},
		})
		Camera.register("yard", {
			url = "http://192.168.0.204/snap", username = "user", password = "pass",
			streams = { sub = "rtsp://192.168.0.204/cam/realmonitor?channel=1&subtype=1" },
		})
		Camera.register("still", { url = "http://192.168.0.205/snap" })`)

	if got := luaOut(t, engine, `table.concat(Camera._streamNames("gate"), ",")`); got != "main,sub,third,aux,zoom" {
		t.Errorf("order: %s", got)
	}
	for _, tc := range []struct{ id, name, want string }{
		{"gate", "", "rtsp://view:view-pass@192.168.0.203:554/Streaming/channels/101"},
		{"gate", "aux", "rtsps://view:view-pass@192.168.0.203:322/Streaming/channels/301"},
		{"yard", "", "rtsp://user:pass@192.168.0.204/cam/realmonitor?channel=1&subtype=1"},
	} {
		if got, ok := cm.StreamURL(tc.id, tc.name); !ok || got != tc.want {
			t.Errorf("%s %q: %q %v", tc.id, tc.name, got, ok)
		}
	}
	if cm.HasStreams("still") || luaOut(t, engine, `#Camera._streamNames("still")`) != "0" {
		t.Error("a camera without streams has some")
	}

	for _, tc := range []struct{ streams, want string }{
		{`{ Main = "rtsp://h/1" }`, "stream name Main"},
		{`{ ["a-b"] = "rtsp://h/1" }`, "stream name a-b"},
		{`{ abcdefghijklmnopq = "rtsp://h/1" }`, "up to 16"},
		{`{ "rtsp://h/1" }`, "stream name 1"},
		{`{ main = "http://h/1" }`, "not an rtsp:// URL"},
		{`{ main = 5 }`, "not an rtsp:// URL"},
		{`{ main = "rtsp://admin:x@h/1" }`, "credentials in its URL"},
		{`"rtsp://h/1"`, "streams is a table"},
		{`{ main = "rtsp://h/a b%zz" }`, "not a valid URL"},
	} {
		_, err := engine.Execute("local _ = 1\n\nCamera.register('bad', { url = 'http://h/s', streams = " + tc.streams + " })")
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), ":3:") {
			t.Errorf("%s: %v", tc.streams, err)
		}
	}
	if _, ok := cm.StreamURL("bad", ""); ok || luaOut(t, engine, `tostring(Camera._registry.bad)`) != "nil" {
		t.Error("a refused camera registered")
	}
	// 16 characters is fine
	mustExec(t, engine, `Camera.register('ok', { url = 'http://h/s', streams = { abcdefghijklmnop = "rtsp://h/1" } })`)

	// an id goes into the snapshot's URL: [a-z0-9_-], up to 32 characters
	for _, id := range []string{`'Gate'`, `'a/b'`, `'a b'`, `''`, `'` + strings.Repeat("a", 33) + `'`, `5`} {
		_, err := engine.Execute("local _ = 1\n\nCamera.register(" + id + ", { url = 'http://h/s' })")
		if err == nil || !strings.Contains(err.Error(), "up to 32 characters") || !strings.Contains(err.Error(), ":3:") {
			t.Errorf("id %s: %v", id, err)
		}
	}
	mustExec(t, engine, `Camera.register('cam_1-`+strings.Repeat("a", 26)+`', { url = 'http://h/s' })`)
}

// An image widget showing a registered camera (Camera.snapshotUrl, also with a query, or
// opts.camera) says so in the definition, with the camera's streams when it has some; other
// pictures, an unregistered camera and opts.camera = false say nothing.
func TestCameraImageDefinition(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	engine.SetCameraManager(camera.NewManager())

	mustExec(t, engine, `
		_dashboards = {}
		Camera.register("gate", { url = "http://cam/1", streams = { sub = "rtsp://cam/102", main = "rtsp://cam/101" } })
		Camera.register("yard", { url = "http://cam/2" })
		Dashboard.new('cams'):section('S', 'camera-video')
			:image('gate', 'Gate', Camera.snapshotUrl('gate'), { refresh = 5 })
			:image('yard', 'Yard', Camera.snapshotUrl('yard') .. '?w=640')
			:image('fn', 'Gate fn', function() return Camera.snapshotUrl('gate') end)
			:image('named', 'Gate too', 'https://example.com/gate.jpg', { camera = 'gate' })
			:image('notcam', 'Not a camera', Camera.snapshotUrl('gate'), { camera = false })
			:image('unknown', 'Unknown', Camera.snapshotUrl('nope'))
			:image('other', 'Other', 'https://example.com/cam.jpg')
			:image('similar', 'Similar', '/api/camera/gate/snapshot/x')
			:build()`)

	var def dashDef
	dashJSON(t, engine, `Dashboard.API.getDefinition("cams")`, &def)
	for _, tc := range []struct {
		id      string
		camera  any
		streams any
	}{
		{"gate", "gate", []any{"main", "sub"}},
		{"yard", "yard", nil},
		{"fn", "gate", []any{"main", "sub"}},
		{"named", "gate", []any{"main", "sub"}},
		{"notcam", nil, nil},
		{"unknown", nil, nil},
		{"other", nil, nil},
		{"similar", nil, nil},
	} {
		w := def.widget(tc.id)
		if w["camera"] != tc.camera || !reflect.DeepEqual(w["streams"], tc.streams) {
			t.Errorf("%s: camera %v streams %v", tc.id, w["camera"], w["streams"])
		}
	}
	if w := def.widget("named"); w["url"] != "https://example.com/gate.jpg" {
		t.Errorf("opts.camera changed the url: %v", w["url"])
	}

	_, err := engine.Execute("local d = Dashboard.new('bad'):section('S', 'i')\nd:image('x', 'X', 'u', { camera = 5 })")
	if err == nil || !strings.Contains(err.Error(), ":2:") || !strings.Contains(err.Error(), "camera") {
		t.Errorf("camera = 5: %v", err)
	}
}

// remoteCamera finds a camera by an image widget's opts.camera too, and names the dashboards
// showing it (the LAN listener checks their PIN before giving out a stream).
func TestRemoteCameraDashboards(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, `
		_dashboards = {}
		Camera.register('gate', { url = 'http://h/gate' })
		Camera.register('yard', { url = 'http://h/yard' })
		Dashboard.new('a'):remote():section('S', 'i'):image('c', 'C', Camera.snapshotUrl('gate') .. '?x=1'):build()
		Dashboard.new('b'):remote({ pin = true }):pin('1234'):section('S', 'i')
			:image('c', 'C', 'https://example.com/x.jpg', { camera = 'gate' })
			:image('y', 'Y', Camera.snapshotUrl('yard')):build()
		Dashboard.new('c'):section('S', 'i'):image('c', 'C', Camera.snapshotUrl('gate')):build()`)
	var r struct {
		Used       bool     `json:"used"`
		Dashboards []string `json:"dashboards"`
	}
	if err := json.Unmarshal([]byte(luaOut(t, engine, `Dashboard.API.remoteCamera("gate", "member")`)), &r); err != nil ||
		!r.Used || !reflect.DeepEqual(r.Dashboards, []string{"a", "b"}) {
		t.Errorf("gate: %+v %v", r, err)
	}
	r.Dashboards = nil
	if err := json.Unmarshal([]byte(luaOut(t, engine, `Dashboard.API.remoteCamera("yard", "member", '["a"]')`)), &r); err != nil ||
		r.Used || r.Dashboards != nil {
		t.Errorf("yard only on b: %+v %v", r, err)
	}
}

// A reload forgets the cameras Lua no longer registers: a removed one serves no snapshot and
// hands out no stream, even while a dashboard still points at it.
func TestCameraGoneAfterReload(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	cm := camera.NewManager()
	engine.SetCameraManager(cm)
	mustExec(t, engine, `Camera.register("gate", { url = "http://h/s", streams = { main = "rtsp://h/1" } })`)
	if !cm.HasStreams("gate") {
		t.Fatal("not registered")
	}
	if err := engine.Reinitialize("CLU"); err != nil {
		t.Fatal(err)
	}
	if cm.HasStreams("gate") || len(cm.List()) != 0 {
		t.Errorf("still registered after the reload: %v", cm.List())
	}
	mustExec(t, engine, `
		_dashboards = {}
		Dashboard.new('a'):remote():section('S', 'i'):image('c', 'C', Camera.snapshotUrl('gate')):build()`)
	if got := luaOut(t, engine, `Dashboard.API.remoteCamera("gate", "member")`); !strings.Contains(got, `"used":false`) {
		t.Errorf("an unregistered camera is used: %s", got)
	}
}
