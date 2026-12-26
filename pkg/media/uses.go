package media

import (
	"encoding/json"
	"fmt"
)

// Use is one place a dashboard names a picture: a widget, or "theme" for the wallpaper.
type Use struct {
	Dashboard string `json:"dashboard"`
	Widget    string `json:"widget"`
}

// UsesScript asks the dashboards which pictures they name (Dashboard.API.media).
const UsesScript = `Dashboard.API.media()`

// RemoteUsesScript asks the same for a remote viewer: remote dashboards, without widgets marked
// remote = false, on any way (the viewer's way is checked per dashboard).
const RemoteUsesScript = `Dashboard.API.media(Dashboard.API._via("member"))`

// ParseUses reads UsesScript's answer: media name → the places that name it.
func ParseUses(out string) (map[string][]Use, error) {
	uses := map[string][]Use{}
	if out == "" || out == "[]" || out == "{}" {
		return uses, nil
	}
	if err := json.Unmarshal([]byte(out), &uses); err != nil {
		return nil, fmt.Errorf("media uses: %w", err)
	}
	return uses, nil
}
