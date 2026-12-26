//go:build race

package lua

// raceEnabled skips wall-clock budget tests: the race detector slows Lua 5-10x.
const raceEnabled = true
