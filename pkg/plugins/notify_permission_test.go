package plugins

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
)

// notify and notifyChannel (decision 0006): plain permissions, allowed on install like modbus; an
// update adding one waits for the user; a grant the plugin does not ask for is not kept for later.
func TestNotifyPermissions(t *testing.T) {
	for perms, refusal := range map[string]string{
		`{"notify": true}`:                                "",
		`{"notify": {"why": "dishwasher done"}}`:          "",
		`{"notifyChannel": {"why": "sends to Telegram"}}`: "",
		`{"notifyChannel": true}`:                         "",
		`{"notify": {"to": "all"}}`:                       "to",
		`{"notifyChannel": {"channels": ["telegram"]}}`:   "channels",
		`{"notifications": true}`:                         "needs a newer vclu",
	} {
		_, err := readManifest(t, manifestWith(perms))
		if refusal == "" && err != nil {
			t.Errorf("%s: %v", perms, err)
		}
		if refusal != "" && (err == nil || !strings.Contains(err.Error(), refusal)) {
			t.Errorf("%s: %v, want %q", perms, err, refusal)
		}
	}
	m, err := readManifest(t, manifestWith(`{"notify": true, "notifyChannel": {"why": "Telegram"}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := requestedPermissions(m)
	if got := strings.Join(p.Names(), ","); got != "notify,notifyChannel" {
		t.Errorf("names %q", got)
	}
	if b, _ := json.Marshal(p); string(b) != `{"notify":{},"notifyChannel":{"why":"Telegram"}}` {
		t.Errorf("as plugin.json: %s", b)
	}

	// installing allows both, as asked
	g := p.Grants()
	if g.Notify == nil || g.NotifyChannel == nil {
		t.Errorf("install grants %+v", g)
	}
	if allowed, pending := p.allowedBy(g); strings.Join(allowed.Names(), ",") != "notify,notifyChannel" || len(pending.Names()) != 0 {
		t.Errorf("installed: allowed %v pending %v", allowed.Names(), pending.Names())
	}
	// an update asking for them waits, the rest keeps working
	before := Permissions{Modbus: true}.Grants()
	allowed, pending := Permissions{Modbus: true, Notify: true, NotifyChannel: true}.allowedBy(before)
	if strings.Join(allowed.Names(), ",") != "modbus" || strings.Join(pending.Names(), ",") != "notify,notifyChannel" {
		t.Errorf("update: allowed %v pending %v", allowed.Names(), pending.Names())
	}
	// the user allowed what was not asked: dropped, so a later version does not get it silently
	saved := WithinRequest(config.PluginGrants{Notify: &config.PlainGrant{}, NotifyChannel: &config.PlainGrant{}}, Permissions{Modbus: true})
	if saved.Notify != nil || saved.NotifyChannel != nil {
		t.Errorf("kept a grant not asked for: %+v", saved)
	}
	if saved := WithinRequest(config.PluginGrants{Notify: &config.PlainGrant{}}, Permissions{Notify: true}); saved.Notify == nil {
		t.Error("dropped a grant asked for")
	}
	// notifyChannel is named in the install dialog's warnings
	if w := strings.Join(p.Warnings(), ","); !strings.Contains(w, "notify_channel") {
		t.Errorf("warnings %q", w)
	}
	// API 1 never gets them
	if p := requestedPermissions(PluginManifest{}); p.Notify || p.NotifyChannel {
		t.Errorf("API 1: %+v", p)
	}
}
