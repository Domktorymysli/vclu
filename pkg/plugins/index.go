package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
)

var errNoFile = errors.New("not found")

// MaxIndexSize bounds a repository's plugins.json (and a root plugin.json).
const MaxIndexSize = 2 << 20

// FetchIndex reads a repository's plugins.json. A repository without it and with a
// plugin.json at its root is one plugin, listed as an index of one.
func FetchIndex(client *http.Client, repo config.PluginRepository) (*RepositoryIndex, error) {
	return FetchIndexCtx(context.Background(), client, repo)
}

// FetchIndexCtx is FetchIndex stopped by ctx.
func FetchIndexCtx(ctx context.Context, client *http.Client, repo config.PluginRepository) (*RepositoryIndex, error) {
	ref := headCommit(ctx, client, repo.URL)
	index, err := fetchIndexAt(ctx, client, repo, ref)
	if ref != "" && errors.Is(err, errNoIndex) {
		// a commit raw.githubusercontent.com does not know yet
		index, err = fetchIndexAt(ctx, client, repo, "")
	}
	return index, err
}

var errNoIndex = errors.New("no plugins.json or plugin.json in the repository")

func fetchIndexAt(ctx context.Context, client *http.Client, repo config.PluginRepository, ref string) (*RepositoryIndex, error) {
	resolver := DefaultResolver(repo.URL)
	body, err := fetchRepoFile(ctx, client, resolver.RawFileURL(repo.URL, ref, "plugins.json"))
	if errors.Is(err, errNoFile) {
		manifestBody, merr := fetchRepoFile(ctx, client, resolver.RawFileURL(repo.URL, ref, "plugin.json"))
		if merr == nil {
			index, err := singlePluginIndex(repo.URL, manifestBody)
			if index != nil {
				index.Ref = ref
			}
			return index, err
		}
		if !errors.Is(merr, errNoFile) {
			return nil, merr
		}
		return nil, errNoIndex
	}
	if err != nil {
		return nil, err
	}
	var index RepositoryIndex
	if err := json.Unmarshal(body, &index); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	index.Ref = ref
	return &index, nil
}

const githubAPI = "https://api.github.com"

var commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// heads: the last commit GitHub named per repository. Asked again after headFresh; when
// GitHub does not answer, kept for headKeep, so the list does not go back to main's old copy.
var (
	headsMu sync.Mutex
	heads   = map[string]knownHead{}
)

type knownHead struct {
	sha string
	at  time.Time
}

const (
	headFresh = 30 * time.Second
	headKeep  = 15 * time.Minute
)

// headCommit is the commit main of a GitHub repository is on: raw.githubusercontent.com
// keeps a branch's files for 5 minutes or more, a commit's do not change. "" when GitHub
// does not say (not GitHub, 60 requests an hour used up, offline): main is read as before.
func headCommit(ctx context.Context, client *http.Client, repoURL string) string {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
		return ""
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	key := strings.ToLower(parts[0] + "/" + parts[1])
	headsMu.Lock()
	known := heads[key]
	headsMu.Unlock()
	if known.sha != "" && time.Since(known.at) < headFresh {
		return known.sha
	}
	if sha := askHeadCommit(ctx, client, parts[0], parts[1]); sha != "" {
		headsMu.Lock()
		heads[key] = knownHead{sha: sha, at: time.Now()}
		headsMu.Unlock()
		return sha
	}
	if known.sha != "" && time.Since(known.at) < headKeep {
		return known.sha
	}
	return ""
}

func askHeadCommit(ctx context.Context, client *http.Client, owner, repo string) string {
	// a short wait: without an answer the list is still read from main
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		githubAPI+"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/commits/main", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github.sha")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if sha := strings.TrimSpace(string(body)); commitRe.MatchString(sha) {
		return sha
	}
	return ""
}

func fetchRepoFile(ctx context.Context, client *http.Client, fileURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch repository: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch repository: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNoFile
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxIndexSize+1))
	if err == nil && len(body) > MaxIndexSize {
		err = fmt.Errorf("larger than %d bytes", MaxIndexSize)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	return body, nil
}

// singlePluginIndex: the namespace is the manifest's ("@jan/foo") or else the
// repository owner's (github.com/Jan/foo -> "jan").
func singlePluginIndex(repoURL string, manifestBody []byte) (*RepositoryIndex, error) {
	var m PluginManifest
	if err := json.Unmarshal(manifestBody, &m); err != nil {
		return nil, fmt.Errorf("invalid plugin.json: %w", err)
	}
	namespace, shortID := parseFullId(m.ID)
	if namespace == "" {
		namespace = repoOwner(repoURL)
	}
	if !validPluginID("@" + namespace + "/" + shortID) {
		return nil, fmt.Errorf("plugin.json: id %q in namespace %q is not a valid plugin id", m.ID, namespace)
	}
	return &RepositoryIndex{
		Version:     1,
		Name:        m.Name.In("pl"),
		Namespace:   namespace,
		Description: m.Description.In("pl"),
		Author:      m.Author,
		URL:         repoURL,
		Plugins: []PluginListing{{
			ID:          shortID,
			Name:        m.Name.In("pl"),
			Version:     m.Version,
			Description: m.Description.In("pl"),
			Author:      m.Author,
			Categories:  m.Tags,
			Category:    m.Category,
		}},
	}, nil
}

// repoOwner: the first path segment of the repository URL, lower case
func repoOwner(repoURL string) string {
	u, err := url.Parse(strings.TrimSpace(repoURL))
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return strings.ToLower(parts[0])
}

// RepoFilePath joins a plugin's directory in the repository and a file in it; a
// plugin at the repository root has no directory.
func RepoFilePath(dir, file string) string {
	if dir == "" {
		return file
	}
	return strings.TrimSuffix(dir, "/") + "/" + file
}
