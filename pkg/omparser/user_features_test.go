package omparser

import (
	"os"
	"testing"
)

func TestParseUserFeatures(t *testing.T) {
	data, err := os.ReadFile("testdata/om-modbus-gate.lua")
	if err != nil {
		t.Fatal(err)
	}
	got := ParseUserFeatures(string(data))
	if len(got) < 3 || got[0] != (UserFeature{"TRYB_PRACY", "string"}) || got[1] != (UserFeature{"DIAGNOSTYKA_WILGOTNOSC_DOM", "number"}) {
		t.Errorf("features: %+v", got)
	}
	got = ParseUserFeatures("x = true -- boolean\n_type[\"x\"] = \"boolean\"\n_type[\"a b\"] = \"number\"\n_type[\"t\"] = \"table\"\n")
	if len(got) != 1 || got[0] != (UserFeature{"x", "boolean"}) {
		t.Errorf("features: %+v", got)
	}
}
