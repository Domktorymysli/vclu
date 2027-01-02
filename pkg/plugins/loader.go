package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/luastr"
)

// LuaExecutor interface for executing Lua scripts
type LuaExecutor interface {
	Execute(script string) (string, error)
}

// executeAsPlugin runs plugin start-up code as plugin:<id>: pollers and
// timers it creates change state as that plugin.
func (l *Loader) executeAsPlugin(pluginID, script string) (string, error) {
	if ce, ok := l.luaExecutor.(interface {
		ExecuteAs(origin, actor, correlationID, script string) (string, error)
	}); ok {
		return ce.ExecuteAs("system", "plugin:"+pluginID, "", script)
	}
	return l.luaExecutor.Execute(script)
}

// PluginManifest represents plugin.json structure (manifest.go reads it)
type PluginManifest struct {
	ID           string              `json:"id"`
	Name         LocalText           `json:"name"`
	Version      string              `json:"version"`
	Description  LocalText           `json:"description"`
	Author       string              `json:"author"`
	Homepage     string              `json:"homepage,omitempty"`
	License      string              `json:"license,omitempty"`
	Tags         []string            `json:"tags,omitempty"`
	Category     Category            `json:"category,omitempty"` // the store's section, see Categories
	Dependencies []string            `json:"dependencies,omitempty"`
	ConfigSchema []ConfigFieldSchema `json:"configSchema,omitempty"`
	Docs         []PluginDoc         `json:"docs,omitempty"`
	Files        []string            `json:"files,omitempty"` // Additional files to download (default: ["init.lua"])
	API          int                 `json:"api,omitempty"`   // plugin API version; 0 = 1
	Permissions  *Permissions        `json:"permissions,omitempty"`
	Requires     *ManifestRequires   `json:"requires,omitempty"`
	Form         string              `json:"form,omitempty"` // the wizard's form file, next to plugin.json
	// Dashboards the plugin builds with plugin:dashboard; access is the user's (dashboards.go)
	Dashboards ManifestDashboards `json:"dashboards,omitempty"`
	// Actions agents and voice call (plugin:action names one of them)
	Actions ManifestActions `json:"actions,omitempty"`
	// Panel: its page under Integracje, drawn by the panel from one of its dashboards (panel.go)
	Panel *ManifestPanel `json:"panel,omitempty"`

	unknownKeys []string
}

// PluginDoc represents a documentation file in plugin.json
type PluginDoc struct {
	Title string `json:"title"`
	File  string `json:"file"`
}

// ConfigFieldSchema represents a configuration field schema
type ConfigFieldSchema struct {
	Key         string `json:"key"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
}

// RepositoryIndex represents plugins.json from a repository
type RepositoryIndex struct {
	Version     int             `json:"version"`
	Name        string          `json:"name"`
	Namespace   string          `json:"namespace,omitempty"`
	Description string          `json:"description"`
	Author      string          `json:"author,omitempty"`
	URL         string          `json:"url"`
	Plugins     []PluginListing `json:"plugins"`
	// Ref: the commit the index was read from, "" for main; files without a tag come from it
	Ref string `json:"-"`
}

// PluginListing represents a plugin entry in the repository index
type PluginListing struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Path        string   `json:"path"`
	Categories  []string `json:"tags,omitempty"` // JSON: "tags" (search tags, not git tags)
	Category    Category `json:"category,omitempty"`
	GitTag      string   `json:"tag,omitempty"` // JSON: "tag" (git tag for immutable download)
	// SHA256: file name -> hex digest of each file the version downloads, plugin.json too
	SHA256 map[string]string `json:"sha256,omitempty"`
}

// LockEntry represents a single plugin entry in the lock file
type LockEntry struct {
	Version  string `json:"version"`
	GitTag   string `json:"gitTag,omitempty"`
	Path     string `json:"path"`
	LockedAt string `json:"lockedAt"`
}

// LockFile maps plugin fullId to its lock entry
type LockFile map[string]LockEntry

// parseFullId parses a fullId like "@vclu/weather" into namespace and short id
// Returns (namespace, shortId). If not a fullId, returns ("", fullId)
func parseFullId(fullId string) (namespace, shortId string) {
	if strings.HasPrefix(fullId, "@") {
		parts := strings.SplitN(strings.TrimPrefix(fullId, "@"), "/", 2)
		if len(parts) == 2 {
			return parts[0], parts[1]
		}
	}
	return "", fullId
}

// safePluginDir converts fullId to safe directory name
// "@vclu/weather" -> "vclu--weather"
func safePluginDir(fullId string) string {
	namespace, shortId := parseFullId(fullId)
	if namespace != "" {
		return namespace + "--" + shortId
	}
	return shortId
}

// pathNameRe: one path segment from a repository (namespace, id, version, file name)
var pathNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// validPathName: a repository is not trusted, its names never leave the plugins directory
func validPathName(name string) bool {
	return pathNameRe.MatchString(name) && !strings.Contains(name, "..")
}

// idPartRe: a namespace or short id. Lower case and no "--" or edge "-", so the
// directory and KV file names ("ns--id") of two ids never meet, also on a
// case-insensitive file system.
var idPartRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]*[a-z0-9])?$`)

func validIDPart(part string) bool {
	return idPartRe.MatchString(part) && !strings.Contains(part, "--") && !strings.Contains(part, "..")
}

// polishLetters keep a Polish repository name readable as a namespace ("Łódź" -> "lodz").
var polishLetters = strings.NewReplacer("ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z")

// NamespaceFromName makes a repository's display name a namespace: "Community Repo" ->
// "community-repo", for a repository whose index names none. A name with nothing usable
// gets "repo-" and a hash of the name.
func NamespaceFromName(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range polishLetters.Replace(strings.ToLower(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	if ns := strings.TrimRight(b.String(), "-"); validIDPart(ns) {
		return ns
	}
	sum := sha256.Sum256([]byte(name))
	return "repo-" + hex.EncodeToString(sum[:4])
}

// ValidPluginID: lower case namespace and id, see validIDPart.
func ValidPluginID(pluginID string) bool { return validPluginID(pluginID) }

func validPluginID(pluginID string) bool {
	namespace, shortId := parseFullId(pluginID)
	if strings.HasPrefix(pluginID, "@") && namespace == "" {
		return false
	}
	return (namespace == "" || validIDPart(namespace)) && validIDPart(shortId)
}

// insidePluginsDir: dir is under the plugins directory, not the directory itself
func (l *Loader) insidePluginsDir(dir string) bool {
	rel, err := filepath.Rel(l.pluginsDir, dir)
	return err == nil && rel != "." && !filepath.IsAbs(rel) &&
		rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// LoadedPlugin represents a plugin that's been loaded into memory
type LoadedPlugin struct {
	Manifest  PluginManifest
	Config    map[string]interface{}
	Enabled   bool
	LocalPath string // Path to downloaded plugin files
}

// Loader manages plugin loading and lifecycle
type Loader struct {
	serverDir   string
	pluginsDir  string
	httpClient  *http.Client
	luaExecutor LuaExecutor
	loadedMu    sync.RWMutex // loaded: the web handlers and a suspension change it off the run loop
	loaded      map[string]*LoadedPlugin

	// updateRetry: when a plugin's files may be updated again (pluginID|config|disk); a failed
	// or pointless check is not repeated on every reload (offline, repository behind)
	updateMu    sync.Mutex
	updateRetry map[string]time.Time

	// suspended: plugins over their time limit too often (pkg/lua plugin_budget.go), off
	// until the user turns them on; not kept across a restart
	suspendMu sync.Mutex
	suspended map[string]bool
}

// updateRetryAfter: how long a failed or pointless update check is not repeated
const updateRetryAfter = 30 * time.Minute

// errNotNewer: the repository has no version newer than the files on disk
var errNotNewer = fmt.Errorf("the repository has no newer version")

// NewLoader creates a new plugin loader
func NewLoader(serverDir string) *Loader {
	pluginsDir := filepath.Join(serverDir, "plugins")

	// Ensure plugins directory exists
	if err := os.MkdirAll(pluginsDir, 0755); err != nil {
		log.Printf("Warning: Failed to create plugins directory: %v", err)
	}

	return &Loader{
		serverDir:  serverDir,
		pluginsDir: pluginsDir,
		httpClient: &http.Client{Timeout: 30 * time.Second},
		loaded:     make(map[string]*LoadedPlugin),
		suspended:  make(map[string]bool),
	}
}

// Suspend unloads a plugin that went over its time limit too often and keeps it off,
// reloads included, until Resume.
func (l *Loader) Suspend(pluginID string) {
	l.suspendMu.Lock()
	l.suspended[pluginID] = true
	l.suspendMu.Unlock()
	if l.IsLoaded(pluginID) {
		_ = l.UnloadPlugin(pluginID)
	}
}

// Resume lets a suspended plugin load again; loading it is the caller's.
func (l *Loader) Resume(pluginID string) {
	l.suspendMu.Lock()
	delete(l.suspended, pluginID)
	l.suspendMu.Unlock()
}

// IsSuspended: the plugin is off for going over its time limit.
func (l *Loader) IsSuspended(pluginID string) bool {
	l.suspendMu.Lock()
	defer l.suspendMu.Unlock()
	return l.suspended[pluginID]
}

// SetLuaExecutor sets the Lua executor for running plugin code
func (l *Loader) SetLuaExecutor(executor LuaExecutor) {
	l.luaExecutor = executor
}

// FetchRepositoryIndex fetches plugins.json (or a root plugin.json) from a repository URL
func (l *Loader) FetchRepositoryIndex(repo config.PluginRepository) (*RepositoryIndex, error) {
	return FetchIndex(l.httpClient, repo)
}

// downloadMu serialises downloads: the panel and the runtime each have a Loader on one
// plugins dir, sharing the .tmp- dirs and the lock file.
var downloadMu sync.Mutex

// DownloadPlugin downloads a plugin from a repository
// pluginID can be fullId (@vclu/weather) or short id (weather)
func (l *Loader) DownloadPlugin(repo config.PluginRepository, pluginID string) error {
	return l.downloadPlugin(repo, pluginID, "", nil)
}

// DownloadPluginSeen downloads it only when its plugin API is still the one the user's
// confirmation showed and it writes a module only if that was shown (ErrChangedSincePreview
// otherwise); the installed version stays.
func (l *Loader) DownloadPluginSeen(repo config.PluginRepository, pluginID string, seen Seen) error {
	return l.downloadPlugin(repo, pluginID, "", &seen)
}

// ErrChangedSincePreview: the files to install are not what the confirmation showed.
var ErrChangedSincePreview = errors.New("changed since the confirmation")

// Preview: what a plugin's version asks for, before it is installed.
type Preview struct {
	Requested Permissions
	Version   string
	API       int // the plugin API of that version
	Actions   ManifestActions
	// Dashboards: those plugin.json announces, shown before installing
	Dashboards ManifestDashboards
	// RequiresVclu: the vclu version it needs (">=X.Y.Z"); NeedsNewer when this one is older
	RequiresVclu string
	NeedsNewer   bool
	// Form: that version's wizard (nil without one or unreadable), for the links it makes
	Form *Form
	// WritesModule: its form has "code": true, a module that runs outside the plugin's sandbox;
	// nil when the form could not be checked
	WritesModule *bool
}

// PreviewPermissions reads the plugin.json of the version the repository lists, from the
// same place a download takes it, and returns what the plugin asks for, so the user sees
// it before installing.
func (l *Loader) PreviewPermissions(repo config.PluginRepository, pluginID string) (Preview, error) {
	if !validPluginID(pluginID) {
		return Preview{}, fmt.Errorf("invalid plugin id %q", pluginID)
	}
	namespace, shortId := parseFullId(pluginID)
	index, err := l.FetchRepositoryIndex(repo)
	if err != nil {
		return Preview{}, fmt.Errorf("failed to fetch repository index: %w", err)
	}
	// a short id takes the namespace the repository gives, as installing does
	if namespace == "" {
		if namespace = index.Namespace; namespace == "" {
			namespace = NamespaceFromName(repo.Name)
		}
	}
	if !NamespaceAllowed(namespace, repo) {
		return Preview{}, fmt.Errorf("@%s/%s from %s: %w", namespace, shortId, repo.Name, ErrReservedNamespace)
	}
	var listing *PluginListing
	for i := range index.Plugins {
		if index.Plugins[i].ID == shortId {
			listing = &index.Plugins[i]
			break
		}
	}
	if listing == nil {
		return Preview{}, fmt.Errorf("plugin %s not found in repository", shortId)
	}
	resolver := DefaultResolver(repo.URL)
	get := func(tag, name string, limit int64) ([]byte, error) {
		url := strings.TrimSuffix(resolver.RawFileURL(repo.URL, tag, listing.Path), "/") + "/" + name
		resp, err := l.httpClient.Get(url)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%s: %w", name, errNoFile)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", name, resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, limit))
	}
	fetch := func(tag, name string, dst any) error {
		body, err := get(tag, name, 1<<20)
		if err != nil {
			return err
		}
		return json.Unmarshal(body, dst)
	}
	// a tag that cannot be read falls back to the index's commit (or main), as in downloadPlugin
	tag := listing.GitTag
	if tag == "" {
		tag = index.Ref
	}
	var m PluginManifest
	err = fetch(tag, "plugin.json", &m)
	if err != nil && listing.GitTag != "" {
		m, tag = PluginManifest{}, index.Ref
		err = fetch(tag, "plugin.json", &m)
	}
	if err != nil {
		return Preview{}, err
	}
	pv := Preview{Requested: requestedPermissions(m), Version: listing.Version, API: manifestAPI(m), Actions: m.Actions, Dashboards: m.Dashboards}
	if m.Requires != nil {
		pv.RequiresVclu = m.Requires.Vclu
	}
	// one fetch of the form: the module line and the links both come from the checked body
	var formBody []byte
	pv.WritesModule = previewWritesModule(repo, *listing, m.Form, func(name string) ([]byte, error) {
		body, err := get(tag, name, maxFormFile+1)
		formBody = body
		return body, err
	})
	pv.NeedsNewer = m.checkRequires() != nil
	if pv.WritesModule != nil && formBody != nil {
		pv.Form, _ = ParseForm(formBody)
	}
	return pv, nil
}

// previewWritesModule reads the form as the wizard will: "code": true writes a module, no form
// writes none; a form that cannot be read or differs from the index is unknown (nil).
func previewWritesModule(repo config.PluginRepository, listing PluginListing, name string, get func(string) ([]byte, error)) *bool {
	no := false
	if name == "" {
		return &no
	}
	if !validPathName(name) {
		return nil
	}
	body, err := get(name)
	if err != nil || len(body) > maxFormFile {
		return nil
	}
	if len(listing.SHA256) > 0 || IsOfficialRepo(repo) {
		if !sumMatches(listing.SHA256[name], body) {
			return nil
		}
	}
	form, err := ParseForm(body)
	if err != nil {
		return nil
	}
	return &form.Code
}

// downloadPlugin downloads the version the repository lists; with newerThan, only when that
// version is newer (errNotNewer otherwise), so an update never goes back; with seen, only
// what the confirmation showed (checkSeen).
func (l *Loader) downloadPlugin(repo config.PluginRepository, pluginID, newerThan string, seen *Seen) error {
	downloadMu.Lock()
	defer downloadMu.Unlock()

	if !validPluginID(pluginID) {
		return fmt.Errorf("invalid plugin id %q", pluginID)
	}
	// Parse fullId to get short id for repository lookup
	namespace, shortId := parseFullId(pluginID)
	if !NamespaceAllowed(namespace, repo) {
		return fmt.Errorf("%s from %s: %w", pluginID, repo.Name, ErrReservedNamespace)
	}

	// Fetch repository index
	index, err := l.FetchRepositoryIndex(repo)
	if err != nil {
		return fmt.Errorf("failed to fetch repository index: %w", err)
	}

	// Find plugin in index by short id
	var listing *PluginListing
	for i := range index.Plugins {
		if index.Plugins[i].ID == shortId {
			listing = &index.Plugins[i]
			break
		}
	}

	if listing == nil {
		return fmt.Errorf("plugin %s not found in repository", shortId)
	}
	if newerThan != "" {
		if cmp, ok := compareVersions(listing.Version, newerThan); !ok || cmp <= 0 {
			return fmt.Errorf("%w (repository %s, disk %s)", errNotNewer, listing.Version, newerThan)
		}
	}

	safeDir := safePluginDir(pluginID)
	// read before the lock moves to the new files
	floor, err := l.APIFloor(pluginID)
	if err != nil {
		return err
	}

	// Determine version subdir: tagged plugins get versioned dir, untagged get "latest"
	version := listing.Version
	if listing.GitTag == "" {
		version = "latest"
	}
	if !validPathName(version) {
		return fmt.Errorf("invalid version %q of %s", listing.Version, pluginID)
	}

	targetDir := filepath.Join(l.pluginsDir, safeDir, version)
	completeMarker := filepath.Join(targetDir, ".complete")

	lockEntry := LockEntry{
		Version: listing.Version,
		GitTag:  listing.GitTag,
		Path:    safeDir + "/" + version,
	}

	// The marker names the tag and the repository: the same id and version from another
	// repository (a fork, then back to official) is not the same files
	stamp := completeStamp(listing.GitTag, repo.URL)

	// Cache hit: immutable tag already downloaded from this repository
	if listing.GitTag != "" {
		if got, err := os.ReadFile(completeMarker); err == nil && string(got) == stamp && checkHashes(targetDir, *listing, repo) == nil {
			if err := checkAPIFloor(pluginID, filepath.Join(targetDir, "plugin.json"), floor); err != nil {
				return err
			}
			if err := checkSeen(pluginID, targetDir, seen); err != nil {
				return err
			}
			log.Printf("[PLUGINS] cached %s/%s, skipping download", safeDir, version)
			// The lock may still name an older dir (a lost lock write)
			if cur := l.ReadLockFile()[pluginID]; cur.Path != lockEntry.Path || cur.Version != lockEntry.Version {
				lockEntry.LockedAt = time.Now().Format(time.RFC3339)
				l.writeLockEntry(pluginID, lockEntry)
			}
			return nil
		}
	}

	// Download to temp dir for atomicity
	tmpDir := filepath.Join(l.pluginsDir, safeDir, ".tmp-"+version)
	os.RemoveAll(tmpDir) // clean up any previous failed attempt
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}

	resolver := DefaultResolver(repo.URL)

	// Try with git tag first, fallback to the index's commit (or main) on failure
	tag := listing.GitTag
	if tag == "" {
		tag = index.Ref
	}
	baseURL := strings.TrimSuffix(resolver.RawFileURL(repo.URL, tag, listing.Path), "/")
	dlErr := l.downloadAllFiles(baseURL, tmpDir, listing.SHA256)
	fromTag := dlErr == nil && listing.GitTag != ""
	if dlErr != nil && listing.GitTag != "" {
		log.Printf("[PLUGINS] WARNING: tag %s fetch failed (%v), retrying from main", listing.GitTag, dlErr)
		os.RemoveAll(tmpDir)
		if err := os.MkdirAll(tmpDir, 0755); err != nil {
			return fmt.Errorf("failed to create temp directory: %w", err)
		}
		baseURL = strings.TrimSuffix(resolver.RawFileURL(repo.URL, index.Ref, listing.Path), "/")
		dlErr = l.downloadAllFiles(baseURL, tmpDir, listing.SHA256)
	}
	if dlErr != nil {
		os.RemoveAll(tmpDir)
		return fmt.Errorf("failed to download plugin: %w", dlErr)
	}
	if err := checkHashes(tmpDir, *listing, repo); err != nil {
		_ = os.RemoveAll(tmpDir)
		return fmt.Errorf("%s %s: %w", pluginID, listing.Version, err)
	}
	// A manifest this vclu cannot read, or one for a newer plugin API, would not load: the
	// installed version stays
	if err := checkDownloadedManifest(filepath.Join(tmpDir, "plugin.json")); err != nil {
		_ = os.RemoveAll(tmpDir)
		return fmt.Errorf("%s %s: %w", pluginID, listing.Version, err)
	}
	if err := checkAPIFloor(pluginID, filepath.Join(tmpDir, "plugin.json"), floor); err != nil {
		_ = os.RemoveAll(tmpDir)
		return err
	}
	if err := checkSeen(pluginID, tmpDir, seen); err != nil {
		_ = os.RemoveAll(tmpDir)
		return err
	}

	// Atomic rename: tmp → target
	os.RemoveAll(targetDir) // remove incomplete previous attempt
	if err := os.Rename(tmpDir, targetDir); err != nil {
		os.RemoveAll(tmpDir)
		return fmt.Errorf("failed to finalize download: %w", err)
	}

	// Mark as complete (only files of the tag: untagged and those from main always re-download)
	if fromTag {
		if err := os.WriteFile(completeMarker, []byte(stamp), 0644); err != nil {
			log.Printf("[PLUGINS] WARNING: %s: no cache marker (%v), the next update downloads it again", pluginID, err)
		}
	}

	// Cleanup old versions (after successful download)
	l.cleanupOldVersions(filepath.Join(l.pluginsDir, safeDir), version, listing.Version)

	// Update lock file (after cleanup — lock never points to removed dir)
	lockEntry.LockedAt = time.Now().Format(time.RFC3339)
	l.writeLockEntry(pluginID, lockEntry)

	log.Printf("[PLUGINS] downloaded %s to %s", pluginID, targetDir)
	return nil
}

// maxPluginFile bounds one downloaded plugin file, maxPluginFiles how many plugin.json lists:
// a repository is not trusted with the disk.
const (
	maxPluginFile  = 4 << 20
	maxPluginFiles = 64
)

// downloadAllFiles downloads plugin.json and all files listed in the manifest
func (l *Loader) downloadAllFiles(baseURL, localDir string, sums map[string]string) error {
	// 1. Download plugin.json (always required)
	manifestURL := baseURL + "/plugin.json"
	manifestPath := filepath.Join(localDir, "plugin.json")
	if err := l.downloadFile(manifestURL, manifestPath); err != nil {
		return fmt.Errorf("failed to download plugin.json: %w", err)
	}

	// 2. Parse manifest to get file list; with digests, only the plugin.json they name
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to read plugin.json: %w", err)
	}
	if sums != nil && !sumMatches(sums["plugin.json"], manifestData) {
		return fmt.Errorf("%w: plugin.json", ErrHashMismatch)
	}

	var manifest PluginManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("failed to parse plugin.json: %w", err)
	}

	// 3. Get files to download (default: ["init.lua"])
	files := manifest.Files
	if len(files) == 0 {
		files = []string{"init.lua"}
	}
	if manifest.Form != "" && !slices.Contains(files, manifest.Form) {
		files = append(files, manifest.Form)
	}
	if len(files) > maxPluginFiles {
		return fmt.Errorf("plugin.json lists %d files, at most %d", len(files), maxPluginFiles)
	}

	// 4. Download all files from the list
	for _, filename := range files {
		if !validPathName(filename) {
			return fmt.Errorf("invalid file name %q in plugin.json", filename)
		}
		fileURL := baseURL + "/" + filename
		localPath := filepath.Join(localDir, filename)

		if err := l.downloadFile(fileURL, localPath); err != nil {
			return fmt.Errorf("failed to download %s: %w", filename, err)
		}
	}

	return nil
}

// cleanupOldVersions removes the version directories older than currentVersion, the version
// just downloaded into currentDir ("latest" for an untagged plugin)
func (l *Loader) cleanupOldVersions(pluginBaseDir, currentDir, currentVersion string) {
	if !l.insidePluginsDir(pluginBaseDir) {
		log.Printf("[PLUGINS] WARNING: %s is outside the plugins directory, not cleaned up", pluginBaseDir)
		return
	}
	entries, err := os.ReadDir(pluginBaseDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == currentDir || strings.HasPrefix(name, ".tmp-") {
			continue
		}
		// only what the new version replaces: never a newer version (installed by hand), never
		// a directory whose version cannot be compared; "latest" goes when a tagged one comes
		if cmp, ok := compareVersions(name, currentVersion); (!ok || cmp >= 0) && name != "latest" {
			continue
		}
		path := filepath.Join(pluginBaseDir, name)
		if err := os.RemoveAll(path); err != nil {
			log.Printf("[PLUGINS] WARNING: failed to clean up old version %s: %v", path, err)
		} else {
			log.Printf("[PLUGINS] cleaned up old version: %s", path)
		}
	}
}

// downloadFile downloads a file from URL to local path
func (l *Loader) downloadFile(url, localPath string) error {
	resp, err := l.httpClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(localPath)
	if err != nil {
		return err
	}
	defer out.Close()

	n, err := io.Copy(out, io.LimitReader(resp.Body, maxPluginFile+1))
	if err != nil {
		return err
	}
	if n > maxPluginFile {
		return fmt.Errorf("larger than %d bytes", maxPluginFile)
	}
	return nil
}

// resolvePluginDir returns the local directory for a plugin's files.
// Checks lock file first, then scans for versioned dirs, then falls back to flat dir.
func (l *Loader) resolvePluginDir(pluginID string) string {
	// an id from an older config may hold ../: a directory that does not exist, inside plugins/
	if !validPluginID(pluginID) {
		return filepath.Join(l.pluginsDir, ".invalid-id")
	}
	// 1. Check lock file
	lock := l.ReadLockFile()
	if entry, ok := lock[pluginID]; ok {
		dir := filepath.Join(l.pluginsDir, entry.Path)
		if !l.insidePluginsDir(dir) {
			log.Printf("[PLUGINS] WARNING: lock entry of %s points outside the plugins directory", pluginID)
		} else if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err == nil {
			return dir
		}
	}

	// 2. Scan for versioned subdirs with plugin.json
	safeDir := safePluginDir(pluginID)
	baseDir := filepath.Join(l.pluginsDir, safeDir)
	entries, err := os.ReadDir(baseDir)
	if err == nil {
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() > entries[j].Name()
		})
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".tmp-") {
				continue
			}
			dir := filepath.Join(baseDir, entry.Name())
			if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err == nil {
				return dir
			}
		}
	}

	// 3. Fallback: old flat directory (migration compat)
	return baseDir
}

// updateDue: no failed or pointless update check of key within updateRetryAfter
func (l *Loader) updateDue(key string) bool {
	l.updateMu.Lock()
	defer l.updateMu.Unlock()
	return time.Now().After(l.updateRetry[key])
}

func (l *Loader) updateLater(key string) {
	l.updateMu.Lock()
	defer l.updateMu.Unlock()
	if l.updateRetry == nil {
		l.updateRetry = make(map[string]time.Time)
	}
	l.updateRetry[key] = time.Now().Add(updateRetryAfter)
}

// CompareVersions is compareVersions, for the panel's update notices.
func CompareVersions(a, b string) (int, bool) { return compareVersions(a, b) }

// compareVersions compares dotted numeric versions ("1.4.0" < "1.10.0"); a part may have a
// suffix after its number ("2-beta"). ok is false when either is not such a version.
func compareVersions(a, b string) (int, bool) {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return 0, false
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

func versionParts(v string) ([]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" {
		return nil, false
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n, digits := 0, 0
		for _, c := range part {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
			digits++
		}
		if digits == 0 || digits > 9 { // more would overflow int on 32-bit
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// localVersion is the version of the plugin files in dir: the lock entry's, else the manifest's.
func (l *Loader) localVersion(pluginID, dir string) string {
	if entry, ok := l.ReadLockFile()[pluginID]; ok && filepath.Join(l.pluginsDir, entry.Path) == dir {
		return entry.Version
	}
	data, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return ""
	}
	var manifest PluginManifest
	if json.Unmarshal(data, &manifest) != nil {
		return ""
	}
	return manifest.Version
}

// Lock file operations

func (l *Loader) lockFilePath() string {
	return filepath.Join(l.pluginsDir, "plugins.lock.json")
}

// ReadLockFile reads the lock file from disk. Returns empty map on error.
func (l *Loader) ReadLockFile() LockFile {
	data, err := os.ReadFile(l.lockFilePath())
	if err != nil {
		return make(LockFile)
	}
	var lock LockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return make(LockFile)
	}
	return lock
}

// WriteLockFile atomically writes the full lock file to disk.
func (l *Loader) WriteLockFile(lock LockFile) {
	data, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		log.Printf("[PLUGINS] WARNING: failed to marshal lock file: %v", err)
		return
	}

	tmpPath := l.lockFilePath() + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		log.Printf("[PLUGINS] WARNING: failed to write lock file: %v", err)
		return
	}
	if err := os.Rename(tmpPath, l.lockFilePath()); err != nil {
		log.Printf("[PLUGINS] WARNING: failed to finalize lock file: %v", err)
		os.Remove(tmpPath)
	}
}

// writeLockEntry updates a single entry in the lock file
func (l *Loader) writeLockEntry(pluginID string, entry LockEntry) {
	lock := l.ReadLockFile()
	lock[pluginID] = entry
	l.WriteLockFile(lock)
}

// LoadPlugin loads a plugin from local directory in a sandbox
// pluginID is the fullId (e.g., "@vclu/weather")
func (l *Loader) LoadPlugin(pluginID string, pluginConfig map[string]interface{}) error {
	if l.luaExecutor == nil {
		return fmt.Errorf("Lua executor not set")
	}
	if l.IsSuspended(pluginID) {
		return fmt.Errorf("plugin %s is suspended: it went over its time limit too often; turn it on on the plugins page", pluginID)
	}
	// enabled again while running (a toggle sent twice): stopped first, with its cleanup
	if l.IsLoaded(pluginID) {
		_ = l.UnloadPlugin(pluginID)
	}

	localDir := l.resolvePluginDir(pluginID)

	// Read plugin manifest
	manifestPath := filepath.Join(localDir, "plugin.json")
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("failed to read plugin manifest: %w", err)
	}

	var manifest PluginManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("invalid plugin manifest: %w", err)
	}

	// Read init.lua
	initPath := filepath.Join(localDir, "init.lua")
	initCode, err := os.ReadFile(initPath)
	if err != nil {
		return fmt.Errorf("failed to read init.lua: %w", err)
	}

	api, err := l.checkAPI(pluginID, manifest)
	if err != nil {
		return err
	}
	// files replaced by hand with a version on a lower API do not run with fewer limits
	inst, ok, err := l.installedEntry(pluginID)
	if err != nil {
		return fmt.Errorf("plugin %s: %w", pluginID, err)
	}
	if ok {
		if inst.API > api {
			return APIDowngrade(pluginID, inst.API, api)
		}
		if inst.API < api {
			l.recordAPI(pluginID, api)
		}
	}
	if err := manifest.checkRequires(); err != nil {
		return fmt.Errorf("plugin %s: %w", pluginID, err)
	}
	if err := checkFormFile(localDir, manifest); err != nil {
		return fmt.Errorf("plugin %s: %w", pluginID, err)
	}
	if keys := manifest.UnknownKeys(); len(keys) > 0 {
		log.Printf("[PLUGINS] %s: plugin.json has keys this vclu does not read: %s", pluginID, strings.Join(keys, ", "))
	}

	// 1. Create sandbox for the plugin
	perms, limits, official, err := l.effectivePermissions(pluginID, manifest)
	if err != nil {
		return err
	}
	limitsJSON, _ := json.Marshal(limits)
	// declared dashboards by id, with their id at /d/ and the name they get unless the user's module renames them
	realIDs := l.giveDashboardIDs(pluginID, manifest.Dashboards)
	dashboards := map[string]map[string]string{}
	for _, d := range manifest.Dashboards {
		dashboards[d.ID] = map[string]string{"name": d.Name.In("pl"), "real": realIDs[d.ID]}
	}
	dashJSON, _ := json.Marshal(dashboards)
	// the ports the user allowed of those plugin.json lists; lan's nil: any port
	broadcastJSON, _ := json.Marshal(append([]int{}, perms.BroadcastPorts...))
	listenJSON, _ := json.Marshal(append([]int{}, perms.ListenPorts...))
	udpJSON, _ := json.Marshal(append([]int{}, perms.UDPPorts...))
	tcpJSON, _ := json.Marshal(append([]int{}, perms.TCPPorts...))
	lanJSON := []byte("null")
	if perms.LANPorts != nil {
		lanJSON, _ = json.Marshal(perms.LANPorts)
	}
	// the declared actions: those the user allowed run, the others wait
	actions := map[string]map[string]any{}
	for _, a := range manifest.Actions {
		actions[a.Name] = map[string]any{"description": a.Description, "params": a.Params, "confirm": a.Confirm,
			"allowed": slices.Contains(perms.Actions, a.Name)}
	}
	actionsJSON, _ := json.Marshal(actions)
	// asked for in plugin.json (on API 1: lan, mqtt, modbus) and not allowed by the user: its
	// error says where to allow it, not to declare it
	waiting := []string{}
	for _, name := range requestedPermissions(manifest).Names() {
		if !slices.Contains(perms.Names(), name) {
			waiting = append(waiting, name)
		}
	}
	waitingJSON, _ := json.Marshal(waiting)
	createSandboxScript := fmt.Sprintf(`PluginSandbox:create(%s, {api = %d, lan = %t, udp = %t, tcp = %t, mqtt = %t, modbus = %t, notify = %t, notifyChannel = %t, clu = %t, tftp = %t, serial = %t, official = %t, limits = JSON:decode(%s), dashboards = JSON:decode(%s), udpBroadcastPorts = JSON:decode(%s), udpListenPorts = JSON:decode(%s), udpPorts = JSON:decode(%s), tcpPorts = JSON:decode(%s), lanPorts = JSON:decode(%s), actions = JSON:decode(%s), waiting = JSON:decode(%s)})`,
		luastr.Quote(pluginID), api, perms.LAN, perms.UDP, perms.TCP, perms.MQTT, perms.Modbus, perms.Notify, perms.NotifyChannel, perms.CLU, perms.TFTP, perms.Serial, official, luastr.Quote(string(limitsJSON)), luastr.Quote(string(dashJSON)), luastr.Quote(string(broadcastJSON)), luastr.Quote(string(listenJSON)), luastr.Quote(string(udpJSON)), luastr.Quote(string(tcpJSON)), luastr.Quote(string(lanJSON)), luastr.Quote(string(actionsJSON)), luastr.Quote(string(waitingJSON)))
	if _, err := l.luaExecutor.Execute(createSandboxScript); err != nil {
		return fmt.Errorf("failed to create sandbox: %w", err)
	}

	// 2. Set plugin config in sandbox; the wizard's dashboards and actions steps are not the plugin's
	pluginConfig = withoutKey(withoutKey(pluginConfig, DashboardsKey), ActionsKey)
	configJSON, _ := json.Marshal(pluginConfig)
	setConfigScript := fmt.Sprintf(`PluginSandbox:setConfig(%s, JSON:decode(%s), %s)`,
		luastr.Quote(pluginID), luastr.Quote(string(configJSON)), luastr.Quote(localDir))
	if _, err := l.luaExecutor.Execute(setConfigScript); err != nil {
		return fmt.Errorf("failed to set plugin config: %w", err)
	}

	secrets, err := PluginSecrets(l.serverDir, pluginID)
	if err != nil {
		log.Printf("[PLUGINS] %s: secrets: %v", pluginID, err)
	}
	if len(secrets) > 0 { // a new sandbox starts without any
		secretsJSON, _ := json.Marshal(secrets)
		if _, err := l.luaExecutor.Execute(fmt.Sprintf(`PluginSandbox:setSecrets(%s, JSON:decode(%s))`,
			luastr.Quote(pluginID), luastr.Quote(string(secretsJSON)))); err != nil {
			return fmt.Errorf("failed to set plugin secrets: %w", err)
		}
	}

	// 3. Execute init.lua in sandbox; it and init run under the load budget
	code := strings.ReplaceAll(string(initCode), "\r", "")
	executeScript := executeLua + "\n" + fmt.Sprintf(`execute(%s, %s)`, luastr.Quote(pluginID), luastr.Quote(code))
	_, _ = l.luaExecutor.Execute(fmt.Sprintf(`if __go_plugin_budget_loading then __go_plugin_budget_loading(%s, true) end`, luastr.Quote(pluginID)))

	if _, err := l.executeAsPlugin(pluginID, executeScript); err != nil {
		// Cleanup sandbox on failure
		cleanupScript := fmt.Sprintf(`PluginSandbox:cleanup(%s)`, luastr.Quote(pluginID))
		l.luaExecutor.Execute(cleanupScript)
		return fmt.Errorf("failed to execute init.lua: %w", err)
	}

	// 4. Initialize plugin with config (triggers onInit callback); after an update it hears
	// the version it was before, until an init succeeds
	info := map[string]string{"version": manifest.Version}
	if ok && inst.StartedVersion != "" && inst.StartedVersion != manifest.Version {
		info["previousVersion"] = inst.StartedVersion
	}
	infoJSON, _ := json.Marshal(info)
	initConfigScript := fmt.Sprintf(`Plugin.initFromConfig(%s, JSON:decode(%s), JSON:decode(%s))`,
		luastr.Quote(pluginID), luastr.Quote(string(configJSON)), luastr.Quote(string(infoJSON)))
	if _, err := l.executeAsPlugin(pluginID, initConfigScript); err != nil {
		// Cleanup sandbox on failure
		cleanupScript := fmt.Sprintf(`PluginSandbox:cleanup(%s)`, luastr.Quote(pluginID))
		l.luaExecutor.Execute(cleanupScript)
		return fmt.Errorf("failed to init plugin with config: %w", err)
	}

	_, _ = l.luaExecutor.Execute(fmt.Sprintf(`if __go_plugin_budget_loading then __go_plugin_budget_loading(%s, false) end`, luastr.Quote(pluginID)))

	// 5. The links the user made in the wizard: the core applies them, not the plugin
	var stored []Link
	if ok {
		stored = inst.Links
	}
	l.setLinks(pluginID, localDir, pluginConfig, stored)

	if ok && inst.StartedVersion != manifest.Version {
		l.recordStarted(pluginID, manifest.Version)
	}

	// Store loaded plugin by fullId
	l.loadedMu.Lock()
	l.loaded[pluginID] = &LoadedPlugin{
		Manifest:  manifest,
		Config:    pluginConfig,
		Enabled:   true,
		LocalPath: localDir,
	}
	l.loadedMu.Unlock()

	log.Printf("[PLUGINS] loaded %s v%s (%s)", manifest.Name.In("pl"), manifest.Version, pluginID)
	return nil
}

func withoutKey(m map[string]interface{}, key string) map[string]interface{} {
	if _, ok := m[key]; !ok {
		return m
	}
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}

// pluginDeclaresConfig reports whether a plugin asks the user for configuration.
// Manifests carry it as a "form" file, the "config" object or the older "configSchema"
// array; a plugin with none is configured from code, not from a form.
func pluginDeclaresConfig(localDir string) bool {
	data, err := os.ReadFile(filepath.Join(localDir, "plugin.json"))
	if err != nil {
		// Unreadable manifest: keep the old, cautious behaviour.
		return true
	}
	var probe struct {
		Config       map[string]json.RawMessage `json:"config"`
		ConfigSchema []json.RawMessage          `json:"configSchema"`
		Form         string                     `json:"form"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return true
	}
	return len(probe.Config) > 0 || len(probe.ConfigSchema) > 0 || probe.Form != ""
}

// NeedsConfig reports whether an installed plugin asks for configuration and has none:
// the loader skips it and the plugins page marks it. A factory plugin never needs it.
func (l *Loader) NeedsConfig(p config.InstalledPlugin) bool {
	return len(p.Config) == 0 && pluginDeclaresConfig(l.resolvePluginDir(p.ID))
}

// LoadAllEnabled loads all enabled plugins from config
// This also clears the loaded map to support reloading after Lua reinitialize
func (l *Loader) LoadAllEnabled() error {
	// Clear loaded map (supports reloading after Lua reinitialize)
	l.loadedMu.Lock()
	l.loaded = make(map[string]*LoadedPlugin)
	l.loadedMu.Unlock()

	masterConfig, err := config.ReadMasterConfig(l.serverDir)
	if err != nil {
		return fmt.Errorf("plugins not loaded: %w", err)
	}
	if masterConfig == nil || masterConfig.Plugins == nil {
		return nil // No plugins configured
	}
	l.pinOlderEntries(masterConfig)

	var errors []string
	loadedCount := 0

	for _, installed := range masterConfig.Plugins.Installed {
		if installed.Enabled && l.IsSuspended(installed.ID) {
			log.Printf("[PLUGINS] %s stays off: suspended for going over its time limit", installed.ID)
			continue
		}
		if !installed.Enabled {
			continue
		}
		if !validPluginID(installed.ID) {
			// Ids must be lower case now; an install from before that is not loaded
			log.Printf("[ERROR] [PLUGINS] %s is not loaded: plugin ids are lower case now; uninstall it and install it again (it gets a lower-case id, its settings have to be entered again)", installed.ID)
			errors = append(errors, fmt.Sprintf("%s: id not lower case", installed.ID))
			continue
		}

		// The files, under the install lock and from the entry as it is now: the panel may
		// install, update or remove it meanwhile
		fresh, skip, msg := l.syncFiles(installed.ID)
		if msg != "" {
			errors = append(errors, msg)
		}
		if skip {
			continue
		}
		installed = fresh

		// Skip plugins that ask for configuration and have none. A plugin that
		// declares none is a factory driven from user modules, so there is
		// nothing to wait for and it must still load.
		if l.NeedsConfig(installed) {
			log.Printf("[PLUGINS] skipping %s: not configured", installed.ID)
			continue
		}

		// Load the plugin (passing fullId)
		if err := l.LoadPlugin(installed.ID, installed.Config); err != nil {
			errors = append(errors, fmt.Sprintf("%s: %v", installed.ID, err))
			continue
		}

		loadedCount++
	}

	if loadedCount > 0 {
		log.Printf("[PLUGINS] loaded %d plugins", loadedCount)
	}

	if len(errors) > 0 {
		return fmt.Errorf("some plugins failed to load: %s", strings.Join(errors, "; "))
	}

	return nil
}

// syncFiles brings the installed plugin's files in line with its entry, read again under the
// install lock: missing files downloaded, an update from the panel fetched. skip: not loaded,
// with msg saying why when it is an error.
func (l *Loader) syncFiles(pluginID string) (installed config.InstalledPlugin, skip bool, msg string) {
	defer LockInstalls()()
	mc, err := config.ReadMasterConfig(l.serverDir)
	if err != nil {
		return installed, true, fmt.Sprintf("%s: %v", pluginID, err)
	}
	ok := false
	if mc != nil && mc.Plugins != nil {
		for _, inst := range mc.Plugins.Installed {
			if inst.ID == pluginID {
				installed, ok = inst, true
				break
			}
		}
	}
	if !ok || !installed.Enabled {
		return installed, true, "" // removed or turned off meanwhile
	}
	repos := mc.Plugins.Repositories
	// Check if plugin files are available. This has to happen before the
	// configuration check below, which needs the manifest.
	localDir := l.resolvePluginDir(installed.ID)
	manifestPath := filepath.Join(localDir, "plugin.json")
	// Grants from the files on disk, before an update below may ask for more
	if installed.Grants == nil {
		l.recordGrants(installed.ID)
	}
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		// Try to download from repository
		repo := l.findRepository(repos, installed.Repository)
		if repo == nil {
			return installed, true, fmt.Sprintf("%s: repository %s not found", installed.ID, installed.Repository)
		}

		if !FromRepository(installed, *repo) {
			return installed, true, fmt.Sprintf("%s: repository %s has another address than the plugin came from; not downloaded", installed.ID, installed.Repository)
		}
		if err := l.DownloadPlugin(*repo, installed.ID); err != nil {
			return installed, true, fmt.Sprintf("%s: %v", installed.ID, err)
		}
		if installed.Grants == nil {
			// as the panel's update without the old files: what the fetched files ask for waits
			l.recordEmptyGrants(installed.ID)
		}
	} else if local := l.localVersion(installed.ID, localDir); installed.Version != "" && local != "" && local != installed.Version {
		// An update from the panel writes the version; the files follow here (#112). Only an
		// update: files newer than the config (installed by hand) are kept and loaded.
		repo := l.findRepository(repos, installed.Repository)
		if cmp, ok := compareVersions(local, installed.Version); !ok || cmp > 0 {
			log.Printf("[PLUGINS] %s %s on disk, %s in config; not newer in config, loading %s", installed.ID, local, installed.Version, local)
		} else if repo == nil {
			log.Printf("[PLUGINS] WARNING: %s %s on disk, %s in config, repository %s not found; loading %s", installed.ID, local, installed.Version, installed.Repository, local)
		} else if from, _ := l.FromSource(installed, *repo); !from {
			log.Printf("[PLUGINS] WARNING: %s %s on disk, %s in config, repository %s has another address than the plugin came from; loading %s", installed.ID, local, installed.Version, installed.Repository, local)
		} else if key := installed.ID + "|" + installed.Version + "|" + local; !l.updateDue(key) {
			// checked lately without result: not on every reload (offline, repository behind)
		} else if err := l.downloadPlugin(*repo, installed.ID, local, nil); err != nil {
			l.updateLater(key)
			// LoadPlugin resolves the directory again, so it takes what is on disk
			log.Printf("[PLUGINS] WARNING: %s %s on disk, %s in config, not updated (%v); loading %s, next check in %v", installed.ID, local, installed.Version, err, local, updateRetryAfter)
		}
	}

	return installed, false, ""
}

// findRepository finds an enabled repository by name
func (l *Loader) findRepository(repos []config.PluginRepository, name string) *config.PluginRepository {
	for i := range repos {
		if repos[i].Name == name && repos[i].Enabled {
			return &repos[i]
		}
	}
	return nil
}

// UnloadPlugin unloads a plugin and cleans up its sandbox
func (l *Loader) UnloadPlugin(pluginID string) error {
	// taken out first: a second unload at the same time finds it gone
	l.loadedMu.Lock()
	plugin, exists := l.loaded[pluginID]
	delete(l.loaded, pluginID)
	l.loadedMu.Unlock()
	if !exists {
		return fmt.Errorf("plugin %s not loaded", pluginID)
	}

	if l.luaExecutor != nil {
		// 1. Call plugin's custom cleanup callback if defined
		pluginCleanupScript := unloadLua + "\n" + fmt.Sprintf(`unload(%s)`, luastr.Quote(pluginID))
		l.luaExecutor.Execute(pluginCleanupScript)

		// 2. Cleanup sandbox (removes all tracked resources automatically)
		sandboxCleanupScript := fmt.Sprintf(`PluginSandbox:cleanup(%s)`, luastr.Quote(pluginID))
		l.luaExecutor.Execute(sandboxCleanupScript)
	}

	log.Printf("[PLUGINS] unloaded %s", plugin.Manifest.Name.In("pl"))
	return nil
}

// GetLoadedPlugins returns all loaded plugins
func (l *Loader) GetLoadedPlugins() map[string]*LoadedPlugin {
	l.loadedMu.RLock()
	defer l.loadedMu.RUnlock()
	return maps.Clone(l.loaded)
}

// PluginName is a loaded plugin's name from its manifest (plain text, or {"pl", "en"} when it
// marshals), nil when it has none.
func (l *Loader) PluginName(pluginID string) any {
	l.loadedMu.RLock()
	p, ok := l.loaded[pluginID]
	l.loadedMu.RUnlock()
	if !ok || p == nil {
		return nil
	}
	if n := p.Manifest.Name; n.Text != "" || n.PL != "" || n.EN != "" {
		return n
	}
	return nil
}

// IsLoaded checks if a plugin is loaded
func (l *Loader) IsLoaded(pluginID string) bool {
	l.loadedMu.RLock()
	defer l.loadedMu.RUnlock()
	_, exists := l.loaded[pluginID]
	return exists
}

// GetPluginDir returns the plugins directory path
func (l *Loader) GetPluginDir() string {
	return l.pluginsDir
}

// checkDownloadedManifest: the manifest decodes as this vclu reads it and its plugin API is
// one this vclu runs.
func checkDownloadedManifest(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m PluginManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("plugin.json is not valid for this vclu: %w", err)
	}
	if api := manifestAPI(m); api > PluginAPIMax {
		return fmt.Errorf("needs plugin API %d; this vclu runs up to %d, update vclu first", api, PluginAPIMax)
	} else if api < PluginAPIMin {
		return fmt.Errorf("plugin API %d is not supported (this vclu runs %d to %d)", api, PluginAPIMin, PluginAPIMax)
	}
	if err := m.checkRequires(); err != nil {
		return err
	}
	return checkFormFile(filepath.Dir(path), m)
}

// checkAPIFloor: the manifest at path is on plugin API floor or higher.
func checkAPIFloor(pluginID, path string, floor int) error {
	if floor == 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m PluginManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("plugin.json is not valid for this vclu: %w", err)
	}
	if api := manifestAPI(m); api < floor {
		return APIDowngrade(pluginID, floor, api)
	}
	return nil
}

// checkSeen: the files in dir are on the plugin API the confirmation showed, and write a module
// only if it showed one (a module not shown, or not known then, is no consent). nil: not checked.
func checkSeen(pluginID, dir string, seen *Seen) error {
	if seen == nil {
		return nil
	}
	if err := checkSeenAPI(pluginID, filepath.Join(dir, "plugin.json"), seen.API); err != nil {
		return err
	}
	// a form the wizard cannot read writes no module
	if form, _, err := ReadForm(dir); err == nil && form != nil && form.Code && !seen.Module {
		return fmt.Errorf("%s writes a module, the confirmation did not show it: %w", pluginID, ErrChangedSincePreview)
	}
	return nil
}

// checkSeenAPI: the manifest at path is on plugin API seen (0: not checked).
func checkSeenAPI(pluginID, path string, seen int) error {
	if seen == 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m PluginManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("plugin.json is not valid for this vclu: %w", err)
	}
	if api := manifestAPI(m); api != seen {
		return fmt.Errorf("%s: plugin API %d, the confirmation showed %d: %w", pluginID, api, seen, ErrChangedSincePreview)
	}
	return nil
}

// completeStamp is what a downloaded version's .complete holds: its tag and repository.
func completeStamp(tag, repoURL string) string { return tag + "\n" + normRepoURL(repoURL) }
