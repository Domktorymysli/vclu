### Home Assistant

- **A retained command is not executed** - a command left retained on the broker (`.../set`, brightness, position, tilt, target temperature on `vclu/exposed/...`) is resent on every subscribe, so vclu switched the device again after each reconnect or restart. It is now ignored with a warning in the log; commands sent the usual way work as before. vclu's discovery never asks Home Assistant to retain commands; a manually configured MQTT entity with `retain: true`, Node-RED with "retain" or `mosquitto_pub -r` did. To clear one: `mosquitto_pub -r -n -t <topic>` ([#416](https://github.com/Domktorymysli/vclu/issues/416)).

### Plugins

- `plugin:mqttSubscribe` callbacks get `(topic, payload, qos, retain)` and `plugin:mqttClient`'s `onMessage` gets `(topic, payload, retain)`, so a plugin that takes commands can leave a retained one alone ([#416](https://github.com/Domktorymysli/vclu/issues/416)).
