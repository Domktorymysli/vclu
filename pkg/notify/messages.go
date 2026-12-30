package notify

import "strings"

// Messages: the panel translates Msg (web/locales, "notify.*") with Params.
const (
	MsgUpdate = "notify.update.available" // version
	// the result of an update from the panel: version, from, url (the release page)
	MsgUpdateDone          = "notify.update.done"
	MsgUpdateRolledBack    = "notify.update.rolled_back"
	MsgUpdateRestoreFailed = "notify.update.restore_failed"
	MsgUpdateFailed        = "notify.update.failed"
	MsgPluginUpdates       = "notify.plugin.updates"     // count, plugins (up to 3 names, "+N"), updates (JSON)
	MsgPluginPerms         = "notify.plugin.permissions" // count, plugins (up to 3 ids, "+N")
	MsgPluginSuspend       = "notify.plugin.suspended"   // plugin
	MsgModule              = "notify.module.failed"      // module
	MsgLog                 = "notify.log.error"          // source
	MsgLogPlain            = "notify.log.error_plain"    // no source in the line
	MsgLogin               = "notify.login.failed"       // ip
	MsgLockLogin           = "notify.lock.login"         // ip, until
	MsgLockPIN             = "notify.lock.pin"           // dashboard, until
	MsgLockToken           = "notify.lock.token"         // ip
	MsgLockDevice          = "notify.lock.device"        // device, until
	MsgLockAction          = "notify.lock.action"        // plugin, action, until
	MsgSuppressed          = "notify.suppressed"         // count, source
)

// english are the title and body of each message, for a client without the panel's texts.
var english = map[string][2]string{
	MsgUpdate:              {"vclu {version} is available", "A new version of vclu is out."},
	MsgUpdateDone:          {"Updated to vclu {version}", "The update from the panel is done."},
	MsgUpdateRolledBack:    {"Update to {version} rolled back", "vclu {version} did not start; {from} was restored and changes made during the update were discarded."},
	MsgUpdateRestoreFailed: {"Update to {version} rolled back without the configuration", "vclu {version} did not start; {from} runs again, but its configuration could not be restored from the backup."},
	MsgUpdateFailed:        {"Update to {version} failed", "vclu was not updated."},
	MsgPluginUpdates:       {"Plugin updates: {count} ({plugins})", "Newer versions of installed plugins are out."},
	MsgPluginPerms:         {"Plugins waiting for permissions: {count} ({plugins})", "They ask for permissions you have not allowed yet and run without them until you allow them on the plugins page."},
	MsgPluginSuspend:       {"Plugin {plugin} suspended", "Its code went over the time limit 3 times in 10 minutes; it stays off until you turn it on on the plugins page."},
	MsgModule:              {"Module {module} did not load", ""},
	MsgLog:                 {"Error in the log: {source}", ""},
	MsgLogPlain:            {"Error in the log", ""},
	MsgLogin:               {"Failed login to the panel", "From {ip}."},
	MsgLockLogin:           {"Panel login locked for {ip}", "Too many failed logins, locked until {until}."},
	MsgLockPIN:             {"PIN of dashboard {dashboard} locked", "Too many wrong PINs, locked until {until}."},
	MsgLockDevice:          {"PIN of {device} locked", "Too many wrong PINs from the app, locked until {until}."},
	MsgLockAction:          {"PIN of action {action} of plugin {plugin} locked", "Too many wrong PINs from the app, locked until {until}."},
	MsgLockToken:           {"Invalid tokens from {ip}", "Too many invalid tokens of the device API, answered with 429."},
	MsgSuppressed:          {"{count} notifications skipped", "Too many from {source} in an hour."},
}

func render(msg string, params map[string]string, title bool) string {
	t, ok := english[msg]
	if !ok {
		return ""
	}
	s := t[1]
	if title {
		s = t[0]
	}
	for k, v := range params {
		s = strings.ReplaceAll(s, "{"+k+"}", v)
	}
	return s
}
