### Plugins

- **A plugin's WebSocket reaches a service on the vclu machine** - `plugin:websocket("ws://127.0.0.1:5580/ws")` connects when the plugin lists port 5580 in `plugin.json`'s `lan.ports`, as its HTTP does; this also holds for the machine's LAN address, `::1` and a name resolving to the machine. Without the list, and on vclu's own ports (panel, API, MCP, MQTT), it is still refused, with the reason in the error ([#338](https://github.com/Domktorymysli/vclu/issues/338)).
