package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/media"
	"github.com/gin-gonic/gin"
)

// SetMediaStore sets the picture library (#372); nil answers its endpoints with 503.
func (s *Server) SetMediaStore(m *media.Store) {
	s.media = m
}

// mediaItem is a picture as the panel lists it, with the places dashboards name it.
type mediaItem struct {
	media.Item
	URL    string      `json:"url"`
	UsedIn []media.Use `json:"usedIn"`
}

// mediaUses asks the dashboards which pictures they name; none when Lua cannot answer.
func (s *Server) mediaUses() map[string][]media.Use {
	uses, err := s.askMediaUses()
	if err != nil {
		log.Printf("[MEDIA] dashboards' pictures: %v", err)
		return map[string][]media.Use{}
	}
	return uses
}

func (s *Server) askMediaUses() (map[string][]media.Use, error) { return s.askUses(media.UsesScript) }

func (s *Server) askUses(script string) (map[string][]media.Use, error) {
	if s.luaExecutor == nil {
		return map[string][]media.Use{}, nil
	}
	out, err := s.luaExecutor.Execute(script)
	if err != nil {
		return nil, err
	}
	return media.ParseUses(out)
}

// mediaUsesTTL bounds how long /media/ trusts the dashboards' answer: a dashboard built by a
// function may name another picture without a reload.
const mediaUsesTTL = 10 * time.Second

// mediaUsesRetry is how often a picture the answer lacks, or a failed answer, asks Lua again.
const mediaUsesRetry = time.Second

// mediaUsesCache keeps the dashboards' answer until they change (dashCache.Invalidate) or
// mediaUsesTTL passes. Requests missing it at once wait for one Lua call.
type mediaUsesCache struct {
	mu     sync.Mutex // held while asking Lua
	gen    uint64
	at     time.Time // of the answer kept in uses
	tried  time.Time // of the last Lua call
	failed bool      // the last Lua call gave no answer
	uses   map[string][]media.Use
}

// cachedMediaUses is mediaUses for requests without a session: at most one Lua call per change.
// miss asks again when the kept answer did not let the viewer in and Lua was not asked within
// mediaUsesRetry; asked says the answer is new. A failed answer is not kept.
func (s *Server) cachedMediaUses(miss bool) (uses map[string][]media.Use, asked bool) {
	return s.cachedUses(&s.mediaUsesCache, media.UsesScript, miss)
}

// cachedRemoteMediaUses is cachedMediaUses for remote viewers.
func (s *Server) cachedRemoteMediaUses(miss bool) (uses map[string][]media.Use, asked bool) {
	return s.cachedUses(&s.remoteMediaUses, media.RemoteUsesScript, miss)
}

func (s *Server) cachedUses(mc *mediaUsesCache, script string, miss bool) (uses map[string][]media.Use, asked bool) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	gen := dashCache.generation()
	fresh := mc.uses != nil && mc.gen == gen && time.Since(mc.at) < mediaUsesTTL
	recent := time.Since(mc.tried) < mediaUsesRetry
	if fresh && (!miss || recent) {
		return mc.uses, false
	}
	if !fresh && mc.failed && recent {
		return nil, false
	}
	mc.tried = time.Now()
	got, err := s.askUses(script)
	if err != nil {
		log.Printf("[MEDIA] dashboards' pictures: %v", err)
		mc.failed, mc.uses = true, nil
		return nil, false
	}
	mc.uses, mc.gen, mc.at, mc.failed = got, gen, mc.tried, false
	return got, true
}

// handleMediaFile serves a picture: to the panel's session or API key, and to whoever may see
// a dashboard that names it (public, its PIN). The address never changes, so it is kept a year.
func (s *Server) handleMediaFile(c *gin.Context) {
	if s.media == nil {
		c.Status(http.StatusNotFound)
		return
	}
	path, ctype, names, found := s.media.Lookup(c.Param("file"))
	if !s.mayViewMedia(c, names) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return
	}
	if !found {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", ctype)
	c.Header("Cache-Control", "private, max-age=31536000, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(path)
}

func (s *Server) mayViewMedia(c *gin.Context, names []string) bool {
	if s.isAuthenticated(c) {
		return true
	}
	if key := c.GetHeader("X-API-Key"); key != "" && config.IsAuthEnabled(s.serverDir) && s.validateAPIKey(key) {
		return true
	}
	if len(names) == 0 {
		return false
	}
	uses, _ := s.cachedMediaUses(false)
	if s.mediaUsedFor(c, names, uses) {
		return true
	}
	// a dashboard's function may have just started showing it
	uses, asked := s.cachedMediaUses(true)
	return asked && s.mediaUsedFor(c, names, uses)
}

// mediaUsedFor says whether a dashboard the viewer may open names one of names; a remote
// viewer's roles are checked as for the dashboard's own paths.
func (s *Server) mediaUsedFor(c *gin.Context, names []string, uses map[string][]media.Use) bool {
	seen := map[string]bool{}
	for _, name := range names {
		for _, u := range uses[name] {
			if seen[u.Dashboard] {
				continue
			}
			seen[u.Dashboard] = true
			if viewerRecheck(c, "/d/"+u.Dashboard) != 0 {
				continue
			}
			if status, _, _ := s.dashboardAccess(c, u.Dashboard); status == 0 {
				return true
			}
		}
	}
	return false
}

// handleMediaPage renders the picture library.
func (s *Server) handleMediaPage(c *gin.Context) {
	trans := s.getTranslations(c)
	s.renderHTML(c, http.StatusOK, "media.html", gin.H{
		"title":           "Media",
		"currentPage":     "media",
		"configured":      s.isConfigured,
		"supportsModules": s.supportsModules,
		"lang":            trans["lang"],
		"t":               trans["t"],
		"langs":           trans["langs"],
		"maxUploadMB":     media.MaxUpload >> 20,
		"maxTotalMB":      media.MaxTotal >> 20,
	})
}

// handleAPIMediaList lists the pictures with where dashboards use them.
//
//	@Summary		List media
//	@Description	The picture library: name, address, size, dimensions, description and the dashboards that name each picture (media:<name>).
//	@Tags			media
//	@Produce		json
//	@Success		200	{object}	map[string]interface{}	"items, total, limit"
//	@Security		ApiKeyAuth
//	@Router			/api/media [get]
func (s *Server) handleAPIMediaList(c *gin.Context) {
	if s.media == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "media library unavailable"})
		return
	}
	uses := s.mediaUses()
	items := []mediaItem{}
	for _, it := range s.media.List() {
		u := uses[it.Name]
		if u == nil {
			u = []media.Use{}
		}
		items = append(items, mediaItem{Item: it, URL: it.URL(), UsedIn: u})
	}
	// names dashboards use that the library does not have
	missing := []string{}
	for name := range uses {
		if _, ok := s.media.Get(name); !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	c.JSON(http.StatusOK, gin.H{"items": items, "total": s.media.Total(), "limit": media.MaxTotal, "missing": missing})
}

// mediaStatus is the HTTP status of a library error.
func mediaStatus(err error) int {
	switch {
	case errors.Is(err, media.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, media.ErrExists):
		return http.StatusConflict
	case errors.Is(err, media.ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, media.ErrNotImage):
		return http.StatusUnsupportedMediaType
	case errors.Is(err, media.ErrLibraryFull):
		return http.StatusInsufficientStorage
	case errors.Is(err, media.ErrName), errors.Is(err, media.ErrTooManyPx), errors.Is(err, media.ErrDescription):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func mediaError(c *gin.Context, err error) {
	status := mediaStatus(err)
	if status == http.StatusInternalServerError {
		log.Printf("[MEDIA] %v", err)
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

// handleAPIMediaUpload takes a picture (multipart: file, name, description, replace).
//
//	@Summary		Upload a picture
//	@Description	JPEG, PNG or WebP up to 10 MB; written again without metadata, at most 2048 px on the long side. replace=1 takes the place of a picture of that name.
//	@Tags			media
//	@Accept			multipart/form-data
//	@Produce		json
//	@Success		200	{object}	map[string]interface{}
//	@Failure		400	{object}	web.APIError
//	@Failure		409	{object}	web.APIError	"a picture of that name exists"
//	@Failure		413	{object}	web.APIError
//	@Failure		415	{object}	web.APIError	"not JPEG, PNG or WebP"
//	@Failure		507	{object}	web.APIError	"the library is full"
//	@Security		ApiKeyAuth
//	@Router			/api/media [post]
func (s *Server) handleAPIMediaUpload(c *gin.Context) {
	if s.media == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "media library unavailable"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, media.MaxUpload+64<<10)
	header, err := c.FormFile("file")
	if c.Request.MultipartForm != nil {
		defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		mediaError(c, media.ErrTooLarge)
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No file uploaded"})
		return
	}
	if header.Size > media.MaxUpload {
		mediaError(c, media.ErrTooLarge)
		return
	}
	f, err := header.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read file"})
		return
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, media.MaxUpload+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read file"})
		return
	}
	by := "panel"
	if c.GetString("auth_method") == "apikey" {
		by = "api"
	}
	replace := c.PostForm("replace") == "1" || c.PostForm("replace") == "true"
	it, err := s.media.Put(c.PostForm("name"), c.PostForm("description"), by, data, replace)
	if err != nil {
		mediaError(c, err)
		return
	}
	log.Printf("[MEDIA] %s: %dx%d, %d B (%s)", it.Name, it.Width, it.Height, it.Size, by)
	c.JSON(http.StatusOK, mediaItem{Item: it, URL: it.URL(), UsedIn: s.mediaUses()[it.Name]})
}

// handleAPIMediaUpdate renames a picture or sets its description ({name, description}).
//
//	@Summary		Rename a picture or set its description
//	@Description	The address stays (it is the hash); dashboards naming the old name must be changed.
//	@Tags			media
//	@Accept			json
//	@Produce		json
//	@Param			name	path	string	true	"Picture name"
//	@Success		200	{object}	map[string]interface{}
//	@Security		ApiKeyAuth
//	@Router			/api/media/{name} [patch]
func (s *Server) handleAPIMediaUpdate(c *gin.Context) {
	if s.media == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "media library unavailable"})
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON"})
		return
	}
	it, err := s.media.Update(c.Param("name"), req.Name, req.Description)
	if err != nil {
		mediaError(c, err)
		return
	}
	c.JSON(http.StatusOK, mediaItem{Item: it, URL: it.URL(), UsedIn: s.mediaUses()[it.Name]})
}

// handleAPIMediaDelete removes a picture; one dashboards name needs force=1.
//
//	@Summary		Delete a picture
//	@Description	A picture dashboards name (media:<name>) is refused with the places unless force=1; those tiles stay empty.
//	@Tags			media
//	@Produce		json
//	@Param			name	path	string	true	"Picture name"
//	@Param			force	query	string	false	"1: delete also when used"
//	@Success		200	{object}	map[string]interface{}
//	@Failure		409	{object}	map[string]interface{}	"error, usedIn"
//	@Security		ApiKeyAuth
//	@Router			/api/media/{name} [delete]
func (s *Server) handleAPIMediaDelete(c *gin.Context) {
	if s.media == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "media library unavailable"})
		return
	}
	name := c.Param("name")
	if _, ok := s.media.Get(name); !ok {
		mediaError(c, media.ErrNotFound)
		return
	}
	if used := s.mediaUses()[name]; len(used) > 0 && c.Query("force") != "1" {
		c.JSON(http.StatusConflict, gin.H{"error": "used by dashboards", "usedIn": used})
		return
	}
	if err := s.media.Delete(name); err != nil {
		mediaError(c, err)
		return
	}
	log.Printf("[MEDIA] %s deleted", name)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
