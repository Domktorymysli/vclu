// Package android makes the linux build of vclu work on Android, in Termux or from adb (#414):
// Android has no /etc/resolv.conf and keeps its CA certificates outside the Linux paths.
package android

import (
	"os"
	"strings"
)

const termuxPrefix = "/data/data/com.termux/files/usr"

func prefix() string {
	if p := os.Getenv("PREFIX"); p != "" {
		return p
	}
	return termuxPrefix
}

// onAndroid: Android sets ANDROID_ROOT for every process, adb shell and Termux included.
func onAndroid() bool {
	if os.Getenv("ANDROID_ROOT") != "" {
		return true
	}
	_, err := os.Stat("/system/build.prop")
	return err == nil
}

// Install fixes what is missing, before the first lookup or TLS connection, and returns one log
// line per change. Only on Android: on a Linux whose resolv.conf is not there yet at start
// (a resolver still starting) Go's own retry is the right answer, not public servers for good.
func Install() []string {
	if !onAndroid() {
		return nil
	}
	var notes []string
	if servers, source := installDNS(); len(servers) > 0 {
		notes = append(notes, "No /etc/resolv.conf: names are resolved by "+strings.Join(servers, ", ")+" ("+source+")")
	}
	if env, path := installCerts(); env != "" {
		notes = append(notes, "No CA certificates in the Linux paths: "+env+"="+path)
	}
	return notes
}
