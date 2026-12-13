### Lua runtime

- **`expose():maxOn(seconds)` switches an output off after a set time on** - whoever switched it on: a dashboard, Home Assistant, HomeKit, MCP, module code, an OM script or a wall button (with Sync on; `:maxOn` subscribes the object). A repeated ON does not extend the limit; the start is kept across a restart (an expired window is switched off as soon as the CLU reports) and a Lua reload, which switches nothing off. An off the CLU does not confirm is retried with backoff, logged at error level and sent as a vclu cloud notification. `:maxOn(false)` removes it ([#417](https://github.com/Domktorymysli/vclu/issues/417)).

### MCP

- The `debug_device` prompt points to `:maxOn` for an output that must go off after a set time, instead of the `noAutoOff` tag, which nothing enforces ([#417](https://github.com/Domktorymysli/vclu/issues/417)).
