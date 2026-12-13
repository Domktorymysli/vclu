### HomeKit

- **A device vclu knows nothing about shows "No Response", not off** - before its first report, and while its CLU does not answer, every HomeKit accessory (switch, light, dimmer, cover, sensors, fan, thermostat) answers "not responding" instead of off, 0 %, closed or 0 °C. Users will see "No Response" on tiles right after a restart (until the CLU reports) and when a CLU is unplugged; automations no longer act on a made-up "off" ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

### Home Assistant

- **Each CLU has its own availability** - `vclu/clu/<serial>/availability` (`online`/`offline`, retained) is listed with `vclu/status` in the discovery of the CLU's objects (`availability_mode: all`) and published again on every MQTT reconnect, so they become unavailable in Home Assistant when their CLU stops answering, not only when vclu stops. A light, dimmer, fan, cover, lock or garage door whose value is below 0 is `None` (unknown) instead of `OFF`, as switches and sensors already were; a temperature below 0 stays a reading ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

### Grenton

- **vclu notices a CLU that stops answering** - any answer (a command reply, a report, a renewal answer, a poll) marks a CLU available; three missed answers in a row (renewals, polls, firmware checks) and a minute without any mark it unavailable with a log line, so a single lost packet changes nothing. Scripts read it with `ExposedHandle:isAvailable()` and StateBus `availability_changed` `{clu, available}` ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

### Dashboards

- **Unknown is not "all off"** - an area toggle of a device never reported has no value, an area widget whose CLU does not answer shows "offline", and a room tile whose devices are unknown says "no reading" instead of "all off". Panels show `--` for such a value instead of OFF ([#418](https://github.com/Domktorymysli/vclu/issues/418)).

### AI agents (MCP)

- **Device answers say whether the device is reachable** - `vclu_devices` and `vclu_device_get` give `state: null` for a device never reported, `available` (false while its CLU does not answer) and `last_seen` (when its CLU last reported it) ([#418](https://github.com/Domktorymysli/vclu/issues/418)).
