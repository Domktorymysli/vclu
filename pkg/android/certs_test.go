package android

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCerts(t *testing.T) {
	t.Setenv("SSL_CERT_FILE", "")
	t.Setenv("SSL_CERT_DIR", "")
	dir := t.TempDir()
	bundle := filepath.Join(dir, "cert.pem")
	store := filepath.Join(dir, "cacerts")
	missing := filepath.Join(dir, "missing")
	os.WriteFile(bundle, []byte("x"), 0o644)
	os.Mkdir(store, 0o755)

	cases := []struct {
		name          string
		linux         []string
		bundle, store string
		env, path     string
	}{
		{"linux path present", []string{missing, store}, bundle, store, "", ""},
		{"termux bundle", []string{missing}, bundle, store, "SSL_CERT_FILE", bundle},
		{"android store", []string{missing}, missing, store, "SSL_CERT_DIR", store},
		{"nothing", []string{missing}, missing, missing, "", ""},
	}
	for _, c := range cases {
		env, path := Certs(c.linux, c.bundle, c.store)
		if env != c.env || path != c.path {
			t.Errorf("%s: got %q=%q, want %q=%q", c.name, env, path, c.env, c.path)
		}
	}

	t.Setenv("SSL_CERT_DIR", "/mine")
	if env, _ := Certs([]string{missing}, bundle, store); env != "" {
		t.Errorf("a variable set by the user is overridden with %s", env)
	}
}
