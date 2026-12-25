### MQTT

- **A module's MQTT subscription made at start is not lost** - after a restart the log no longer says `subscribe '...' failed: client MQTT not found` for subscriptions modules make before the client connects, and the connection event that makes them is no longer dropped when many subscriptions start at once, which left a module without messages until a reload ([#491](https://github.com/Domktorymysli/vclu/issues/491)).
