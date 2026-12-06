package lua

import (
	"encoding/json"
	"testing"
)

type accessEntry struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	CluID  string `json:"cluId"`
	Source string `json:"source"`
}

func accessList(t *testing.T, engine *LuaEngine) map[string]accessEntry {
	t.Helper()
	out := mustExec(t, engine, `ExposedObjects:accessList()`)
	var list []accessEntry
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("accessList is not JSON: %v\n%s", err, out)
	}
	byPath := map[string]accessEntry{}
	for _, e := range list {
		byPath[e.Path] = e
	}
	return byPath
}

// A plugin's object (a plain table) exposed at a dotted path lands in _registry: the Access page
// names and types it as expose() did, not by its path and "unknown".
func TestAccessList_PluginObjectByExpose(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, remoteDevices+`
		lamp = expose(dev(), "light", { path = "boneio.blk_salon_sufit", name = "Salon sufit" })
		expose(dev(), "cover", { path = "boneio.blk_roleta", name = 'Roleta "duża"' })
		expose(dev(), "switch", { path = "boneio.blk_bez_nazwy" })
		expose(dev(), "light", { path = "boneio.blk_tyl", name = "Lampa \\ tył\n" })
	`)
	list := accessList(t, engine)
	if e := list["boneio.blk_salon_sufit"]; e.Type != "light" || e.Name != "Salon sufit" || e.CluID != "boneio" || e.Source != "registry" {
		t.Errorf("salon_sufit = %+v", e)
	}
	if e := list["boneio.blk_roleta"]; e.Type != "cover" || e.Name != `Roleta "duża"` {
		t.Errorf("roleta = %+v", e)
	}
	if e := list["boneio.blk_tyl"]; e.Name != "Lampa \\ tył\n" {
		t.Errorf("a backslash and a newline in the name = %+v", e)
	}
	if e := list["boneio.blk_bez_nazwy"]; e.Type != "switch" || e.Name != "blk_bez_nazwy" {
		t.Errorf("without a name = %+v", e)
	}

	mustExec(t, engine, `lamp:unexpose()`)
	if _, ok := accessList(t, engine)["boneio.blk_salon_sufit"]; ok {
		t.Error("an unexposed object is still listed")
	}
}

// An object with its own _type and _name (om.lua, a plugin's sensor) keeps them, also when a
// module exposes it under another name and type; one in _registry only stays as it was.
func TestAccessList_RegistryObjectKeepsItsOwn(t *testing.T) {
	engine := NewLuaEngine()
	defer engine.Close()
	mustExec(t, engine, remoteDevices+`
		local o = dev()
		o._type, o._name = "DOUT", "Lampa OM"
		registerObject("CLU1.DOU0001", o)
		expose(o, "light", { path = "CLU1.DOU0001", name = "Inna nazwa" })
		local bare = dev()
		registerObject("CLU1.DIN0002", bare)
	`)
	list := accessList(t, engine)
	if e := list["CLU1.DOU0001"]; e.Type != "DOUT" || e.Name != "Lampa OM" || e.CluID != "CLU1" {
		t.Errorf("an om.lua object = %+v", e)
	}
	if e := list["CLU1.DIN0002"]; e.Type != "unknown" || e.Name != "DIN0002" {
		t.Errorf("a registry object nobody exposed = %+v", e)
	}
}
