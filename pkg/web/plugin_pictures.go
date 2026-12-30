package web

import (
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/gin-gonic/gin"
)

// storePictures: where the pictures of the last available list are, by their sha256. Only
// these are served, so the browser cannot make vclu fetch another address.
type storePictures struct {
	mu   sync.Mutex
	urls map[string]string
}

func (p *storePictures) remember(found []availablePlugin) {
	urls := map[string]string{}
	for _, a := range found {
		for _, pic := range a.Meta.Pictures {
			urls[pic.SHA256] = plugins.DefaultResolver(a.Repo.URL).RawFileURL(a.Repo.URL, a.Meta.Ref, plugins.RepoFilePath(a.Meta.Path, pic.File))
		}
	}
	if len(found) == 0 {
		return // no repository answered: keep what an open page shows
	}
	p.mu.Lock()
	p.urls = urls
	p.mu.Unlock()
}

func (p *storePictures) url(sum string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.urls[sum]
}

// handlePluginPicture serves a store picture, checked against the index's sha256.
func (s *Server) handlePluginPicture(c *gin.Context) {
	sum := c.Param("sha256")
	url := s.storePictures.url(sum)
	if url == "" {
		c.Status(http.StatusNotFound)
		return
	}
	body, ctype, err := plugins.FetchPicture(c.Request.Context(), &http.Client{Timeout: 15 * time.Second}, url, sum)
	if err != nil {
		if c.Request.Context().Err() == nil {
			log.Printf("[Plugins] picture %s: %v", url, err)
		}
		c.Status(http.StatusBadGateway)
		return
	}
	c.Header("Cache-Control", "private, max-age=31536000, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, ctype, body)
}
