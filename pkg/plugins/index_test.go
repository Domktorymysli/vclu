package plugins

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A repository that is one plugin: plugin.json and init.lua at its root, no plugins.json.
func TestSinglePluginRepository(t *testing.T) {
	for _, c := range []struct {
		name, manifestID, wantNamespace string
	}{
		{"namespace from the owner", "blebox", "jan-k"},
		{"namespace from the manifest", "@jan/blebox", "jan"},
	} {
		t.Run(c.name, func(t *testing.T) {
			loader, tmpDir := newTestLoader(t)
			ts := newTestServer(map[string]string{
				"/Jan-K/vclu-blebox/main/plugin.json": `{"id":"` + c.manifestID + `","name":"BleBox","version":"0.2.0","tags":["relay"],"files":["init.lua","README.md"]}`,
				"/Jan-K/vclu-blebox/main/init.lua":    `return Plugin:new("blebox", {})`,
				"/Jan-K/vclu-blebox/main/README.md":   `# BleBox`,
			})
			defer ts.Close()
			loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
			repo := configRepo("blebox", "https://github.com/Jan-K/vclu-blebox")

			index, err := loader.FetchRepositoryIndex(repo)
			if err != nil {
				t.Fatalf("index: %v", err)
			}
			if index.Namespace != c.wantNamespace || len(index.Plugins) != 1 || index.Plugins[0].ID != "blebox" ||
				index.Plugins[0].Version != "0.2.0" || index.Plugins[0].Path != "" || index.Plugins[0].Categories[0] != "relay" {
				t.Fatalf("index: %+v", index)
			}

			id := "@" + c.wantNamespace + "/blebox"
			if err := loader.DownloadPlugin(repo, id); err != nil {
				t.Fatalf("download: %v", err)
			}
			dir := filepath.Join(tmpDir, "plugins", safePluginDir(id), "latest")
			for _, f := range []string{"plugin.json", "init.lua", "README.md"} {
				if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
					t.Errorf("%s: %v", f, err)
				}
			}
		})
	}
}

func TestSinglePluginRepositoryRefused(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"neither file":     {},
		"invalid id":       {"/jan/foo/main/plugin.json": `{"id":"Blebox--x","version":"1.0.0"}`},
		"broken manifest":  {"/jan/foo/main/plugin.json": `{"id":`},
		"plugins.json 500": {"/jan/foo/main/plugin.json": `{"id":"foo","version":"1.0.0"}`, "500": ""},
	} {
		t.Run(name, func(t *testing.T) {
			loader, _ := newTestLoader(t)
			var ts = newTestServer(files)
			if _, ok := files["500"]; ok {
				ts.Close()
				ts = newStatusServer(http.StatusInternalServerError)
			}
			defer ts.Close()
			loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
			if _, err := loader.FetchRepositoryIndex(configRepo("x", "https://github.com/jan/foo")); err == nil {
				t.Error("index accepted")
			}
		})
	}
}

func newStatusServer(code int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
}

func TestRepoFilePath(t *testing.T) {
	if got := RepoFilePath("", "plugin.json"); got != "plugin.json" {
		t.Errorf("root: %s", got)
	}
	if got := RepoFilePath("plugins/x/", "README.md"); got != "plugins/x/README.md" {
		t.Errorf("dir: %s", got)
	}
	if !strings.HasSuffix(DefaultResolver("https://github.com/a/b").RawFileURL("https://github.com/a/b", "", RepoFilePath("", "plugin.json")), "/main/plugin.json") {
		t.Error("raw URL of a root file")
	}
}

// The index comes from the commit main is on, not the branch, which raw.githubusercontent.com
// keeps for minutes; a plugin without a tag is downloaded from that commit too.
func TestIndexFromHeadCommit(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	index := func(v string) string {
		return `{"version":1,"name":"Jan","namespace":"jan","plugins":[{"id":"foo","name":"Foo","version":"` + v + `","path":"foo"}]}`
	}
	files := map[string]string{
		"/jan/plugins/main/plugins.json":           index("1.0.0"),
		"/jan/plugins/main/foo/plugin.json":        `{"id":"foo","version":"1.0.0","files":["init.lua"]}`,
		"/jan/plugins/main/foo/init.lua":           `-- 1.0.0`,
		"/jan/plugins/" + sha + "/plugins.json":    index("1.1.0"),
		"/jan/plugins/" + sha + "/foo/plugin.json": `{"id":"foo","version":"1.1.0","files":["init.lua"]}`,
		"/jan/plugins/" + sha + "/foo/init.lua":    `-- 1.1.0`,
	}
	for _, c := range []struct {
		name, answer, wantVersion, wantRef string
		status                             int
	}{
		{"commit", sha, "1.1.0", sha, http.StatusOK},
		{"rate limit", "", "1.0.0", "", http.StatusForbidden},
		{"not a commit", "main", "1.0.0", "", http.StatusOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			forgetHeads(t)
			loader, tmpDir := newTestLoader(t)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/repos/jan/plugins/commits/main" {
					if r.Header.Get("Accept") != "application/vnd.github.sha" {
						w.WriteHeader(http.StatusNotAcceptable)
						return
					}
					w.WriteHeader(c.status)
					_, _ = w.Write([]byte(c.answer))
					return
				}
				content, ok := files[r.URL.Path]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte(content))
			}))
			defer ts.Close()
			loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
			repo := configRepo("jan", "https://github.com/jan/plugins")

			idx, err := loader.FetchRepositoryIndex(repo)
			if err != nil {
				t.Fatalf("index: %v", err)
			}
			if idx.Plugins[0].Version != c.wantVersion || idx.Ref != c.wantRef {
				t.Fatalf("index: version %s ref %q, want %s %q", idx.Plugins[0].Version, idx.Ref, c.wantVersion, c.wantRef)
			}
			pv, err := loader.PreviewPermissions(repo, "@jan/foo")
			if err != nil || pv.Version != c.wantVersion {
				t.Fatalf("preview: %+v %v", pv, err)
			}
			if err := loader.DownloadPlugin(repo, "@jan/foo"); err != nil {
				t.Fatalf("download: %v", err)
			}
			got, _ := os.ReadFile(filepath.Join(tmpDir, "plugins", safePluginDir("@jan/foo"), "latest", "init.lua"))
			if string(got) != "-- "+c.wantVersion {
				t.Fatalf("init.lua %q, want %s", got, c.wantVersion)
			}
		})
	}
}

func forgetHeads(t *testing.T) {
	t.Helper()
	clear := func() { headsMu.Lock(); heads = map[string]knownHead{}; headsMu.Unlock() }
	clear()
	t.Cleanup(clear)
}

// A tag that cannot be read falls back to the index's commit, not main; a commit raw does not
// serve yet reads main; a commit GitHub named is kept when it stops answering.
func TestHeadCommitFallbacks(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	files := map[string]string{
		"/jan/plugins/main/plugins.json":           `{"version":1,"namespace":"jan","plugins":[{"id":"foo","version":"1.0.0","path":"foo"}]}`,
		"/jan/plugins/" + sha + "/plugins.json":    `{"version":1,"namespace":"jan","plugins":[{"id":"foo","version":"1.1.0","path":"foo","tag":"foo-v1.1.0"}]}`,
		"/jan/plugins/" + sha + "/foo/plugin.json": `{"id":"foo","version":"1.1.0","files":["init.lua"]}`,
		"/jan/plugins/" + sha + "/foo/init.lua":    `-- 1.1.0`,
		"/jan/plugins/main/foo/plugin.json":        `{"id":"foo","version":"1.0.0","files":["init.lua"]}`,
		"/jan/plugins/main/foo/init.lua":           `-- 1.0.0`,
	}
	status, answer := http.StatusOK, sha
	asked := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/jan/plugins/commits/main" {
			asked++
			w.WriteHeader(status)
			_, _ = w.Write([]byte(answer))
			return
		}
		content, ok := files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	defer ts.Close()
	repo := configRepo("jan", "https://github.com/jan/plugins")

	t.Run("tag falls back to the commit", func(t *testing.T) {
		forgetHeads(t)
		loader, tmpDir := newTestLoader(t)
		loader.httpClient = &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
		if err := loader.DownloadPlugin(repo, "@jan/foo"); err != nil {
			t.Fatalf("download: %v", err)
		}
		got, _ := os.ReadFile(filepath.Join(tmpDir, "plugins", safePluginDir("@jan/foo"), "1.1.0", "init.lua"))
		if string(got) != "-- 1.1.0" {
			t.Fatalf("init.lua %q, want 1.1.0 from the commit", got)
		}
	})
	t.Run("kept while GitHub does not answer", func(t *testing.T) {
		forgetHeads(t)
		client := &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
		status, answer, asked = http.StatusOK, sha, 0
		if ref := headCommit(context.Background(), client, repo.URL); ref != sha {
			t.Fatalf("first: %q", ref)
		}
		if ref := headCommit(context.Background(), client, repo.URL); ref != sha || asked != 1 {
			t.Fatalf("within headFresh: %q, asked %d times, want once", ref, asked)
		}
		headsMu.Lock()
		heads["jan/plugins"] = knownHead{sha: sha, at: time.Now().Add(-headFresh)}
		headsMu.Unlock()
		status = http.StatusForbidden
		if ref := headCommit(context.Background(), client, repo.URL); ref != sha || asked != 2 {
			t.Fatalf("refused: %q, asked %d times, want the known commit", ref, asked)
		}
		headsMu.Lock()
		heads["jan/plugins"] = knownHead{sha: sha, at: time.Now().Add(-headKeep)}
		headsMu.Unlock()
		if ref := headCommit(context.Background(), client, repo.URL); ref != "" {
			t.Fatalf("refused after headKeep: %q, want main", ref)
		}
	})
	t.Run("commit raw does not serve yet", func(t *testing.T) {
		forgetHeads(t)
		status, answer = http.StatusOK, "fedcba9876543210fedcba9876543210fedcba98"
		idx, err := FetchIndex(&http.Client{Transport: &redirectTransport{targetURL: ts.URL}}, repo)
		if err != nil || idx.Ref != "" || idx.Plugins[0].Version != "1.0.0" {
			t.Fatalf("index %+v %v, want main's", idx, err)
		}
	})
}

func TestHeadCommitOnlyGitHub(t *testing.T) {
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer ts.Close()
	client := &http.Client{Transport: &redirectTransport{targetURL: ts.URL}}
	for _, u := range []string{"https://example.com/jan/plugins", "https://github.com/jan", "https://gitlab.com/jan/plugins", "https://github.com.evil.pl/jan/plugins"} {
		if ref := headCommit(context.Background(), client, u); ref != "" || called {
			t.Errorf("%s: ref %q, asked %v", u, ref, called)
		}
	}
}
