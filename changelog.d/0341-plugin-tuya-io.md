### Plugins

- **MQTT to a broker on the internet, UDP listen ports, `Crypto.crc32`** - what a Tuya plugin needs: `plugin:mqttClient("mqtts://host:8883", {clientId, username, password})` reaches a broker on the plugin's `permissions.internet` list, over TLS only and never on the local network; `"udp": {"listen": [6667]}` lets `plugin:udpSocket{port = 6667}` hear devices on the local network (shown and allowed in the panel like the broadcast ports); `Crypto.crc32(bytes)` gives the CRC-32 of local Tuya frames ([#341](https://github.com/Domktorymysli/vclu/issues/341)).
