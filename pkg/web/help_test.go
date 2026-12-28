package web

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/i18n"
	"github.com/gin-gonic/gin"
)

func helpTemplates(t *testing.T) *template.Template {
	t.Helper()
	tmpl := template.New("").Funcs(templateFuncs())
	return template.Must(tmpl.ParseGlob("../../web/templates/*.html"))
}

// A page's topbar links to its docs page, titled in the panel's language.
func TestHelpLinkOnPage(t *testing.T) {
	if err := i18n.Load("../../web/locales"); err != nil {
		t.Fatal(err)
	}
	s := &Server{sessions: newSessionStore()}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.SetHTMLTemplate(helpTemplates(t))
	r.Use(s.languageMiddleware())
	r.GET("/tools", s.handleTools)
	r.GET("/clients", s.handleClientsPage)
	for _, page := range []string{"tools", "clients"} {
		for lang, title := range map[string]string{"pl": "Pomoc", "en": "Help"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+page+"?lang="+lang, nil))
			want := `href="` + helpURL(page+".html") + `" target="_blank" rel="noopener" title="` + title + `"`
			if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
				t.Errorf("%s %s: %d, %s missing", page, lang, w.Code, want)
			}
		}
	}
}

// Every page with a topbar has a docs entry and shows it; every entry is a page.
func TestHelpLinkEveryTopbar(t *testing.T) {
	files, _ := filepath.Glob("../../web/templates/*.html")
	for _, f := range files {
		name := filepath.Base(f)
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if name == "base.html" || !strings.Contains(string(b), `class="topbar"`) {
			continue
		}
		if !strings.Contains(string(b), `{{template "help" .}}`) {
			t.Errorf("%s: no help link in the topbar", name)
		}
		if helpPages[name] == "" {
			t.Errorf("%s: no docs page", name)
		}
	}
	for name := range helpPages {
		if _, err := os.Stat("../../web/templates/" + name); err != nil {
			t.Errorf("%s: no such page", name)
		}
	}
}

// A page without a docs entry shows no icon.
func TestHelpLinkUnmapped(t *testing.T) {
	var b strings.Builder
	if err := helpTemplates(t).ExecuteTemplate(&b, "help", gin.H{"helpURL": helpURL("nope.html")}); err != nil {
		t.Fatal(err)
	}
	if b.String() != "" {
		t.Errorf("got %q", b.String())
	}
}
