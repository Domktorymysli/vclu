# pkg/homekit: HomeKit bridge

## The Home app caches names and layout
It re-reads accessories only when the bridge's configuration number changes, and a rename alone
does not change the HAP configuration hash. `bumpOnRename` in `server.go` raises the number when
names change; keep new name sources going through it.

## Accessory ids are forever
Rooms and automations in the Home app hang on the accessory id. Ids are kept per path in
`aid_store.go`; never reuse the id of a removed object and never derive ids from map order.

## Names arrive after start
Some names (Satel zones) come from the device seconds after vCLU starts, when the bridge is already
built. A name given in `expose()` wins over a name from a device; the bridge must pick up later
renames.

## A colour is two writes
The Home app sends Hue and Saturation separately; `addColor` in `color.go` waits
`colorWriteDelay` and sends one `setColor`, or the CLU gets two colours in a row. Tests replace
`afterColorWrite` instead of sleeping (`color_test.go`). A new characteristic on an existing
accessory changes the configuration number: keep it to the objects that need it.

## A thermostat changes without a state change
Its target and mode change alone (holiday, schedule), with no `state_changed`: the
`object_exposed` hook in `bootstrap_go.lua` notifies on its `CHANGE_EVENTS`, and the bridge reads
target, mode and temperature with `current_climate.lua` (`climate.go`). In set point mode the
target shown is the set point, so a write from the Home app does not jump back while a polled
CLU has not reported TargetTemp yet (`TestThermostatTargetFromHomeApp`).

## Satel is read-only here on purpose
A write from the Home app would change vCLU's state without sending anything to the alarm panel.

## A click is an event, not a state
An exposed `click` is a StatelessProgrammableSwitch with no `UpdateFunc`: state changes and the
periodic refresh never touch it. Its clicks come as `__go_homekit_notify(path, code, "click")`
from the `clicked` hook in `bootstrap_go.lua` and are queued in order (`NotifyStateChange`), not
merged per path as values are; the same kind twice is sent twice (`TestClickReachesHomeKit`).

## Unknown is "not responding", never hap's default
hap has no unknown value: a characteristic never set reads off, 0 or closed. `answerUnknown`
(`accessory_factory.go`) wraps every accessory but a scene or click: NaN through `UpdateFunc`
(nil from `__go_homekit_notify`, `readState`'s unknown) makes its characteristics answer
`JsonStatusServiceCommunicationFailure`. A thermostat's temperature and target are unknown each
on its own (a VirtualThermostat has a target before its first reading); `available: false` in its
climate JSON makes all of it unknown. Read state with `readState`:
`GetCurrentState`'s false mixes unknown with nothing to show (a roller without a position).
Contract: `TestNilValueNoResponse`, `TestCluOfflineNotResponding`,
`TestVirtualThermostatTargetBeforeReading`.

## A Grenton DIN is a contact
A "sensor" is a MotionSensor, but a CLU's digital input (`"din":true` from `grentonDin` in
`ExposedObjects.lua`) is a ContactSensor: 1 is open, as for `binary_sensor`. The exposed type stays
"sensor", so Home Assistant's topics and ids do not move (`TestDinIsContactSensor`, `TestDinHADiscoveryUnchanged`).
