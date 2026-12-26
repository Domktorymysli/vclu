package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

// keptByTheCloud says why the cloud would drop or change a car dashboard's field (its bounds for
// the dashboards message), "" when it keeps it as sent.
func keptByTheCloud(d proto.DashboardInfo) string {
	if len(d.Items) == 0 || len(d.Items) > proto.MaxCarItems {
		return "item count"
	}
	seen := map[string]bool{}
	for _, it := range d.Items {
		if it.ID == "" || len(it.ID) > 64 || strings.Trim(it.ID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" || seen[it.ID] {
			return "id " + it.ID
		}
		seen[it.ID] = true
		if !slices.Contains(proto.CarTypes, it.Type) {
			return "type " + it.Type
		}
		if it.Name == "" || utf8.RuneCountInString(it.Name) > 60 || strings.TrimSpace(it.Name) != it.Name {
			return "name " + it.Name
		}
		if utf8.RuneCountInString(it.Icon) > 40 {
			return "icon " + it.Icon
		}
		if (it.Close || it.Stop) && it.Type != "gate" && it.Type != "cover" {
			return "close/stop on " + it.Type
		}
	}
	return ""
}

// What Lua lists for a car dashboard reaches the cloud's types as sent, inside the cloud's bounds.
func TestCloudCarDashboards(t *testing.T) {
	engine := lua.NewLuaEngine()
	defer engine.Close()
	if _, err := engine.Execute(`
		local f = function() end
		Dashboard.new('auto'):name('Auto'):car():remote():roles('owner'):section('Auto')
			:button('gate_in', 'Brama', 'door-open', f, { remote = { confirm = true } })
			:gate('garage', 'Garaż', { open = f, close = f, stop = f, hold = false })
			:toggle('porch', 'Światło', 'lightbulb', f, f, { remote = 'readonly' })
			:cover('blind', '` + strings.Repeat("Roleta ", 12) + `', 'window', { open = f, stop = f })
			:button('x-1', '  Wyjazd  ', 'box-arrow-right', f)
			:button('X_2', 'Powrót', '` + strings.Repeat("a", 41) + `', f)
			:build()
		Dashboard.new('home'):remote():section('S'):button('b', 'B', 'i', f):build()
		Dashboard.new('brama'):name('Brama'):car():remote({ pin = true }):pin('4821'):section('B')
			:button('gate_in', 'Brama', 'door-open', f):build()
	`); err != nil {
		t.Fatal(err)
	}
	list := cloudDashboards(engine)()
	if len(list) != 3 || !list[0].Car || list[1].Car || list[1].Items != nil {
		t.Fatalf("list %+v", list)
	}
	auto := list[0]
	if why := keptByTheCloud(auto); why != "" {
		t.Errorf("the cloud would change %s: %+v", why, auto.Items)
	}
	// a PIN car dashboard: pin, car and items, never the PIN itself
	if b := list[2]; !b.Pin || !b.Car || len(b.Items) != 1 || keptByTheCloud(b) != "" {
		t.Errorf("PIN car dashboard %+v", b)
	}
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), "4821") {
		t.Errorf("the PIN in the list: %s", raw)
	}
	if auto.Items[0].Type != "button" || !auto.Items[0].Confirm || !auto.Items[1].Close || !auto.Items[1].Stop ||
		!auto.Items[2].Readonly || auto.Items[3].Close || !auto.Items[3].Stop || auto.Items[5].Icon != "" {
		t.Errorf("items %+v", auto.Items)
	}
}
