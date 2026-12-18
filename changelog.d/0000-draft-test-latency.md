### Lua runtime

- **A reload with many objects is faster** - exposing an object checked its MQTT topic against every exposed object, so a house's start and every reload got slower with the square of its objects (about 0.6 s for 470 objects, 10 s for 2000). Now each check is a lookup.

### MCP

- **`vclu_draft_test` does not wait for a busy runtime** - the test takes the house's live objects from the running Lua; while a long callback or a CLU call keeps it busy, the test now waits 0.3 s and then uses the snapshot from the previous test (up to 5 minutes old, said so in `logs`) instead of waiting the callback out.
