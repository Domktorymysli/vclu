package mcp

import "github.com/Domktorymysli/vclu/pkg/notify"

// NotifyRoutes is what vclu_runtime_schema reads of Notify's routes (pkg/notify).
type NotifyRoutes interface {
	Overview() notify.Overview
}

// SetNotifyRoutes connects the routes; without it the schema has no live "notify" part.
func (s *MCPServer) SetNotifyRoutes(r NotifyRoutes) { s.notifyRoutes = r }

// notifyLive: the channels, the senders and the routes in effect (code's and the page's).
func (s *MCPServer) notifyLive() any {
	if s.notifyRoutes == nil {
		return nil
	}
	o := s.notifyRoutes.Overview()
	type channel struct {
		ID      string `json:"id"`
		Label   string `json:"label"`
		Owner   string `json:"owner"`
		Running bool   `json:"running"`
	}
	chans := make([]channel, 0, len(o.Channels))
	for _, c := range o.Channels {
		owner := c.Owner
		switch {
		case c.Plugin != "":
			owner = "plugin:" + c.Plugin
		case c.Module != "":
			owner = "module:" + c.Module
		}
		chans = append(chans, channel{ID: c.ID, Label: c.Label, Owner: owner, Running: c.Running})
	}
	return map[string]any{
		"channels": chans,
		"senders":  o.Senders,
		"note":     "route is the one in effect: page (the Powiadomienia page, wins), code (Notify.route) or default; the page's routes are the user's, change them only in code with Notify.route",
	}
}
