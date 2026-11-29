package omparser

import (
	"os"
	"testing"
)

// An import as Object Manager writes it: user features after the objects, before setVar.
const importWithFeatures = `-- NAME_IO DOU1234=LAMPA_TEST
DOU1234 = OBJECT:new(4, 0x1234abcd, 0x00, "1234abcd")
CLU123456789 = OBJECT:new(0, 0x075bcd15)
podlewanieStatus = "off" -- string
podlewanieCzas = 600000 -- number
podlewanieTekst = "600000" -- string
swiatloOgrod = 0 -- number
zmierzch = false -- boolean
ujemna = -2.5 -- number
cytat = "a \"b\" -- c" -- string
function setVar(name, value)
  wewnatrz = 1 -- number
	tab = 2 -- number
end
bezTypu = 5
obiekt = OBJECT:new(4, 0x1, 0x0, "1") -- number
`

func TestParseUserFeatures(t *testing.T) {
	got := ParseUserFeatures(importWithFeatures)
	want := []UserFeature{
		{"podlewanieStatus", "string"}, {"podlewanieCzas", "number"}, {"podlewanieTekst", "string"},
		{"swiatloOgrod", "number"}, {"zmierzch", "boolean"}, {"ujemna", "number"}, {"cytat", "string"},
	}
	if len(got) != len(want) {
		t.Fatalf("features: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Windows line ends, and the _type lines some files have
	got = ParseUserFeatures("x = true -- boolean\r\n_type[\"y\"] = \"number\"\r\n_type[\"a b\"] = \"number\"\n_type[\"t\"] = \"table\"\n")
	if len(got) != 2 || got[0] != (UserFeature{"x", "boolean"}) || got[1] != (UserFeature{"y", "number"}) {
		t.Errorf("features: %+v", got)
	}

	data, err := os.ReadFile("testdata/om-modbus-gate.lua")
	if err != nil {
		t.Fatal(err)
	}
	if got := ParseUserFeatures(string(data)); len(got) < 3 || got[0] != (UserFeature{"TRYB_PRACY", "string"}) {
		t.Errorf("om-modbus-gate.lua: %+v", got)
	}
}
