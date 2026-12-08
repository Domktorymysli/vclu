package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Domktorymysli/vclu/pkg/media"
	mcplib "github.com/mark3labs/mcp-go/mcp"
)

// maxMediaUpload is the decoded size of a picture an agent sends: a larger one does not fit
// an MCP message well. The panel takes media.MaxUpload.
const maxMediaUpload = 2 << 20

// SetMediaStore sets the picture library for the media tools (#372).
func (s *MCPServer) SetMediaStore(m *media.Store) {
	s.media = m
}

func (s *MCPServer) registerMediaTools() {
	s.addTool("vclu_media_list", "List the pictures of the media library: name, description, url, width, height, size and the dashboards "+
		"that use each (used_in). A dashboard names one as \"media:<name>\" in :image, the theme's wallpaper or a player's artwork.",
		s.handleMediaList, nil, nil)

	s.addTool("vclu_media_upload", "Add a picture to the media library from base64 (JPEG, PNG or WebP, at most 2 MB decoded; no SVG). "+
		"vclu drops its metadata, scales it to 2048 px on the long side and stores it as JPEG, or PNG with transparency. "+
		"Then use \"media:<name>\" in a dashboard. vclu never downloads a picture from an address.", s.handleMediaUpload,
		map[string]any{
			"name": map[string]any{
				"type":        "string",
				"description": "1-64 lowercase letters, digits, _ or - (e.g. salon, rzut_parter)",
			},
			"description": map[string]any{
				"type":        "string",
				"description": "What the picture shows (alt text), at most 500 characters",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "The picture's bytes in base64 (no data: prefix needed)",
			},
			"replace": map[string]any{
				"type":        "boolean",
				"description": "Take the place of a picture of that name (default: false)",
			},
		}, []string{"name", "content"})

	s.addTool("vclu_media_update", "Rename a picture of the media library or set its description. The picture's url stays; "+
		"dashboards that name the old \"media:<name>\" are listed in rename_in and must be changed to the new name.", s.handleMediaUpdate,
		map[string]any{
			"name": map[string]any{
				"type":        "string",
				"description": "Picture name",
			},
			"new_name": map[string]any{
				"type":        "string",
				"description": "1-64 lowercase letters, digits, _ or - (leave out to keep the name)",
			},
			"description": map[string]any{
				"type":        "string",
				"description": "What the picture shows (alt text), at most 500 characters; \"\" clears it (leave out to keep it)",
			},
		}, []string{"name"})

	s.addTool("vclu_media_delete", "Delete a picture of the media library. One a dashboard uses is refused with the places, "+
		"unless force is true (those tiles then stay empty).", s.handleMediaDelete,
		map[string]any{
			"name": map[string]any{
				"type":        "string",
				"description": "Picture name",
			},
			"force": map[string]any{
				"type":        "boolean",
				"description": "Delete also when a dashboard uses it (default: false)",
			},
		}, []string{"name"})
}

// mediaUses asks the dashboards which pictures they name.
func (s *MCPServer) mediaUses() map[string][]media.Use {
	uses := map[string][]media.Use{}
	if s.executor == nil {
		return uses
	}
	out, err := s.executor.Execute(media.UsesScript)
	if err != nil {
		log.Printf("[MCP] media uses: %v", err)
		return uses
	}
	if u, err := media.ParseUses(out); err == nil {
		uses = u
	}
	return uses
}

func usedIn(u []media.Use) []string {
	out := make([]string, 0, len(u))
	for _, x := range u {
		out = append(out, x.Dashboard+"/"+x.Widget)
	}
	return out
}

func (s *MCPServer) handleMediaList(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}
	if s.media == nil {
		return toolError("media library not configured"), nil
	}
	uses := s.mediaUses()
	items := []map[string]any{}
	for _, it := range s.media.List() {
		items = append(items, map[string]any{
			"name": it.Name, "description": it.Description, "url": it.URL(), "ref": "media:" + it.Name,
			"width": it.Width, "height": it.Height, "size": it.Size, "used_in": usedIn(uses[it.Name]),
		})
	}
	s.recordActivity("vclu_media_list", "", true, start, "", ctx)
	return toolJSON(map[string]any{"items": items, "count": len(items), "total_bytes": s.media.Total(), "limit_bytes": media.MaxTotal})
}

func (s *MCPServer) handleMediaUpload(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}
	if s.media == nil {
		return toolError("media library not configured"), nil
	}
	args := req.GetArguments()
	name, _ := args["name"].(string)
	desc, _ := args["description"].(string)
	content, _ := args["content"].(string)
	replace, _ := args["replace"].(bool)

	data, err := decodeMediaBase64(content)
	if err != nil {
		s.recordActivity("vclu_media_upload", name, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}
	by := "mcp"
	if bot := botFromContext(ctx); bot != nil {
		by = "mcp:" + bot.Name
	}
	it, err := s.media.Put(name, desc, by, data, replace)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, media.ErrExists) {
			msg += ": pass replace=true to take its place, or pick another name"
		}
		s.recordActivity("vclu_media_upload", name, false, start, msg, ctx)
		return toolError(msg), nil
	}
	s.addAudit(ctx, "media_upload", name, nil, "runtime", true, "")
	s.recordActivity("vclu_media_upload", name, true, start, "", ctx)
	return toolJSON(map[string]any{
		"ok": true, "name": it.Name, "ref": "media:" + it.Name, "url": it.URL(),
		"width": it.Width, "height": it.Height, "size": it.Size, "type": it.Type,
	})
}

// decodeMediaBase64 reads a picture sent as base64 (standard or URL alphabet, a data: prefix
// allowed), refusing more than maxMediaUpload before decoding it all.
func decodeMediaBase64(content string) ([]byte, error) {
	if i := strings.Index(content, ";base64,"); strings.HasPrefix(content, "data:") && i > 0 {
		content = content[i+len(";base64,"):]
	}
	content = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, content)
	if content == "" {
		return nil, errors.New("content is empty: send the picture's bytes in base64")
	}
	if base64.StdEncoding.DecodedLen(len(content)) > maxMediaUpload+3 {
		return nil, fmt.Errorf("a picture sent by MCP is at most %d MB; scale it down first", maxMediaUpload>>20)
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if data, err := enc.DecodeString(content); err == nil {
			if len(data) > maxMediaUpload {
				return nil, fmt.Errorf("a picture sent by MCP is at most %d MB; scale it down first", maxMediaUpload>>20)
			}
			return data, nil
		}
	}
	return nil, errors.New("content is not base64")
}

func (s *MCPServer) handleMediaDelete(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}
	if s.media == nil {
		return toolError("media library not configured"), nil
	}
	args := req.GetArguments()
	name, _ := args["name"].(string)
	force, _ := args["force"].(bool)
	if _, ok := s.media.Get(name); !ok {
		return toolError(fmt.Sprintf("no picture %q (vclu_media_list lists them)", name)), nil
	}
	if used := s.mediaUses()[name]; len(used) > 0 && !force {
		msg := fmt.Sprintf("media:%s is used in %s; change those dashboards first, or pass force=true (their tiles stay empty)",
			name, strings.Join(usedIn(used), ", "))
		s.recordActivity("vclu_media_delete", name, false, start, msg, ctx)
		return toolError(msg), nil
	}
	if err := s.media.Delete(name); err != nil {
		s.recordActivity("vclu_media_delete", name, false, start, err.Error(), ctx)
		return toolError(err.Error()), nil
	}
	s.addAudit(ctx, "media_delete", name, nil, "runtime", true, "")
	s.recordActivity("vclu_media_delete", name, true, start, "", ctx)
	return toolJSON(map[string]any{"ok": true, "name": name})
}

func (s *MCPServer) handleMediaUpdate(ctx context.Context, req mcplib.CallToolRequest) (*mcplib.CallToolResult, error) {
	start := time.Now()
	if err := s.requireDevMode(ctx); err != nil {
		return err, nil
	}
	if s.media == nil {
		return toolError("media library not configured"), nil
	}
	args := req.GetArguments()
	name, _ := args["name"].(string)
	var newName, desc *string
	if v, ok := args["new_name"].(string); ok && v != "" {
		newName = &v
	}
	if v, ok := args["description"].(string); ok {
		desc = &v
	}
	if newName == nil && desc == nil {
		return toolError("nothing to change: pass new_name, description or both"), nil
	}
	if _, ok := s.media.Get(name); !ok {
		return toolError(fmt.Sprintf("no picture %q (vclu_media_list lists them)", name)), nil
	}
	var renameIn []string
	if newName != nil && *newName != name {
		renameIn = usedIn(s.mediaUses()[name])
	}
	it, err := s.media.Update(name, newName, desc)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, media.ErrExists) {
			msg += ": pick another name, or delete that picture first"
		}
		s.recordActivity("vclu_media_update", name, false, start, msg, ctx)
		return toolError(msg), nil
	}
	s.addAudit(ctx, "media_update", name, nil, "runtime", true, "")
	s.recordActivity("vclu_media_update", name, true, start, "", ctx)
	out := map[string]any{"ok": true, "name": it.Name, "ref": "media:" + it.Name, "url": it.URL(), "description": it.Description}
	if len(renameIn) > 0 {
		out["rename_in"] = renameIn
		out["note"] = fmt.Sprintf("these dashboards still name media:%s; change them to media:%s", name, it.Name)
	}
	return toolJSON(out)
}
