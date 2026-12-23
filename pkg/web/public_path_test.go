package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/gin-gonic/gin"
)

// Without a login only the public paths and those under them pass; a page whose address
// merely starts like one (the MCP page and /mcp) needs the login.
func TestAuthPublicPathsExact(t *testing.T) {
	dir := t.TempDir()
	hash, _ := config.HashPassword("secret")
	if err := writeTestConfig(dir, &config.VCLUConfig{Auth: &config.VCLUAuthConfig{Username: "u", PasswordHash: hash}}); err != nil {
		t.Fatal(err)
	}
	s := &Server{serverDir: dir, sessions: newSessionStore()}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(s.authMiddleware())
	ok := func(c *gin.Context) { c.String(http.StatusOK, "in") }
	for _, p := range []string{"/mcp", "/mcp/.well-known/oauth-protected-resource", "/mcp-dashboard", "/login", "/loginx", "/api/health", "/api/healthx", "/d/x"} {
		r.GET(p, ok)
	}
	for path, open := range map[string]bool{
		"/mcp": true, "/mcp/.well-known/oauth-protected-resource": true, "/login": true, "/api/health": true, "/d/x": true,
		"/mcp-dashboard": false, "/loginx": false, "/api/healthx": false,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if got := w.Code == http.StatusOK && w.Body.String() == "in"; got != open {
			t.Errorf("%s without a login: %d %q, want open %v", path, w.Code, w.Body.String(), open)
		}
	}
}
