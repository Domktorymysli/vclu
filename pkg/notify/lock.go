package notify

import "time"

// DeviceLocked records that wrong PINs from the app (cloud or LAN) locked device path for wait.
func DeviceLocked(n Notifier, path string, wait time.Duration) {
	path = clip(path)
	until := time.Now().Add(wait).UTC().Truncate(time.Second).Format(time.RFC3339)
	n.Add(Entry{
		Kind: KindEvent, Source: SourceLock, Level: LevelWarning, Key: "lock:device:" + path,
		Msg: MsgLockDevice, Params: map[string]string{"device": path, "until": until}, Link: "/settings",
	})
}

// ActionLocked records that wrong PINs from the app locked a plugin's action for wait.
func ActionLocked(n Notifier, plugin, action string, wait time.Duration) {
	plugin, action = clip(plugin), clip(action)
	until := time.Now().Add(wait).UTC().Truncate(time.Second).Format(time.RFC3339)
	n.Add(Entry{
		Kind: KindEvent, Source: SourceLock, Level: LevelWarning, Key: "lock:action:" + plugin + ":" + action,
		Msg: MsgLockAction, Params: map[string]string{"plugin": plugin, "action": action, "until": until}, Link: "/plugins",
	})
}
