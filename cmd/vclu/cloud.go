package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Domktorymysli/vclu/pkg/cloud/proto"

	"github.com/Domktorymysli/vclu/pkg/accesscontrol"
	"github.com/Domktorymysli/vclu/pkg/cloud"
	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/homekit"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/luastr"
	"github.com/Domktorymysli/vclu/pkg/web"
)

// deviceName is how this vCLU is shown in the cloud when pairing.
func deviceName(cfg *config.VCLUConfig) string {
	if cfg != nil && cfg.Device != nil && cfg.Device.Name != "" {
		return cfg.Device.Name
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return "vCLU " + h
	}
	return "vCLU"
}

// cloudHealth reports the house's own state to the cloud (protocol "health"),
// which can then alert on what the house cannot report once cut off.
func cloudHealth(started time.Time, mqtt *lua.MQTTManager, satel *lua.SatelManager, hk *homekit.Server) func() proto.Health {
	return func() proto.Health {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		integrations := map[string]string{"mqtt": "off", "satel": "off", "homekit": "off"}
		if mqtt != nil {
			if st := mqtt.Stats(); st.TotalClients > 0 {
				integrations["mqtt"] = okOr(st.ConnectedClients == st.TotalClients)
			}
		}
		if satel != nil {
			integrations["satel"] = okOr(satel.Panel().Connected())
		}
		if hk != nil {
			integrations["homekit"] = okOr(hk.GetStatus().Running)
		}
		return proto.Health{
			UptimeS:      int64(time.Since(started) / time.Second),
			Integrations: integrations,
			MemMB:        int(mem.Sys >> 20),
		}
	}
}

func okOr(ok bool) string {
	if ok {
		return "ok"
	}
	return "error"
}

// cloudBridge gives the Cloud module in Lua the cloud client: notifications out, the last
// presence list in, the on/off switch.
func cloudBridge(c *cloud.Client) lua.CloudBridge {
	return lua.CloudBridge{
		Notify: func(raw string) error {
			var n proto.Notify
			if err := json.Unmarshal([]byte(raw), &n); err != nil {
				return err
			}
			return c.Notify(n)
		},
		Presence: func() string {
			p, ok := c.Presence()
			if !ok {
				return ""
			}
			b, _ := json.Marshal(p.People)
			return string(b)
		},
		SetEnabled:     c.SetEnabledLater,
		Enabled:        c.Enabled,
		ObjectsChanged: c.ObjectsChanged,
	}
}

// automationsLevel is a device's Automations column, sent with it to the cloud.
func automationsLevel(m *accesscontrol.Manager) func(path string) string {
	return func(path string) string { return string(m.GetAccess(accesscontrol.IntegrationAutomations, path)) }
}

// cloudObjects lists the devices exposed with :remote() in Lua, for the cloud's snapshot, each
// with its level for automations: Lua's :automations(), else automations(path) when it is set.
func cloudObjects(engine *lua.LuaEngine, automations func(path string) string) func() ([]proto.Object, error) {
	return func() ([]proto.Object, error) {
		out, err := engine.Execute("JSON.encode(ExposedObjects:remoteList())")
		if err != nil {
			return nil, err
		}
		var list []proto.Object
		if err := json.Unmarshal([]byte(out), &list); err != nil {
			return nil, fmt.Errorf("remoteList: %w", err)
		}
		if automations != nil {
			for i := range list {
				if list[i].Automations == "" {
					list[i].Automations = automations(list[i].Path)
				}
			}
		}
		return list, nil
	}
}

// cloudCommand runs a command from the app in Lua (Cloud._command) as the person: history records
// origin "remote", their cloud id (cmdActor) and the command's id. Lua checks :remote(), the roles,
// the PIN and the deadline again, since the Lua queue may hold the call. noteApp, when set, learns
// the names of the home's cloud apps for the history.
func cloudCommand(engine *lua.LuaEngine, noteApp func(id, name string)) func(proto.Cmd, time.Time) proto.CmdResult {
	return func(cmd proto.Cmd, deadline time.Time) proto.CmdResult {
		actor := cmdActor(cmd.Actor)
		if actor != cmd.Actor.User && noteApp != nil {
			noteApp(cmd.Actor.App.ID, cmd.Actor.App.Name)
		}
		roles := cmd.Actor.Roles
		if roles == nil {
			roles = []string{}
		}
		rolesJSON, _ := json.Marshal(roles)
		// no level is -1, which Lua only reads with set (and refuses there)
		value := -1.0
		if cmd.Value != nil {
			value = *cmd.Value
		}
		out, err := engine.CallAs("remote", actor, cmd.ID, "Cloud._command",
			cmd.Path, cmd.Action, string(rolesJSON), cmd.Confirmed, cmd.Pin, float64(deadline.UnixMilli()), value)
		var res proto.CmdResult
		if err == nil {
			err = json.Unmarshal([]byte(out), &res)
		}
		if err != nil {
			log.Printf("[Cloud] command %s on %q: %v", cmd.Action, cmd.Path, err)
			return proto.CmdResult{Reason: proto.ReasonError}
		}
		return res
	}
}

// cloudStates reads what remote devices are doing for a person (Cloud._states), for the cloud's
// states: a device Lua leaves out, or a list it cannot give, is not in the answer.
func cloudStates(engine *lua.LuaEngine) func(paths, roles []string) []proto.State {
	return func(paths, roles []string) []proto.State {
		pathsJSON, _ := json.Marshal(paths)
		rolesJSON, _ := json.Marshal(roles)
		out, err := engine.Call("Cloud._states", string(pathsJSON), string(rolesJSON))
		var list []proto.State
		if err == nil {
			err = json.Unmarshal([]byte(out), &list)
		}
		if err != nil {
			log.Printf("[Cloud] states: %v", err)
			return nil
		}
		return list
	}
}

// cloudDashboards lists the dashboards marked :remote() in Lua that the cloud may offer (not those
// with cloud = false), for the cloud's tiles.
func cloudDashboards(engine *lua.LuaEngine) func() []proto.DashboardInfo {
	return func() []proto.DashboardInfo {
		out, err := engine.Execute(`Dashboard.API.remoteList("cloud")`)
		var list []proto.DashboardInfo
		if err == nil {
			err = json.Unmarshal([]byte(out), &list)
		}
		if err != nil {
			log.Printf("[Cloud] remote dashboards: %v", err)
			return nil
		}
		return list
	}
}

// cloudAppActions lists the plugin actions the user lets the cloud call (PluginSandbox in Lua),
// then the actions of calendars with :remote() ("calendar/<id>", Calendar._remoteActions);
// pluginName, when set, names each plugin from its manifest.
func cloudAppActions(engine *lua.LuaEngine, pluginName func(id string) any) func() []proto.AppActionInfo {
	return func() []proto.AppActionInfo {
		list := []proto.AppActionInfo{} // nil only when it could not be made
		for _, script := range []string{"PluginSandbox:remoteActions()", "return Calendar._remoteActions()"} {
			out, err := engine.Execute(script)
			var some []proto.AppActionInfo
			if err == nil {
				err = json.Unmarshal([]byte(out), &some)
			}
			if err != nil {
				log.Printf("[Cloud] plugin actions (%s): %v", script, err)
				return nil
			}
			list = append(list, some...)
		}
		if pluginName != nil {
			for i := range list {
				list[i].PluginName = pluginName(list[i].Plugin)
			}
		}
		return list
	}
}

// appActionMessages are shown to the person when vCLU refuses a call.
var appActionMessages = map[string]string{
	proto.ReasonNotFound:    "Nie ma takiej akcji.",
	proto.ReasonForbidden:   "Ta akcja nie jest dostępna z chmury.",
	proto.ReasonInvalid:     "Nieprawidłowe dane dla tej akcji.",
	proto.ReasonConfirm:     "Potwierdź polecenie.",
	proto.ReasonPinRequired: "Podaj PIN.",
	proto.ReasonPinWrong:    "Zły PIN.",
	proto.ReasonRateLimited: "Za dużo błędnych PIN-ów. Spróbuj za chwilę.",
	proto.ReasonExpired:     "Polecenie przyszło za późno.",
	proto.ReasonError:       "Nie udało się.",
}

// cloudAppAction runs a plugin action from the cloud in Lua (PluginSandbox._callRemote) as the
// person: Lua checks the grant, the roles, the PIN, the params, the confirmation and the deadline.
func cloudAppAction(engine *lua.LuaEngine, noteApp func(id, name string)) func(proto.AppAction, time.Time) proto.AppActionResult {
	return func(a proto.AppAction, deadline time.Time) proto.AppActionResult {
		actor := cmdActor(a.Actor)
		if actor != a.Actor.User && noteApp != nil {
			noteApp(a.Actor.App.ID, a.Actor.App.Name)
		}
		roles := a.Actor.Roles
		if roles == nil {
			roles = []string{}
		}
		rolesJSON, _ := json.Marshal(roles)
		params := a.Params
		if params == nil {
			params = map[string]any{}
		}
		paramsJSON, err := json.Marshal(params)
		if err != nil {
			return proto.AppActionResult{Reason: proto.ReasonInvalid, Message: appActionMessages[proto.ReasonInvalid]}
		}
		// bounded by the call's deadline, as MCP bounds the same action: a slow one does not hold the Lua loop
		script := fmt.Sprintf("return PluginSandbox._callRemote(%s, %s, %s, %t, %s, %d, %s)", luastr.Quote(a.Plugin),
			luastr.Quote(a.Name), luastr.Quote(string(paramsJSON)), a.Confirmed, luastr.Quote(string(rolesJSON)),
			deadline.UnixMilli(), luastr.Quote(a.Pin))
		// a calendar's actions: Calendar checks the person itself (owner and admins add whatever its roles)
		if strings.HasPrefix(a.Plugin, proto.CalendarActions) {
			script = fmt.Sprintf("return Calendar._callRemote(%s, %s, %s, %t, %s, %s, %d)", luastr.Quote(a.Plugin),
				luastr.Quote(a.Name), luastr.Quote(string(paramsJSON)), a.Confirmed, luastr.Quote(string(rolesJSON)),
				luastr.Quote(a.Actor.Role), deadline.UnixMilli())
		}
		out, err := engine.ExecuteAsWithTimeout("remote", actor, a.ID, script, time.Until(deadline))
		var r struct {
			Result any    `json:"result"`
			Error  string `json:"error"`
			Code   string `json:"code"`
		}
		if err == nil {
			err = json.Unmarshal([]byte(out), &r)
		}
		if err != nil {
			log.Printf("[Cloud] plugin action %s %s: %v", a.Plugin, a.Name, err)
			reason := proto.ReasonError
			if !time.Now().Before(deadline) {
				reason = proto.ReasonExpired
			}
			return proto.AppActionResult{Reason: reason, Message: appActionMessages[reason]}
		}
		if r.Code == "" {
			return proto.AppActionResult{OK: true, Result: r.Result}
		}
		reason := r.Code
		if reason == "failed" {
			reason = proto.ReasonError
		}
		msg := appActionMessages[reason]
		if reason == proto.ReasonError && r.Error != "" {
			msg = r.Error // the plugin's own words
		}
		if msg == "" {
			reason, msg = proto.ReasonError, appActionMessages[proto.ReasonError]
		}
		return proto.AppActionResult{Reason: reason, Message: msg}
	}
}

// cloudPresence hands each presence list to Cloud._presence, which tells the scripts who came
// and who left.
func cloudPresence(engine *lua.LuaEngine) func(proto.Presence) {
	return func(p proto.Presence) {
		b, _ := json.Marshal(p.People)
		if _, err := engine.Call("Cloud._presence", string(b)); err != nil {
			log.Printf("[Cloud] presence: %v", err)
		}
	}
}

// cloudNotifyAction runs a pressed notification button in Lua (Cloud._action) as the person
// who pressed it: history records origin "remote" and their cloud id.
func cloudNotifyAction(engine *lua.LuaEngine) func(proto.NotifyAction) proto.NotifyActionResult {
	return func(a proto.NotifyAction) proto.NotifyActionResult {
		out, err := engine.CallAs("remote", a.Actor.User, a.ID, "Cloud._action", a.Notify, a.Action, a.Actor.User, a.Actor.Name, a.Actor.Role)
		var res proto.NotifyActionResult
		if err == nil {
			err = json.Unmarshal([]byte(out), &res)
		}
		if err != nil {
			log.Printf("[Cloud] notification button %s/%s: %v", a.Notify, a.Action, err)
			return proto.NotifyActionResult{Reason: proto.ReasonError}
		}
		return res
	}
}

// startLocalAccess turns on local tokens for the app (pkg/web/local.go) and starts the LAN
// listener for them: at once when vCLU is paired or has clients of the device API, otherwise
// with the first token or client. nil when cloud.localPort is -1 or the certificate cannot be made.
// appIDRe is a cloud app's id (proto.ActorApp): digits, nothing to inject into the history.
var appIDRe = regexp.MustCompile(`^[0-9]{1,18}$`)

// cmdActor is who history records for a command: the person (cloud:<id>), or a home's cloud app
// acting for them (via home_app) as app:<id>@cloud:<id>, so a program is told from their phone.
func cmdActor(a proto.Actor) string {
	if a.Via == "home_app" && a.App != nil && appIDRe.MatchString(a.App.ID) {
		return "app:" + a.App.ID + "@" + a.User
	}
	return a.User
}

func startLocalAccess(webSrv *web.Server, dir string, cfg *config.VCLUConfig) *web.LocalAccess {
	var cc *config.VCLUCloudConfig
	if cfg != nil {
		cc = cfg.Cloud
	}
	port := cc.LocalListenPort()
	if port == 0 {
		return nil
	}
	la, tlsCfg, err := web.NewLocalAccess(dir, port)
	if err != nil {
		log.Printf("[Cloud] no app access on the LAN: %v", err)
		return nil
	}
	var once sync.Once
	listen := func() {
		once.Do(func() {
			srv := &http.Server{
				Addr: ":" + strconv.Itoa(port), Handler: webSrv.LocalHandler(), TLSConfig: tlsCfg,
				ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute,
			}
			go func() {
				log.Printf("[Cloud] app access on the LAN: %s", la)
				if err := srv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
					log.Printf("[Cloud] LAN listener for the app: %v", err)
				}
			}()
		})
	}
	la.OnIssue = listen
	webSrv.SetLocalAccess(la)
	if cc.IsPaired() || (cfg != nil && len(cfg.Clients) > 0) {
		listen() // the device API's clients need no pairing
	}
	return la
}

// cloudMembers hands the cloud's members lists to the local tokens; nil, offering none, when
// they are off.
// cloudSeen tells local access the cloud is there each time a health report goes out on a working
// connection: local tokens stop after a week without it.
func cloudSeen(la *web.LocalAccess, health func() proto.Health) func() proto.Health {
	if la == nil {
		return health
	}
	return func() proto.Health {
		la.CloudSeen()
		return health()
	}
}

func cloudMembers(la *web.LocalAccess) func(proto.Members) {
	if la == nil {
		return nil
	}
	return la.SetMembers
}

// cloudForgotten ends the app's local tokens with the pairing they came from.
func cloudForgotten(la *web.LocalAccess) func() {
	if la == nil {
		return nil
	}
	return la.Revoke
}
