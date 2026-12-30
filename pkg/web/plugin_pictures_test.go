package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/gin-gonic/gin"
)

// Only a picture of the available list is served, and only the file the index names.
func TestPluginPicture(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\nrest"
	sum := func(b string) string { s := sha256.Sum256([]byte(b)); return hex.EncodeToString(s[:]) }
	big := png + strings.Repeat("x", plugins.MaxPictureSize)
	other := strings.Repeat("0", 64)
	files := map[string]string{"/plugins/a/s/ok.png": png, "/plugins/a/changed.png": png, "/plugins/b/html.png": "<html>", "/plugins/b/big.png": big}
	index := fmt.Sprintf(`{"namespace":"jan","plugins":[
		{"id":"a","version":"1.0.0","path":"plugins/a","screenshots":[{"file":"s/ok.png","sha256":"%s"},{"file":"changed.png","sha256":"%s"}]},
		{"id":"b","version":"1.0.0","path":"plugins/b","screenshots":[{"file":"html.png","sha256":"%s"},{"file":"big.png","sha256":"%s"}]}]}`,
		sum(png), other, sum("<html>"), sum(big))
	repo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/plugins.json" {
			_, _ = w.Write([]byte(index))
		} else if b, ok := files[r.URL.Path]; ok {
			_, _ = w.Write([]byte(b))
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(repo.Close)
	dir := t.TempDir()
	if err := writeTestConfig(dir, &config.VCLUConfig{Plugins: &config.VCLUPluginsConfig{Repositories: []config.PluginRepository{
		{Name: "test", URL: repo.URL, Enabled: true}}}}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	s := &Server{serverDir: dir}
	r := gin.New()
	r.GET("/available", s.handlePluginsAPIAvailable)
	r.GET("/pictures/:sha256", s.handlePluginPicture)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if w := get("/pictures/" + sum(png)); w.Code != http.StatusNotFound {
		t.Errorf("before the list: %d", w.Code)
	}
	if w := get("/available"); !strings.Contains(w.Body.String(), sum(png)) {
		t.Fatalf("the list has no pictures: %s", w.Body)
	}
	w := get("/pictures/" + sum(png))
	if w.Code != http.StatusOK || w.Body.String() != png || w.Header().Get("Content-Type") != "image/png" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("picture: %d %v", w.Code, w.Header())
	}
	for name, sha := range map[string]string{"another file": other, "not an image": sum("<html>"), "too large": sum(big)} {
		if w := get("/pictures/" + sha); w.Code != http.StatusBadGateway {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}
