### AI / MCP

- **`vclu_registry` shows what is not exposed** - objects imported from Object Manager that nothing exposes (a thermostat, which the import never exposes) are listed under `not_exposed`, each with a line of Lua that exposes it, so an agent can write the `expose(...)` itself. Nothing gets exposed by this, and objects hidden from the bot stay hidden.
