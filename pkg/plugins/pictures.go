package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
)

const (
	maxPictures       = 2
	maxPictureCaption = 80
	// MaxPictureSize bounds one picture of the store.
	MaxPictureSize = 300 << 10
)

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// pictureExts: raster images only, an SVG can carry a script.
var pictureExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true}

// Picture shows what a plugin looks like in the store: a file in the plugin's directory at the
// index's commit, not part of the plugin that is installed.
type Picture struct {
	File    string    `json:"file"`
	Caption LocalText `json:"caption,omitzero"`
	SHA256  string    `json:"sha256"`
}

// Pictures is "screenshots" of an index entry: what reads is kept, at most two, the rest
// dropped, so the field never refuses an index.
type Pictures []Picture

func (p *Pictures) UnmarshalJSON(b []byte) error {
	*p = nil
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	for _, r := range raw {
		var pic Picture
		if json.Unmarshal(r, &pic) != nil || !validPictureFile(pic.File) || !sha256Re.MatchString(pic.SHA256) {
			continue
		}
		if checkText("caption", pic.Caption, maxPictureCaption) != nil {
			pic.Caption = LocalText{}
		}
		if *p = append(*p, pic); len(*p) == maxPictures {
			break
		}
	}
	return nil
}

// validPictureFile: a file name, or one directory and a file name, never leaving the plugin.
func validPictureFile(f string) bool {
	parts := strings.Split(f, "/")
	if len(parts) > 2 || !pictureExts[strings.ToLower(path.Ext(f))] {
		return false
	}
	for _, p := range parts {
		if !validPathName(p) {
			return false
		}
	}
	return true
}

// FetchPicture reads a picture from url and its content type; an error when it is too large,
// not the picture the index names, or not an image.
func FetchPicture(ctx context.Context, client *http.Client, url, sum string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPictureSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > MaxPictureSize {
		return nil, "", fmt.Errorf("larger than %d bytes", MaxPictureSize)
	}
	if got := sha256.Sum256(body); hex.EncodeToString(got[:]) != sum {
		return nil, "", errors.New("not the file the index names")
	}
	ctype := imageType(body)
	if ctype == "" {
		return nil, "", errors.New("not a png, jpg or webp image")
	}
	return body, ctype, nil
}

func imageType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "image/jpeg"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}
