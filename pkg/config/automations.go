package config

import "path/filepath"

// What an MCP bot may do with automations (MCPBot.Automations).
const (
	BotAutomationsOff  = "off"
	BotAutomationsOn   = "on"
	BotAutomationsOnly = "only" // automations and reading devices, nothing else
)

// AutomationsMode is b's setting; empty is on, anything unknown off.
func (b *MCPBot) AutomationsMode() string {
	switch b.Automations {
	case "":
		return BotAutomationsOn
	case BotAutomationsOn, BotAutomationsOnly:
		return b.Automations
	}
	return BotAutomationsOff
}

// ValidBotAutomations reports whether s is a bot setting.
func ValidBotAutomations(s string) bool {
	return s == BotAutomationsOff || s == BotAutomationsOn || s == BotAutomationsOnly
}

// AutomationsOn is the home's switch; decided is false for a config that never said.
func (c *VCLUConfig) AutomationsOn() (on, decided bool) {
	if c == nil || c.Automations == nil {
		return false, false
	}
	if c.Automations.Disabled {
		return false, true
	}
	if c.Automations.Enabled == nil {
		return false, false
	}
	return *c.Automations.Enabled, true
}

// AutomationsAppOn reports whether members may write automations from the cloud app; read on
// every call, so the switch needs no restart. An unreadable config counts as off.
func AutomationsAppOn(cluDir string) bool {
	mc, err := ReadMasterConfig(cluDir)
	if err != nil || mc == nil || mc.Automations == nil {
		return false
	}
	return mc.Automations.App
}

// SetAutomations writes the home's switch and the app's setting.
func SetAutomations(cluDir string, on, app bool) error {
	return UpdateMasterConfig(cluDir, func(c *VCLUConfig) error {
		if c.Automations == nil {
			c.Automations = &VCLUAutomationsConfig{}
		}
		c.Automations.Enabled, c.Automations.Disabled, c.Automations.App = &on, false, app
		return nil
	})
}

// DecideAutomations is the switch of a config that never said: on (with the app) when
// <clu>/automations holds any, so an upgrade stops nothing; off on a new install. The choice
// is written, so it does not change later.
// An unreadable config decides nothing: kept automations stay on until it can be read.
func DecideAutomations(cluDir string) (bool, error) {
	files, _ := filepath.Glob(filepath.Join(cluDir, "automations", "*.lua"))
	kept := len(files) > 0
	mc, err := ReadMasterConfig(cluDir)
	if err != nil {
		return kept, err
	}
	if on, decided := mc.AutomationsOn(); decided {
		return on, nil
	}
	if mc == nil {
		return kept, nil // before the first start's wizard: decided once there is a config
	}
	return kept, SetAutomations(cluDir, kept, kept)
}
