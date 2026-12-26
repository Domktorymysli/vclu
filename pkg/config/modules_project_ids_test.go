package config

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func projectDevice() *VCLUDeviceConfig {
	a := ModuleInstance{ID: "a", TypeID: "dout8t", Serial: "331761139", Name: "DOUT8T_1"}
	b := ModuleInstance{ID: "b", TypeID: "dout8t", Serial: "331761140", Name: "DOUT8T_2"}
	return &VCLUDeviceConfig{
		Modules: []ModuleInstance{a, b},
		IOObjects: []IOInstance{
			{ID: "DOU4780", ModuleID: "a", TypeID: "dout", Index: 0, LuaType: 4},
			{ID: "DOU7691", ModuleID: "a", TypeID: "dout", Index: 1, LuaType: 4},
			{ID: "DOU0003", ModuleID: "a", TypeID: "dout", Index: 2, LuaType: 4},
			{ID: "DIN1111", ModuleID: "a", TypeID: "din", Index: 0, LuaType: 3},
			{ID: "DOU2222", ModuleID: "b", TypeID: "dout", Index: 0, LuaType: 4},
		},
	}
}

func sameIDs(t *testing.T, name string, d *VCLUDeviceConfig, want ...string) {
	t.Helper()
	got := make([]string, len(d.IOObjects))
	for i, o := range d.IOObjects {
		got[i] = o.ID
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("%s: ids %v, want %v", name, got, want)
	}
}

// The project's ids by serial, type and index; an object it does not name and a module it
// lacks keep theirs.
func TestTakeProjectIDs(t *testing.T) {
	d := projectDevice()
	r := d.TakeProjectIDs([]ProjectObject{
		{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0},
		{ID: "DOU5578", Module: "mm_331761139", Class: 4, Index: 1},
		{ID: "DIN5579", Module: "mm_331761139", Class: 3, Index: 0},
		{ID: "DOU9999", Module: "mm_201000014", Class: 4, Index: 0}, // a module vCLU lacks
	})
	sameIDs(t, "project", d, "DOU5577", "DOU5578", "DOU0003", "DIN5579", "DOU2222")
	if len(r) != 3 || r[0].Old != "DOU4780" || r[0].New != "DOU5577" || r[0].Module.Name != "DOUT8T_1" || r[0].TypeID != "dout" {
		t.Errorf("renames %+v", r)
	}
	if again := d.TakeProjectIDs([]ProjectObject{{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0}}); len(again) != 0 {
		t.Errorf("a second pass renamed %+v", again)
	}
}

// What om.lua gets wrong changes nothing: another type on the index, an id that is no Lua
// name, an id given twice, a slot named twice, a serial that is no plain number.
func TestTakeProjectIDsUntrusted(t *testing.T) {
	cases := map[string][]ProjectObject{
		"other type": {{ID: "DIN5577", Module: "mm_331761139", Class: 3, Index: 1}},
		"bad id": {
			{ID: "DOU 1", Module: "mm_331761139", Class: 4, Index: 0},
			{ID: "1DOU", Module: "mm_331761139", Class: 4, Index: 1},
			{ID: `DOU5577"); os.exit()`, Module: "mm_331761139", Class: 4, Index: 2},
			{ID: "D" + strings.Repeat("O", 40), Module: "mm_331761139", Class: 3, Index: 0},
		},
		"id twice": {
			{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0},
			{ID: "DOU5577", Module: "mm_331761140", Class: 4, Index: 0},
		},
		"slot twice": {
			{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0},
			{ID: "DOU5588", Module: "mm_331761139", Class: 4, Index: 0},
		},
	}
	for name, objs := range cases {
		d := projectDevice()
		if r := d.TakeProjectIDs(objs); len(r) != 0 {
			t.Errorf("%s: renamed %+v", name, r)
		}
		sameIDs(t, name, d, "DOU4780", "DOU7691", "DOU0003", "DIN1111", "DOU2222")
	}

	d := projectDevice()
	d.Modules[0].Serial = "0331761139"
	if r := d.TakeProjectIDs([]ProjectObject{{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0}}); len(r) != 0 {
		t.Errorf("odd serial: renamed %+v", r)
	}
	var none *VCLUDeviceConfig
	if r := none.TakeProjectIDs([]ProjectObject{{ID: "DOU1", Module: "mm_1", Class: 4}}); r != nil {
		t.Errorf("nil device: %+v", r)
	}
}

// Two modules of one type are named in one pass, each by its own serial.
func TestTakeProjectIDsTwoModules(t *testing.T) {
	d := projectDevice()
	r := d.TakeProjectIDs([]ProjectObject{
		{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0},
		{ID: "DOU6600", Module: "mm_331761140", Class: 4, Index: 0},
	})
	sameIDs(t, "two modules", d, "DOU5577", "DOU7691", "DOU0003", "DIN1111", "DOU6600")
	if len(r) != 2 || r[1].Module.Name != "DOUT8T_2" || r[1].Old != "DOU2222" {
		t.Errorf("renames %+v", r)
	}
}

// A module added again in OM gets new ids: the next upload changes them once more.
func TestTakeProjectIDsTwiceInARow(t *testing.T) {
	d := projectDevice()
	d.TakeProjectIDs([]ProjectObject{{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0}})
	r := d.TakeProjectIDs([]ProjectObject{{ID: "DOU8800", Module: "mm_331761139", Class: 4, Index: 0}})
	sameIDs(t, "second upload", d, "DOU8800", "DOU7691", "DOU0003", "DIN1111", "DOU2222")
	if len(r) != 1 || r[0].Old != "DOU5577" || r[0].New != "DOU8800" {
		t.Errorf("renames %+v", r)
	}
}

// Two modules with one serial take no ids from the project; the log says so once.
func TestTakeProjectIDsSharedSerial(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	d := projectDevice()
	d.Modules[1].Serial = d.Modules[0].Serial
	r := d.TakeProjectIDs([]ProjectObject{
		{ID: "DOU5577", Module: "mm_331761139", Class: 4, Index: 0},
		{ID: "DOU5578", Module: "mm_331761139", Class: 4, Index: 1},
	})
	if len(r) != 0 {
		t.Errorf("renamed %+v", r)
	}
	sameIDs(t, "shared serial", d, "DOU4780", "DOU7691", "DOU0003", "DIN1111", "DOU2222")
	if n := strings.Count(buf.String(), "share serial 331761139"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, buf.String())
	}
}
