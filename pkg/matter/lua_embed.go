package matter

import _ "embed"

// Lua the bridge runs, kept in lua/ (AGENTS.md rule 4): the file followed by a call.
//
//go:embed lua/command.lua
var commandLua string
