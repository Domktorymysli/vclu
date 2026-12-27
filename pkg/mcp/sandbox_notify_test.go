package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/notify"
)

// A draft's notifications are reported with the channels they would go to by the code's route or
// the default, nothing sent: no push, no channel's send runs.
func TestDraftTest_ReportsNotifyChannels(t *testing.T) {
	se, ws, _ := newTestSandbox(t)
	writeDraft(t, ws, "modules/alarm.lua", `
		local sent = { n = 0 }
		Notify.channel('email_tytus', { label = 'E-mail', send = function() sent.n = sent.n + 1; return true end })
		Notify.route('alarm', { 'push', 'email_tytus', { '@vclu/sms:tytus', high = true } })
		print('A:' .. tostring(select(2, Notify.new('Ruch'):from('alarm'):send())))
		Notify.new('Zalanie'):from('alarm'):priority('high'):send()
		Notify.send('Pralka')
		setTimeout(function() print('SENT:' .. sent.n) end, 20000)
	`)
	result := runDraftScenario(t, se, "modules/alarm.lua", SandboxScenario{Steps: []SandboxStep{{Advance: seconds(30)}}})
	got := blockedOf(result, "notify")
	if len(got) != 3 {
		t.Fatalf("notify calls %v", result.BlockedCalls)
	}
	var lines []string
	for _, c := range got {
		b, _ := json.Marshal(c.Args)
		lines = append(lines, string(b))
	}
	for i, want := range []string{
		`{"channels":["push","email_tytus"],"priority":"normal","route":"code","sender":"alarm","title":"Ruch"}`,
		`{"channels":["push","email_tytus","@vclu/sms:tytus"],"priority":"high","route":"code","sender":"alarm","title":"Zalanie"}`,
		`{"channels":["push"],"priority":"normal","route":"default","sender":"general","title":"Pralka"}`,
	} {
		if lines[i] != want {
			t.Errorf("notify %d: %s, want %s", i, lines[i], want)
		}
	}
	if !hasLog(result, "A:blocked: sandbox mode") || !hasLog(result, "SENT:0") || len(blockedOf(result, "cloud.notify")) != 0 {
		t.Errorf("sent something: %v %v", result.Logs, result.BlockedCalls)
	}
}

// vclu_runtime_schema has the live channels (id, label, owner), senders and routes in effect.
func TestRuntimeSchema_NotifyLive(t *testing.T) {
	srv := NewMCPServer(&mockDeviceProvider{}, newMockAccessChecker(), &mockConfigProvider{devMode: true}, &mockMetrics{})
	srv.SetEnabled(true)
	rs := notify.NewRouteStore("", nil)
	rs.SetRegistry(notify.Registry{
		Channels: []notify.Channel{{ID: "email", Label: "E-mail", Owner: notify.OwnerModule, Module: "alarm.lua"},
			{ID: "@vclu/telegram:rodzina", Label: "Telegram", Owner: notify.OwnerPlugin, Plugin: "@vclu/telegram"}},
		Code: map[string][]notify.Route{"alarm": {{Channel: "email", High: true}}},
	})
	if err := rs.SetRoutes(notify.Routes{Senders: map[string][]notify.Route{"general": {{Channel: "@vclu/telegram:rodzina"}}}}); err != nil {
		t.Fatal(err)
	}
	srv.SetNotifyRoutes(rs)
	res, err := srv.handleRuntimeSchema(devBotCtx(false), makeCallRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	text := extractText(t, res)
	var schema struct {
		Notify struct {
			Channels []struct{ ID, Label, Owner string } `json:"channels"`
			Senders  []notify.SenderInfo                 `json:"senders"`
		} `json:"notify"`
		Notifications map[string]string `json:"notifications"`
	}
	if err := json.Unmarshal([]byte(text), &schema); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	var owners []string
	for _, c := range schema.Notify.Channels {
		owners = append(owners, c.ID+"="+c.Owner)
	}
	if strings.Join(owners, " ") != "push=builtin push:admins=builtin email=module:alarm.lua @vclu/telegram:rodzina=plugin:@vclu/telegram" {
		t.Errorf("channels %v", owners)
	}
	src := map[string]string{}
	for _, s := range schema.Notify.Senders {
		src[s.ID] = s.Source
	}
	if src["alarm"] != "code" || src["general"] != "page" || src["system:maxOn"] != "default" {
		t.Errorf("senders %+v", schema.Notify.Senders)
	}
	for _, k := range []string{"send", "channel", "route", "test"} {
		if schema.Notifications[k] == "" {
			t.Errorf("no notifications.%s", k)
		}
	}
	if strings.Contains(schema.Notifications["send"], ":to(") || strings.Contains(schema.Notifications["send"], ":topic(") {
		t.Errorf("old API in the schema: %s", schema.Notifications["send"])
	}
	// without routes connected there is no live part
	srv2 := NewMCPServer(&mockDeviceProvider{}, newMockAccessChecker(), &mockConfigProvider{devMode: true}, &mockMetrics{})
	srv2.SetEnabled(true)
	res, _ = srv2.handleRuntimeSchema(devBotCtx(false), makeCallRequest(nil))
	if strings.Contains(extractText(t, res), `"notify":{`) {
		t.Error("a live part without routes")
	}
}
