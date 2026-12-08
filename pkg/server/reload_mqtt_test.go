package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Domktorymysli/vclu/pkg/config"
	"github.com/Domktorymysli/vclu/pkg/lua"
)

// newReloadServer is a server with an engine and the given MQTT settings, for the reload paths.
func newReloadServer(t *testing.T, client *config.VCLUMQTTClientConfig, broker *config.VCLUMQTTBrokerConfig) (*Server, *lua.LuaEngine) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"a", "modules"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if client != nil {
		if err := config.SaveMQTTClientConfig(dir, client); err != nil {
			t.Fatal(err)
		}
	}
	if broker != nil {
		if err := config.SaveMQTTBrokerConfig(dir, broker); err != nil {
			t.Fatal(err)
		}
	}
	engine := lua.NewLuaEngine()
	t.Cleanup(engine.Close)
	return &Server{
		serverDir:    dir,
		deviceConfig: &config.CLUDeviceConfig{FirmwareVersionStr: "test"},
		luaEngine:    engine,
	}, engine
}

// A reset from Object Manager and a manual reload set the HA integration and the default MQTT
// access up in the new Lua state: the connection survives them, so no onConnect does (#380).
func TestReloadPathsSetUpMQTTIntegration(t *testing.T) {
	paths := map[string]func(*Server) error{
		"reset from OM": func(s *Server) error { s.reloadLuaEngine(); return nil },
		"manual reload": func(s *Server) error { return s.Reload() },
	}
	for name, reload := range paths {
		t.Run(name+", external broker", func(t *testing.T) {
			s, engine := newReloadServer(t, &config.VCLUMQTTClientConfig{
				Enabled: true, Host: "192.0.2.1", Port: 1883, HAIntegration: true, DefaultAccess: "readonly",
			}, nil)
			if err := reload(s); err != nil {
				t.Fatal(err)
			}
			if got, _ := engine.Execute(`tostring(HAIntegration.isEnabled())`); got != "true" {
				t.Errorf("HA integration after the reload: %q, want true", got)
			}
			if got, _ := engine.Execute(`tostring(AccessControl.DEFAULT_MQTT)`); got != "readonly" {
				t.Errorf("default MQTT access after the reload: %q, want readonly", got)
			}
		})
		t.Run(name+", embedded broker", func(t *testing.T) {
			s, engine := newReloadServer(t, nil, &config.VCLUMQTTBrokerConfig{Enabled: true, Port: 1883})
			if err := reload(s); err != nil {
				t.Fatal(err)
			}
			if got, _ := engine.Execute(`tostring(HAIntegration.isEnabled())`); got != "true" {
				t.Errorf("HA integration after the reload: %q, want true", got)
			}
		})
		t.Run(name+", HA off", func(t *testing.T) {
			s, engine := newReloadServer(t, &config.VCLUMQTTClientConfig{Enabled: true, Host: "192.0.2.1"}, nil)
			if err := reload(s); err != nil {
				t.Fatal(err)
			}
			if got, _ := engine.Execute(`tostring(HAIntegration.isEnabled())`); got == "true" {
				t.Error("HA integration set up with haIntegration off")
			}
		})
	}
}

// The HA integration publishes the discovery by the default access, so it is set first; an
// empty host falls back to localhost as at the start.
func TestSetupMQTTIntegrationOrderAndDefaults(t *testing.T) {
	s, engine := newReloadServer(t, &config.VCLUMQTTClientConfig{
		Enabled: true, HAIntegration: true, DefaultAccess: "hidden",
	}, nil)
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Execute(`
		local setup = HAIntegration.setup
		HAIntegration.setup = function(m) __access_at_setup = tostring(AccessControl.DEFAULT_MQTT); return setup(m) end
		AccessControl.DEFAULT_MQTT = nil`); err != nil {
		t.Fatal(err)
	}
	s.setupMQTTLua()
	if got, _ := engine.Execute(`__access_at_setup`); got != "hidden" {
		t.Errorf("default MQTT access when HA is set up: %q, want hidden", got)
	}
	if got, _ := engine.Execute(`MQTT:getUrl()`); got != "tcp://localhost" {
		t.Errorf("host with an empty config: %q, want tcp://localhost", got)
	}
}
