package main

import (
	"log"

	"github.com/Domktorymysli/vclu/pkg/config"
	mattercontroller "github.com/Domktorymysli/vclu/pkg/matter/controller"
	"github.com/Domktorymysli/vclu/pkg/server"
)

// newMatterController loads the Matter devices paired on the Matter devices page and starts
// their subscriptions. A device added or removed reloads Lua, so its objects follow.
func newMatterController(dir string, mc *config.VCLUConfig, srv *server.Server) *mattercontroller.Manager {
	o := mattercontroller.Options{Dir: dir}
	if mc != nil && mc.Matter != nil {
		o.Interface, o.AllowTestDevices = mc.Matter.Interface, mc.Matter.ControllerTestDevices
	}
	o.OnDevicesChanged = func() {
		if err := srv.Reload(); err != nil {
			log.Printf("[Matter controller] Lua not reloaded after a device change: %v", err)
		}
	}
	m := mattercontroller.New(o)
	if err := m.Start(); err != nil {
		log.Printf("Warning: Matter controller not started: %v", err)
	}
	return m
}
