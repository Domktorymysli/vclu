package main

import (
	"log"
	"path/filepath"

	"github.com/Domktorymysli/vclu/pkg/logstream"
	"github.com/Domktorymysli/vclu/pkg/lua"
	"github.com/Domktorymysli/vclu/pkg/mcp"
	"github.com/Domktorymysli/vclu/pkg/notify"
	"github.com/Domktorymysli/vclu/pkg/plugins"
	"github.com/Domktorymysli/vclu/pkg/web"
)

// notifications is the panel's bell with its sources, passed on to Notifications.on handlers.
type notifications struct {
	store   *notify.Store
	toLua   *notify.LuaBridge
	stopLog func()
}

func startNotifications(cluDir string, engine *lua.LuaEngine, logs *logstream.LogStream, webSrv *web.Server) *notifications {
	n := &notifications{store: notify.New(notify.Options{Path: notify.Path(cluDir), ConfigDir: cluDir})}
	n.toLua = notify.NewLuaBridge(func(js string) error {
		_, err := engine.Call("Notifications._deliver", js)
		return err
	})
	n.store.Subscribe(n.toLua.Deliver)
	n.stopLog = logs.AddHook(notify.LogHook(n.store))
	engine.SetModuleLoadHandler(lua.ModuleNotices(n.store, filepath.Join(cluDir, "modules")))
	webSrv.SetNotifier(n.store)
	return n
}

// pinLocked is CloudBridge.PINLocked.
func (n *notifications) pinLocked(l lua.PINLock) {
	if l.Kind == "action" {
		notify.ActionLocked(n.store, l.Plugin, l.Action, l.Wait)
		return
	}
	notify.DeviceLocked(n.store, l.Path, l.Wait)
}

// pluginsLoaded resolves the update notices of plugins that are now at a newer version.
func pluginsLoaded(webSrv *web.Server, loader *plugins.Loader) {
	loaded := map[string]string{}
	for id, p := range loader.GetLoadedPlugins() {
		loaded[id] = p.Manifest.Version
	}
	webSrv.PluginsReloaded(loaded)
}

// Close stops the sources and writes what is left.
func (n *notifications) Close() {
	n.stopLog()
	n.toLua.Close()
	if err := n.store.Close(); err != nil {
		log.Printf("Error writing notifications: %v", err)
	}
}

// startNotifyRoutes loads the page's notification routes (decision 0006) and connects Lua, the
// Powiadomienia page and the MCP schema to them. Before plugins load: their channels register then.
func startNotifyRoutes(cluDir string, engine *lua.LuaEngine, webSrv *web.Server, mcpSrv *mcp.MCPServer) {
	rs := notify.NewRouteStore(notify.RoutesPath(cluDir), nil)
	engine.SetNotify(lua.NotifyBridge{Plan: rs.PlanJSON, Registry: rs.SetRegistryJSON, Count: rs.Count})
	webSrv.SetNotifyRoutes(rs, func(channel, title string) (string, error) {
		return engine.Call("Notify._test", channel, title)
	})
	mcpSrv.SetNotifyRoutes(rs)
}
