package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/media"
	mcplib "github.com/mark3labs/mcp-go/mcp"
)

// Media tools (#372): an agent lists, uploads (base64, the panel's processing) and deletes pictures.

func mediaHarness(t *testing.T, uses string) (*MCPServer, *media.Store) {
	t.Helper()
	srv := phase2Harness(&mockLuaExecutor{result: uses}, nil)
	store, err := media.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv.SetMediaStore(store)
	return srv, store
}

func testJPEGBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func mediaCall(t *testing.T, ctx context.Context, h func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error), args map[string]any) (*mcplib.CallToolResult, string) {
	t.Helper()
	res, err := h(ctx, makeCallRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	return res, extractText(t, res)
}

func TestMediaTools_UploadListDelete(t *testing.T) {
	srv, store := mediaHarness(t, `{"salon":[{"dashboard":"pub","widget":"zdjecie"}]}`)
	ctx := devBotCtx(false)

	res, text := mediaCall(t, ctx, srv.handleMediaUpload, map[string]any{
		"name": "salon", "description": "Salon", "content": "data:image/jpeg;base64," + testJPEGBase64(t, 30, 20)})
	if res.IsError || !strings.Contains(text, `"ref":"media:salon"`) || !strings.Contains(text, `"width":30`) {
		t.Fatalf("upload: %s", text)
	}
	if it, _ := store.Get("salon"); it.UploadedBy != "mcp:Dev Bot" {
		t.Fatalf("uploaded by %q", it.UploadedBy)
	}
	if res, text := mediaCall(t, ctx, srv.handleMediaUpload, map[string]any{"name": "salon", "content": testJPEGBase64(t, 8, 8)}); !res.IsError || !strings.Contains(text, "replace=true") {
		t.Fatalf("the same name: %s", text)
	}
	if _, text := mediaCall(t, ctx, srv.handleMediaUpload, map[string]any{"name": "zapas", "content": testJPEGBase64(t, 8, 8)}); strings.Contains(text, "error") {
		t.Fatalf("second: %s", text)
	}

	m := parseJSON(t, mustMedia(t, ctx, srv.handleMediaList, nil))
	items := m["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("list %v", m)
	}
	salon := items[0].(map[string]any)
	if salon["name"] != "salon" || !strings.HasPrefix(salon["url"].(string), "/media/") || salon["description"] != "Salon" ||
		len(salon["used_in"].([]any)) != 1 || salon["used_in"].([]any)[0] != "pub/zdjecie" {
		t.Fatalf("salon %v", salon)
	}

	res, text = mediaCall(t, ctx, srv.handleMediaDelete, map[string]any{"name": "salon"})
	if !res.IsError || !strings.Contains(text, "pub/zdjecie") {
		t.Fatalf("delete of a used picture: %s", text)
	}
	if _, ok := store.Get("salon"); !ok {
		t.Fatal("deleted while used")
	}
	if res, text := mediaCall(t, ctx, srv.handleMediaDelete, map[string]any{"name": "salon", "force": true}); res.IsError {
		t.Fatalf("forced: %s", text)
	}
	if res, _ := mediaCall(t, ctx, srv.handleMediaDelete, map[string]any{"name": "zapas"}); res.IsError {
		t.Fatal("unused picture refused")
	}
	if res, _ := mediaCall(t, ctx, srv.handleMediaDelete, map[string]any{"name": "brak"}); !res.IsError {
		t.Fatal("deleting a missing picture succeeded")
	}
}

func mustMedia(t *testing.T, ctx context.Context, h func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error), args map[string]any) *mcplib.CallToolResult {
	t.Helper()
	res, text := mediaCall(t, ctx, h, args)
	if res.IsError {
		t.Fatalf("tool error: %s", text)
	}
	return res
}

func TestMediaTools_UploadRefusals(t *testing.T) {
	srv, store := mediaHarness(t, `{}`)
	ctx := devBotCtx(false)
	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	big := base64.StdEncoding.EncodeToString(make([]byte, maxMediaUpload+1))
	for what, args := range map[string]map[string]any{
		"svg":        {"name": "ikona", "content": svg},
		"not base64": {"name": "x", "content": "!!! not base64 !!!"},
		"empty":      {"name": "x", "content": ""},
		"over 2 MB":  {"name": "x", "content": big},
		"bad name":   {"name": "Salon Duży", "content": testJPEGBase64(t, 4, 4)},
		"text":       {"name": "x", "content": base64.StdEncoding.EncodeToString([]byte("hello, this is text"))},
	} {
		if res, text := mediaCall(t, ctx, srv.handleMediaUpload, args); !res.IsError {
			t.Errorf("%s: taken: %s", what, text)
		}
	}
	if len(store.List()) != 0 {
		t.Fatalf("stored %v", store.List())
	}
}

func TestMediaTools_NeedDevMode(t *testing.T) {
	srv, _ := mediaHarness(t, `{}`)
	noDev := botCtx() // a bot without sandbox access
	for name, h := range map[string]func(context.Context, mcplib.CallToolRequest) (*mcplib.CallToolResult, error){
		"list": srv.handleMediaList, "upload": srv.handleMediaUpload, "delete": srv.handleMediaDelete,
	} {
		res, text := mediaCall(t, noDev, h, map[string]any{"name": "x", "content": testJPEGBase64(t, 4, 4)})
		if !res.IsError || !strings.Contains(text, "sandbox access") {
			t.Errorf("%s without dev mode: %s", name, text)
		}
	}
}
