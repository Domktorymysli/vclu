//go:build race

package tftp

// raceEnabled: the race detector reports pin/tftp's own send/close race in single-port mode.
const raceEnabled = true
