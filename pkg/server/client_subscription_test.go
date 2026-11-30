package server

import (
	"testing"

	lua "github.com/yuin/gopher-lua"
)

func TestParseClientReportValues(t *testing.T) {
	tests := []struct {
		input    string
		expected []float64
	}{
		{"{1,0,0.5}", []float64{1, 0, 0.5}},
		{"{0,0,0,0}", []float64{0, 0, 0, 0}},
		{"{1}", []float64{1}},
		{"{100,255}", []float64{100, 255}},
		{"{ 1 , 2 , 3 }", []float64{1, 2, 3}},
		{"{}", nil},
		{"", nil},
	}

	for _, tt := range tests {
		tbl := new(lua.LTable)
		parseClientReportValues(tt.input, tbl)

		got := tbl.Len()
		want := len(tt.expected)
		if got != want {
			t.Errorf("parseClientReportValues(%q): got %d values, want %d", tt.input, got, want)
			continue
		}

		for i, exp := range tt.expected {
			val := tbl.RawGetInt(i + 1)
			num, ok := val.(lua.LNumber)
			if !ok {
				t.Errorf("parseClientReportValues(%q)[%d]: expected LNumber, got %T", tt.input, i+1, val)
				continue
			}
			if float64(num) != exp {
				t.Errorf("parseClientReportValues(%q)[%d]: got %v, want %v", tt.input, i+1, num, exp)
			}
		}
	}
}

// Quoted texts keep their place and their quotes, also with a comma, a brace or an escaped
// quote inside; nil and booleans stay words; a report ending with \n\r parses the same.
func TestParseClientReportValuesTexts(t *testing.T) {
	for input, want := range map[string][]string{
		`{43,true}`:                       {"43", "true"},
		"{\"off\",600000,\"600000\"}\n\r": {`"off"`, "600000", `"600000"`},
		`{43,nil}`:                        {"43", "nil"},
		`{"off",nil}`:                     {`"off"`, "nil"},
		`{"a,b}",1,"c\"d,e",{2,3},"x\\"}`: {`"a,b}"`, "1", `"c\"d,e"`, "{2,3}", `"x\\"`},
		`{1,"#0000ff",128}`:               {"1", `"#0000ff"`, "128"},
		`{"",false}`:                      {`""`, "false"},
	} {
		tbl := new(lua.LTable)
		parseClientReportValues(input, tbl)
		if tbl.Len() != len(want) {
			t.Errorf("%q: %d values, want %d", input, tbl.Len(), len(want))
			continue
		}
		for i, w := range want {
			if got := tbl.RawGetInt(i + 1).String(); got != w {
				t.Errorf("%q [%d] = %s, want %s", input, i+1, got, w)
			}
		}
	}
}
