### Plugins

- **Several MQTT callbacks per topic, and the connection state** - `plugin:mqttSubscribe` takes
  any number of callbacks on one topic, each gets every message, and returns a function that
  unsubscribes that callback; the last one releases the subscription. A second callback on a
  topic is now added instead of replacing the first (API 1's `MQTT:subscribe` still replaces).
  `plugin:mqttConnected()` and `plugin:onMqttConnection(function(connected) end)` tell a plugin
  with the `mqtt` permission when vclu's MQTT client loses or regains the broker ([#304](https://github.com/Domktorymysli/vclu/issues/304)).
