package lua

import (
	neturl "net/url"

	"github.com/Domktorymysli/vclu/pkg/camera"
	lua "github.com/yuin/gopher-lua"
)

// registerCameraFunctions registers the __go_camera_register bridge function.
// Called from Lua's Camera.register() to register a camera in the Go manager.
func registerCameraFunctions(L *lua.LState, cm *camera.Manager) {
	if cm == nil {
		return
	}

	// __go_camera_register(id, url, auth, username, password, streams, streamUsername, streamPassword)
	// streams: a list of {name, url} in the order Camera.lua gives them (checked there)
	L.SetGlobal("__go_camera_register", L.NewFunction(func(L *lua.LState) int {
		id := L.CheckString(1)
		url := L.CheckString(2)
		auth := L.OptString(3, "")
		username := L.OptString(4, "")
		password := L.OptString(5, "")
		var streams []camera.Stream
		if t, ok := L.Get(6).(*lua.LTable); ok {
			for i := 1; i <= t.Len(); i++ {
				st, ok := t.RawGetInt(i).(*lua.LTable)
				if !ok {
					continue
				}
				name, _ := st.RawGetString("name").(lua.LString)
				u, _ := st.RawGetString("url").(lua.LString)
				if name != "" && u != "" {
					// Camera.lua checks the scheme; what Go cannot parse would be listed to
					// the apps and then never handed out
					if _, err := neturl.Parse(string(u)); err != nil {
						L.RaiseError("Camera.register(%q): stream %q is not a valid URL", id, string(name))
					}
					streams = append(streams, camera.Stream{Name: string(name), URL: string(u)})
				}
			}
		}

		cm.Register(&camera.Camera{
			ID:             id,
			URL:            url,
			Auth:           auth,
			Username:       username,
			Password:       password,
			Streams:        streams,
			StreamUsername: L.OptString(7, ""),
			StreamPassword: L.OptString(8, ""),
		})

		return 0
	}))

	// __go_camera_clear() — called on reload to clear all registrations
	L.SetGlobal("__go_camera_clear", L.NewFunction(func(L *lua.LState) int {
		cm.Clear()
		return 0
	}))
}
