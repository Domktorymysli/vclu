package config

import (
	"strings"
	"testing"
)

func TestVCLUSyncConfigClamp(t *testing.T) {
	cases := []struct {
		in, want VCLUSyncConfig
	}{
		{VCLUSyncConfig{TTL: 0, BatchSize: 0, BatchDelay: 0}, VCLUSyncConfig{TTL: 10, BatchSize: 2, BatchDelay: 30}},
		{VCLUSyncConfig{TTL: 60, BatchSize: 4, BatchDelay: 50}, VCLUSyncConfig{TTL: 60, BatchSize: 4, BatchDelay: 50}},
		{VCLUSyncConfig{TTL: 60, BatchSize: 28, BatchDelay: 100}, VCLUSyncConfig{TTL: 60, BatchSize: 28, BatchDelay: 100}},
		{VCLUSyncConfig{TTL: 60, BatchSize: 50, BatchDelay: 500}, VCLUSyncConfig{TTL: 60, BatchSize: 28, BatchDelay: 100}},
	}
	for _, c := range cases {
		got := c.in
		got.Clamp()
		if got.TTL != c.want.TTL || got.BatchSize != c.want.BatchSize || got.BatchDelay != c.want.BatchDelay {
			t.Errorf("Clamp(%+v) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

// A feature name goes into a script run on the CLU: only a Lua identifier is kept.
func TestCLUFeatureCheck(t *testing.T) {
	ok := []CLUFeature{
		{CLU: "CLU221000290", Name: "temperatura_sypialnia", Type: "number"},
		{CLU: "CLU1", Name: "_Temp_2", Type: "string"},
		{CLU: "CLU1", Name: "x", Type: "boolean"},
	}
	for _, f := range ok {
		if err := f.Check(); err != nil {
			t.Errorf("%+v: %v", f, err)
		}
	}
	long := make([]byte, MaxFeatureNameLength+1)
	for i := range long {
		long[i] = 'a'
	}
	bad := []CLUFeature{
		{CLU: "CLU1", Name: `x") os.exit() --`, Type: "number"},
		{CLU: "CLU1", Name: "1abc", Type: "number"},
		{CLU: "CLU1", Name: "", Type: "number"},
		{CLU: "CLU1", Name: "a.b", Type: "number"},
		{CLU: "CLU1", Name: "a b", Type: "number"},
		{CLU: "CLU1", Name: "żółw", Type: "number"},
		{CLU: "CLU1", Name: "x\n", Type: "number"},
		{CLU: "CLU1", Name: string(long), Type: "number"},
		{CLU: "CLU1", Name: "x", Type: "table"},
		{CLU: "CLU1", Name: "x", Type: ""},
		{CLU: "221000290", Name: "x", Type: "number"},
		{CLU: "CLU1.x", Name: "x", Type: "number"},
		{CLU: "CLU", Name: "x", Type: "number"},
	}
	for _, f := range bad {
		if f.Check() == nil {
			t.Errorf("%+v passed", f)
		}
	}
}

// A config with a bad or repeated feature loads; only the valid ones are used.
func TestValidFeatures(t *testing.T) {
	c := VCLUSyncConfig{Features: []CLUFeature{
		{CLU: "CLU1", Name: "a", Type: "number"},
		{CLU: "CLU1", Name: "a b", Type: "number"},
		{CLU: "CLU1", Name: "a", Type: "string"},
		{CLU: "CLU2", Name: "a", Type: "string"},
	}}
	got, dropped := c.ValidFeatures()
	if len(got) != 2 || got[0].CLU != "CLU1" || got[0].Type != "number" || got[1].CLU != "CLU2" {
		t.Errorf("ValidFeatures = %+v", got)
	}
	if len(dropped) != 2 || !strings.Contains(dropped[0], `"CLU1.a b"`) || !strings.Contains(dropped[0], "Lua identifier") ||
		!strings.Contains(dropped[1], "listed twice") {
		t.Errorf("dropped = %q", dropped)
	}
}
