package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The author picks the category from the list; missing, unknown, differently cased or not a
// string is Other, never a refusal, and vclu logs nothing about the key.
func TestPluginCategory(t *testing.T) {
	for _, c := range []struct{ field, want string }{
		{`"category": "energy",`, "energy"},
		{`"category": "notifications",`, "notifications"},
		{`"category": "dashboards",`, "dashboards"},
		{``, CategoryOther},
		{`"category": "",`, CategoryOther},
		{`"category": "Energy",`, CategoryOther},
		{`"category": "weather",`, CategoryOther},
		{`"category": "other",`, CategoryOther},
		{`"category": 5,`, CategoryOther},
		{`"category": ["energy"],`, CategoryOther},
		{`"category": null,`, CategoryOther},
	} {
		for _, api := range []string{`"api": 2, "permissions": {}`, `"name": "X"`} {
			m, err := readManifest(t, `{"id": "x", `+c.field+api+`}`)
			if err != nil {
				t.Errorf("%s %s: refused: %v", c.field, api, err)
				continue
			}
			if got := m.Category.Name(); got != c.want {
				t.Errorf("%s: category %q, want %q", c.field, got, c.want)
			}
			if len(m.UnknownKeys()) > 0 {
				t.Errorf("%s: logged as unknown: %v", c.field, m.UnknownKeys())
			}
		}
	}
	for _, name := range Categories {
		if Category(name).Name() != name {
			t.Errorf("%s is not its own category", name)
		}
	}
}

// The index gives the category; a repository without plugins.json gives its plugin.json's; an
// index whose category is not a string still reads.
func TestIndexCategory(t *testing.T) {
	loader, _ := newTestLoader(t)
	ts := newTestServer(map[string]string{
		"/jan/many/main/plugins.json": `{"version":1,"namespace":"jan","plugins":[{"id":"a","version":"1.0.0","category":"energy"},{"id":"b","version":"1.0.0","category":7},{"id":"c","version":"1.0.0"}]}`,
		"/jan/one/main/plugin.json":   `{"id":"one","version":"1.0.0","category":"security"}`,
	})
	defer ts.Close()
	loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}

	index, err := loader.FetchRepositoryIndex(configRepo("many", "https://github.com/jan/many"))
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	var got []string
	for _, p := range index.Plugins {
		got = append(got, p.Category.Name())
	}
	if len(got) != 3 || got[0] != "energy" || got[1] != CategoryOther || got[2] != CategoryOther {
		t.Errorf("categories %v", got)
	}
	one, err := loader.FetchRepositoryIndex(configRepo("one", "https://github.com/jan/one"))
	if err != nil || one.Plugins[0].Category.Name() != "security" {
		t.Errorf("single plugin: %+v %v", one, err)
	}
}

// The install dialog learns from the plugin's form whether it writes a module: "code": true
// in the file plugin.json names; no form, or a form that is not there, writes none.
// "yes", "no" or "unknown" (nil): what the install dialog says about a module.
func moduleState(b *bool) string {
	switch {
	case b == nil:
		return "unknown"
	case *b:
		return "yes"
	}
	return "no"
}

// The preview reads the form as the wizard will; a form it cannot check is unknown, not "no".
func TestPreviewWritesModule(t *testing.T) {
	codeForm := `{"settings":{},"code":true}`
	for _, c := range []struct {
		name, manifest, form string
		status               int
		sha                  string // the index's digest of form.json, "" none
		want                 string
	}{
		{"code", `{"id":"foo","version":"1.0.0","form":"form.json"}`, codeForm, 200, "", "yes"},
		{"form without code", `{"id":"foo","version":"1.0.0","form":"form.json"}`, `{"settings":{}}`, 200, "", "no"},
		{"no form", `{"id":"foo","version":"1.0.0"}`, codeForm, 200, "", "no"},
		{"form missing", `{"id":"foo","version":"1.0.0","form":"wizard.json"}`, codeForm, 200, "", "unknown"},
		{"HTTP 500", `{"id":"foo","version":"1.0.0","form":"form.json"}`, codeForm, 500, "", "unknown"},
		{"bad JSON", `{"id":"foo","version":"1.0.0","form":"form.json"}`, `{"code":tru`, 200, "", "unknown"},
		{"code not a bool", `{"id":"foo","version":"1.0.0","form":"form.json"}`, `{"settings":{},"code":"yes"}`, 200, "", "unknown"},
		{"too big", `{"id":"foo","version":"1.0.0","form":"form.json"}`, `{"settings":{},"code":true}` + strings.Repeat(" ", maxFormFile), 200, "", "unknown"},
		{"digest matches", `{"id":"foo","version":"1.0.0","form":"form.json"}`, codeForm, 200, sha(codeForm), "yes"},
		{"digest differs", `{"id":"foo","version":"1.0.0","form":"form.json"}`, codeForm, 200, sha(`{"settings":{}}`), "unknown"},
	} {
		t.Run(c.name, func(t *testing.T) {
			forgetHeads(t)
			loader, _ := newTestLoader(t)
			sums := ""
			if c.sha != "" {
				sums = `,"sha256":{"plugin.json":"` + sha(c.manifest) + `","form.json":"` + c.sha + `"}`
			}
			files := map[string]string{
				"/jan/plugins/main/plugins.json":          `{"version":1,"namespace":"jan","plugins":[{"id":"foo","version":"1.0.0","path":"foo","tag":"foo-v1.0.0"` + sums + `}]}`,
				"/jan/plugins/foo-v1.0.0/foo/plugin.json": c.manifest,
			}
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/jan/plugins/foo-v1.0.0/foo/form.json" {
					w.WriteHeader(c.status)
					_, _ = w.Write([]byte(c.form))
					return
				}
				body, ok := files[r.URL.Path]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte(body))
			}))
			defer ts.Close()
			loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
			pv, err := loader.PreviewPermissions(configRepo("jan", "https://github.com/jan/plugins"), "@jan/foo")
			if err != nil || moduleState(pv.WritesModule) != c.want {
				t.Errorf("writes a module: %s, want %s (%v)", moduleState(pv.WritesModule), c.want, err)
			}
		})
	}
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
