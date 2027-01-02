package plugins

import (
	"encoding/json"
	"strings"
	"testing"
)

// What reads is kept, at most two; the rest never refuses the index.
func TestPicturesOfIndex(t *testing.T) {
	sum := strings.Repeat("a", 64)
	pic := func(file string) string { return `{"file":"` + file + `","sha256":"` + sum + `"}` }
	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"one":        {`[` + pic("screenshots/main.png") + `]`, []string{"screenshots/main.png"}},
		"two of 3":   {`[` + pic("a.png") + `,` + pic("b.JPG") + `,` + pic("c.webp") + `]`, []string{"a.png", "b.JPG"}},
		"bad ones":   {`[` + pic("../a.png") + `,` + pic("a/b/c.png") + `,` + pic("a.svg") + `,` + pic("/a.png") + `,5,` + pic("ok.png") + `]`, []string{"ok.png"}},
		"no digest":  {`[{"file":"a.png"}]`, nil},
		"not a list": {`"a.png"`, nil},
	} {
		var l PluginListing
		if err := json.Unmarshal([]byte(`{"id":"x","screenshots":`+tc.in+`}`), &l); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got []string
		for _, p := range l.Pictures {
			got = append(got, p.File)
		}
		if strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	var l PluginListing
	long := `[{"file":"a.png","sha256":"` + sum + `","caption":"` + strings.Repeat("x", 81) + `"}]`
	if err := json.Unmarshal([]byte(`{"screenshots":`+long+`}`), &l); err != nil || len(l.Pictures) != 1 || l.Pictures[0].Caption.Text != "" {
		t.Errorf("a caption too long is dropped, the picture stays: %+v %v", l.Pictures, err)
	}
}
