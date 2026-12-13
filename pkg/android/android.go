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

// Install fixes what is missing, before the first lookup or TLS connection, and returns one log
// line per change; on a regular Linux it changes nothing.
func Install() []string {
	var notes []string
	if servers, source := installDNS(); len(servers) > 0 {
		notes = append(notes, "No /etc/resolv.conf: names are resolved by "+strings.Join(servers, ", ")+" ("+source+")")
	}
	if env, path := installCerts(); env != "" {
		notes = append(notes, "No CA certificates in the Linux paths: "+env+"="+path)
	}
	return notes
}
