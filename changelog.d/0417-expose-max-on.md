### Lua runtime

- **`expose():maxOn(seconds)` switches an output off after a set time on** - whoever switched it on: a dashboard, Home Assistant, HomeKit, MCP, module code, an OM script or a wall button (`:maxOn` subscribes the object, also with Sync off). A repeated ON does not extend the limit; the window runs on a monotonic clock and its start is kept across a restart (an expired window is switched off as soon as the CLU reports) and a Lua reload, which switches nothing off. An off is checked a few seconds later; one that does not happen is retried with backoff and, from the second failure, logged at error level and sent as a vclu cloud notification. A hidden object is guarded too. `:maxOn(false)` removes it ([#417](https://github.com/Domktorymysli/vclu/issues/417)).

### MCP

- The `debug_device` prompt points to `:maxOn` for an output that must go off after a set time, instead of the `noAutoOff` tag, which nothing enforces ([#417](https://github.com/Domktorymysli/vclu/issues/417)).
