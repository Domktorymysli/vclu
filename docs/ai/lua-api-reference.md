# vCLU Lua API Reference

Auto-generated from `@api public` tags in Lua sources.
Only public API is listed — internal/private functions are omitted.

## Table of Contents

- [utils.Helpers](#utilshelpers) (21 functions)
- [objects.VirtualSwitch](#objectsvirtualswitch) (12 functions)
- [objects.VirtualDimmer](#objectsvirtualdimmer) (14 functions)
- [objects.VirtualNumber](#objectsvirtualnumber) (4 functions)
- [objects.VirtualSensor](#objectsvirtualsensor) (6 functions)
- [objects.VirtualText](#objectsvirtualtext) (3 functions)
- [objects.VirtualCover](#objectsvirtualcover) (10 functions)
- [objects.VirtualObject](#objectsvirtualobject) (12 functions)
- [objects.VirtualThermostat](#objectsvirtualthermostat) (12 functions)
- [objects.VirtualPresence](#objectsvirtualpresence) (8 functions)
- [objects.VirtualClick](#objectsvirtualclick) (3 functions)
- [ExposedObjects](#exposedobjects) (31 functions)
- [core.Registry](#coreregistry) (10 functions)
- [core.Metrics](#coremetrics) (1 functions)
- [core.Calendar](#corecalendar) (48 functions)
- [Dashboard](#dashboard) (102 functions)
- [core.Draw](#coredraw) (15 functions)
- [lib.panel](#libpanel) (55 functions)
- [objects.RemotePanel](#objectsremotepanel) (6 functions)
- [core.Camera](#corecamera) (2 functions)
- [GPIO_DOUT](#gpio_dout) (1 functions)
- [GPIO_DIN](#gpio_din) (1 functions)
- [integrations.mqtt.MqttClient](#integrationsmqttmqttclient) (30 functions)
- [MatterDevices](#matterdevices) (11 functions)
- [PluginAPI](#pluginapi) (4 functions)
- [Wire](#wire) (13 functions)
- [core.Bind](#corebind) (1 functions)
- [core.Cloud](#corecloud) (9 functions)
- [core.Matter](#corematter) (5 functions)
- [core.Notifications](#corenotifications) (1 functions)
- [core.Notify](#corenotify) (11 functions)
- [grenton.CLU_REMOTE](#grentonclu_remote) (5 functions)
- [lib.cct](#libcct) (1 functions)
- [lib.tasmota](#libtasmota) (5 functions)
- [objects.RemoteEventScheduler](#objectsremoteeventscheduler) (16 functions)
- [objects.RemoteFeature](#objectsremotefeature) (2 functions)
- [objects.RemoteGateAlarm](#objectsremotegatealarm) (23 functions)
- [objects.RemoteGateModbus](#objectsremotegatemodbus) (8 functions)
- [objects.RemoteScheduler](#objectsremotescheduler) (16 functions)

---

## utils.Helpers

### `clamp(value, min, max) → number Clamped value`

Clamp value to min-max range

- `value` (number) — Value to clamp
- `min` (number) — Minimum value
- `max` (number) — Maximum value

**Returns:** number Clamped value

### `lerp(a, b, t) → number Interpolated value`

Linear interpolation between two values

- `a` (number) — Start value
- `b` (number) — End value
- `t` (number) — Progress (0-1)

**Returns:** number Interpolated value

### `map(value, inMin, inMax, outMin, outMax) → number Mapped value`

Map value from one range to another

- `value` (number) — Input value
- `inMin` (number) — Input range minimum
- `inMax` (number) — Input range maximum
- `outMin` (number) — Output range minimum
- `outMax` (number) — Output range maximum

**Returns:** number Mapped value

### `round(value, decimals) → number Rounded value`

Round number to given precision

- `value` (number) — Value to round
- `decimals` (number) — Number of decimal places (default 0)

**Returns:** number Rounded value

### `optional(name) → any|nil The module, or nil`

A module that may be missing: what require(name) gives, or nil when the module is not there or gives nothing (a module whose plugin is not installed returns nil, and require then gives true). A module that fails while loading is nil too, with its error in the log. local pogoda = optional("pogoda") if pogoda then ... end

- `name` (string) — Module path relative to modules/ (e.g. "pogoda", "energia/power")

**Returns:** any|nil The module, or nil

### `after(ms, callback) → number Timer ID`

Execute function after delay (with slow callback detection)

- `ms` (number) — Delay in milliseconds
- `callback` (function) — Function to execute

**Returns:** number Timer ID

### `every(ms, callback) → number Timer ID`

Execute function repeatedly (with overlap warning)

- `ms` (number) — Interval in milliseconds
- `callback` (function) — Function to execute

**Returns:** number Timer ID

### `cancel(id)`

Cancel timer

- `id` (number) — Timer ID

### `on(eventName, callback) → function Unsubscribe function`

Listen for an event on the shared EventBus

- `eventName` (string) — Event name (e.g. "weather:changed")
- `callback` (function) — Handler function

**Returns:** function Unsubscribe function

```lua
on("weather:changed", function(data) print(data.temp) end)
```

### `emit(eventName)`

Emit an event on the shared EventBus

- `eventName` (string) — Event name

```lua
emit("weather:changed", { temp = 22.5 })
```

### `setTimeout(callback, ms) → number Timer ID`

One-shot timer (JS-style: setTimeout(fn, ms))

- `callback` (function) — Function to execute
- `ms` (number) — Delay in milliseconds

**Returns:** number Timer ID

### `setInterval(callback, ms) → number Timer ID`

Repeating timer (JS-style: setInterval(fn, ms))

- `callback` (function) — Function to execute
- `ms` (number) — Interval in milliseconds

**Returns:** number Timer ID

### `clearTimeout(id)`

Clear any timer by ID

- `id` (number) — Timer ID from setTimeout or setInterval

### `scene(name, fn)`

Define a scene

- `name` (string) — Scene name
- `fn` (function) — Scene function

### `getScene(name) → table Scene object`

Get scene by name

- `name` (string) — Scene name

**Returns:** table Scene object

### `runScene(name)`

Run scene by name

- `name` (string) — Scene name

### `getAllScenes() → table Array of scene names`

Get all scene names

**Returns:** table Array of scene names

### `sequence() → table Sequence builder`

Create a sequence of actions with delays. Returns a builder with methods: seq:add(fn), seq:wait(ms), seq:run(onComplete), seq:stop()

**Returns:** table Sequence builder

### `cascade(group, delayMs, fn)`

Execute function on each object with delay between

- `group` (table) — RemoteGroup
- `delayMs` (number) — Delay between objects in ms
- `fn` (function) — Function to call on each object

### `inspect(value, depth) → string Human-readable representation`

Inspect any value and return human-readable string Recognizes: Plugin, RemoteObject, RemoteGroup, Registry objects, tables, primitives

- `value` (any) — Value to inspect
- `depth` (number) — Max recursion depth (default 2)

**Returns:** string Human-readable representation

### `dump(value, label)`

Print inspect result (convenience wrapper)

- `value` (any) — Value to inspect
- `label` (string) — Optional label

---

## objects.VirtualSwitch

### `VirtualSwitch:new(name, opts) → VirtualSwitch The new virtual switch instance`

Creates a new VirtualSwitch instance.

- `name` (string) — Optional name for the switch
- `opts` (table) — Optional: initial (default 0), persist (true or a key: keep the value across reloads and restarts)

**Returns:** VirtualSwitch The new virtual switch instance

### `VirtualSwitch:getValue() → number Current state (0 = off, 1 = on)`

Gets the current value of the switch.

**Returns:** number Current state (0 = off, 1 = on)

### `VirtualSwitch:setValue(value)`

Sets the value of the switch.

- `value` (number) — The state to set (0 = off, 1 = on)

### `VirtualSwitch:switchOn()`

Turns the switch on.

### `VirtualSwitch:switchOff()`

Turns the switch off.

### `VirtualSwitch:on()`

Shorthand to turn the switch on.

### `VirtualSwitch:off()`

Shorthand to turn the switch off.

### `VirtualSwitch:toggle()`

Toggles the switch state.

### `VirtualSwitch:isOn() → boolean True if state == 1`

Checks if the switch is on.

**Returns:** boolean True if state == 1

### `VirtualSwitch:updateState(newValue)`

Updates the switch state and triggers appropriate events.

- `newValue` (number) — The new state value (0 or 1)

### `VirtualSwitch:onSwitchOn(callback) → VirtualSwitch Self for method chaining`

Registers a callback for when the switch turns on.

- `callback` (function) — Function called when switch turns on

**Returns:** VirtualSwitch Self for method chaining

### `VirtualSwitch:onSwitchOff(callback) → VirtualSwitch Self for method chaining`

Registers a callback for when the switch turns off.

- `callback` (function) — Function called when switch turns off

**Returns:** VirtualSwitch Self for method chaining

---

## objects.VirtualDimmer

### `VirtualDimmer:new(name, opts) → VirtualDimmer The new virtual dimmer instance`

Creates a new VirtualDimmer instance.

- `name` (string) — Optional name for the dimmer
- `opts` (table) — Optional: initial (default 0), persist (true or a key: keep the value across reloads and restarts)

**Returns:** VirtualDimmer The new virtual dimmer instance

### `VirtualDimmer:getValue() → number Current brightness`

Gets the current brightness value (0.0 to 1.0).

**Returns:** number Current brightness

### `VirtualDimmer:setValue(value)`

Sets the brightness value (0.0 to 1.0).

- `value` (number) — Brightness value

### `VirtualDimmer:getBrightness() → number Brightness percentage (0 to 100)`

Gets the current brightness as a percentage.

**Returns:** number Brightness percentage (0 to 100)

### `VirtualDimmer:setBrightness(percent)`

Sets the brightness as a percentage.

- `percent` (number) — Brightness percentage (0 to 100)

### `VirtualDimmer:switchOn()`

Turns the dimmer on, restoring last brightness.

### `VirtualDimmer:switchOff()`

Turns the dimmer off, saving current brightness for restore.

### `VirtualDimmer:on()`

Shorthand to turn the dimmer on.

### `VirtualDimmer:off()`

Shorthand to turn the dimmer off.

### `VirtualDimmer:toggle()`

Toggles the dimmer state.

### `VirtualDimmer:isOn() → boolean True if brightness > 0`

Checks if the dimmer is on (brightness > 0).

**Returns:** boolean True if brightness > 0

### `VirtualDimmer:updateState(newValue)`

Updates the dimmer state and triggers appropriate events.

- `newValue` (number) — The new brightness value (0.0 to 1.0)

### `VirtualDimmer:onSwitchOn(callback) → VirtualDimmer Self for method chaining`

Registers a callback for when the dimmer turns on.

- `callback` (function) — Function called when dimmer turns on

**Returns:** VirtualDimmer Self for method chaining

### `VirtualDimmer:onSwitchOff(callback) → VirtualDimmer Self for method chaining`

Registers a callback for when the dimmer turns off.

- `callback` (function) — Function called when dimmer turns off

**Returns:** VirtualDimmer Self for method chaining

---

## objects.VirtualNumber

### `VirtualNumber:new(name, opts) → VirtualNumber The new virtual number instance`

Creates a new VirtualNumber instance.

- `name` (string) — Optional name for the number object
- `opts` (table) — Optional config: min, max, step, unit, initial, persist

**Returns:** VirtualNumber The new virtual number instance

### `VirtualNumber:getValue() → number Current value`

Gets the current numeric value.

**Returns:** number Current value

### `VirtualNumber:setValue(value)`

Sets the numeric value (clamped to configured range).

- `value` (number) — The value to set

### `VirtualNumber:getMeta() → table {min, max, step, unit}`

Returns configured metadata (useful for dashboard widgets).

**Returns:** table {min, max, step, unit}

---

## objects.VirtualSensor

### `VirtualSensor:new(name, opts) → VirtualSensor The new virtual sensor instance`

Creates a new VirtualSensor instance.

- `name` (string) — Optional name for the sensor
- `opts` (table) — Optional: initial (default 0), persist (true or a key: keep the value across reloads and restarts)

**Returns:** VirtualSensor The new virtual sensor instance

### `VirtualSensor:getValue() → number Current state (0 = inactive, 1 = active)`

Gets the current value of the sensor.

**Returns:** number Current state (0 = inactive, 1 = active)

### `VirtualSensor:isActive() → boolean True if state == 1`

Checks if the sensor is active.

**Returns:** boolean True if state == 1

### `VirtualSensor:updateState(newValue)`

Updates the sensor state and triggers appropriate events.

- `newValue` (number) — The new state value (0 or 1)

### `VirtualSensor:onSwitchOn(callback) → VirtualSensor Self for method chaining`

Registers a callback for when the sensor activates.

- `callback` (function) — Function called when sensor turns on

**Returns:** VirtualSensor Self for method chaining

### `VirtualSensor:onSwitchOff(callback) → VirtualSensor Self for method chaining`

Registers a callback for when the sensor deactivates.

- `callback` (function) — Function called when sensor turns off

**Returns:** VirtualSensor Self for method chaining

---

## objects.VirtualText

### `VirtualText:new(name, opts) → VirtualText The new virtual text instance`

Creates a new VirtualText instance.

- `name` (string) — Optional name for the text object
- `opts` (table) — Optional config: initial (default ""), maxLength, persist

**Returns:** VirtualText The new virtual text instance

### `VirtualText:getValue() → string Current value`

Gets the current text value.

**Returns:** string Current value

### `VirtualText:setValue(value)`

Sets the text value.

- `value` (string) — The value to set

---

## objects.VirtualCover

### `VirtualCover:new(name, opts) → VirtualCover The new virtual cover instance`

Creates a new VirtualCover instance.

- `name` (string) — Optional name for the cover
- `opts` (table) — Optional: initial (default 0), persist (true or a key: keep the value across reloads and restarts)

**Returns:** VirtualCover The new virtual cover instance

### `VirtualCover:getPosition() → number Position (0 = closed, 100 = open)`

Gets the current position.

**Returns:** number Position (0 = closed, 100 = open)

### `VirtualCover:setPosition(position)`

Sets the cover to a specific position.

- `position` (number) — Target position (0 = closed, 100 = open)

### `VirtualCover:open()`

Opens the cover (position = 100).

### `VirtualCover:close()`

Closes the cover (position = 0).

### `VirtualCover:stop()`

Stops the cover movement. Override for actual stop command.

### `VirtualCover:up()`

Moves the cover up (alias for open).

### `VirtualCover:down()`

Moves the cover down (alias for close).

### `VirtualCover:updateState(newValue)`

Updates the cover state and triggers appropriate events.

- `newValue` (number) — The new position value

### `VirtualCover:onPositionChange(callback) → VirtualCover Self for method chaining`

Registers a callback for when the cover position changes.

- `callback` (function) — Function called with (newPos, oldPos)

**Returns:** VirtualCover Self for method chaining

---

## objects.VirtualObject

### `VirtualObject:new(name) → VirtualObject The new virtual object instance`

Creates a new VirtualObject instance.

- `name` (string) — Optional name for the object

**Returns:** VirtualObject The new virtual object instance

### `VirtualObject:getValue() → any Current state`

Gets the current state value.

**Returns:** any Current state

### `VirtualObject:onChange(cb) → function Unsubscribe function`

Registers a callback for state changes.

- `cb` (function) — Called with (newValue, oldValue)

**Returns:** function Unsubscribe function

### `VirtualObject:onEvent(eventName, callback) → VirtualObject Self for method chaining`

Registers an event handler for a named event.

- `eventName` (string) — The name of the event
- `callback` (function) — The callback function

**Returns:** VirtualObject Self for method chaining

### `VirtualObject:emit(eventName)`

Emits an event, invoking all registered handlers.

- `eventName` (string) — The name of the event

### `VirtualObject:addTag(...) → VirtualObject Self for method chaining`

Adds one or more tags to this object.

**Returns:** VirtualObject Self for method chaining

### `VirtualObject:removeTag(tag) → VirtualObject Self for method chaining`

Removes a tag from this object.

- `tag` (string) — The tag name to remove

**Returns:** VirtualObject Self for method chaining

### `VirtualObject:hasTag(tag) → boolean True if the object has the tag`

Checks if this object has a specific tag.

- `tag` (string) — The tag name to check

**Returns:** boolean True if the object has the tag

### `VirtualObject:getTags() → table Array of tag names`

Gets all tags assigned to this object.

**Returns:** table Array of tag names

### `VirtualObject:expose(options) → ExposedHandle Handle for configuring the exposure`

Exposes this object to MQTT and HomeKit. Returns an ExposedHandle for fluent configuration.

- `options` (table) — Optional settings

**Returns:** ExposedHandle Handle for configuring the exposure

### `VirtualObject:unexpose() → boolean True if was exposed and now unexposed`

Unexposes this object.

**Returns:** boolean True if was exposed and now unexposed

### `VirtualObject:isExposed() → boolean True if exposed`

Checks if this object is currently exposed.

**Returns:** boolean True if exposed

---

## objects.VirtualThermostat

### `VirtualThermostat:new(name, opts) → VirtualThermostat The new thermostat`

Creates a thermostat that switches `output` by the temperature of `source`. The output is switched off at once (also after a restart or a reload) and goes on only on a reading that arrives after; the source's value at creation does not count. Options: source (object with getValue, or its path), output (object with switchOn and switchOff, or its path), hysteresis (0.5 °C), direction ("heat" or "cool"), setpoint (21), holiday (16 heating, 28 cooling), min (5), max (35), staleAfter (900 s without a change of the source's value, or a Grenton source's report of it: output off), maxOn (s on in one go, then off until a setting changes; default no limit), lease (s >= 30, a Grenton DOUT or dimmer only: switched on for that long and renewed, so the CLU switches it off when vCLU stops), persist (true or a key: set point, mode and state survive restarts). Comfort control, not a safety device: what each failure does is in docs/ai/examples.md, "What happens when".

- `name` (string) — Name (also the persist key with persist = true)
- `opts` (table) — Options, see above

**Returns:** VirtualThermostat The new thermostat

### `VirtualThermostat:getValue() → number|nil Current temperature in °C, nil before the first reading`

Gets the temperature from the source.

**Returns:** number|nil Current temperature in °C, nil before the first reading

### `VirtualThermostat:getTarget() → number Target temperature in °C`

Gets the target in effect: the set point, or the holiday value in holiday mode.

**Returns:** number Target temperature in °C

### `VirtualThermostat:getSetpoint() → number Set point in °C`

Gets the set point (the temperature set by hand).

**Returns:** number Set point in °C

### `VirtualThermostat:setSetpoint(value)`

Sets the set point, clamped to min/max; the target follows in set point mode.

- `value` (number) — Set point in °C (not a number: ignored)

### `VirtualThermostat:getState() → number State`

Gets the state: 1 active, 0 off (output off).

**Returns:** number State

### `VirtualThermostat:getMode() → number Mode`

Gets the mode: 0 set point, 1 holiday.

**Returns:** number Mode

### `VirtualThermostat:setMode(mode)`

Sets the mode: 0 set point, 1 holiday (the target is the holiday value).

- `mode` (number) — 0 or 1

### `VirtualThermostat:start()`

Starts regulating (state 1).

### `VirtualThermostat:stop()`

Stops regulating and switches the output off (state 0).

### `VirtualThermostat:getFault() → string|nil Fault`

Why the output is held off besides the state: "stale" (no reading for staleAfter), "maxOn" (on too long), nil when regulating normally.

**Returns:** string|nil Fault

### `VirtualThermostat:getDirection() → string Direction`

What the output does: "heat" or "cool" (Home Assistant shows it as the mode).

**Returns:** string Direction

---

## objects.VirtualPresence

### `VirtualPresence:new(name, opts) → VirtualPresence The new presence`

Creates a presence that is on while a `trigger` source is active, or a `keep` source is active after a start, or the `door` is closed with someone inside, and for `hold` seconds after the last of these ends. It starts empty (also after a restart or a reload): a trigger active at creation counts once it has changed. Options: trigger (list of objects or registry paths; 1 or true starts and keeps presence), keep (list; keeps presence that is on, never starts it), door (one object or path, 1 = open: it keeps presence until it opens once someone is seen inside after it closed: a trigger going on, or one on at closing still on doorGrace s later; closing it on leaving lets the hold run out), doorGrace (10 s: a detector that stays on longer by itself belongs in keep, or needs more), hold (300 s). Sources need getValue() (Grenton, virtual, Satel, GPIO objects); a plugin sensor has get(), so bridge it: s:onChange(function(v) vs:updateState(v) end) with vs a VirtualSensor. Do not make a light switched by this presence its own keep source.

- `name` (string) — Name
- `opts` (table) — Options, see above

**Returns:** VirtualPresence The new presence

### `VirtualPresence:getReason() → string|nil Reason`

What holds presence now: "trigger: <path>", "keep: <path>", "door", "hold 42 s", "override", nil when empty.

**Returns:** string|nil Reason

### `VirtualPresence:getRemaining() → number Seconds`

Seconds of hold left: 0 while a source or an override holds it, or when empty.

**Returns:** number Seconds

### `VirtualPresence:getDuration() → number Seconds`

Seconds since presence started, 0 when empty.

**Returns:** number Seconds

### `VirtualPresence:trigger(sec)`

A signal from code ("I'm here"): starts presence or extends it by sec (default hold). Ignored while an override is set.

- `sec` (number) — Seconds (nil: the hold)

### `VirtualPresence:setOverride(v)`

Forces presence: 1 present (guests), 0 empty (alarm armed), nil back to the sensors (a presence that was on then holds for hold seconds unless a source keeps it).

- `v` (number) — 1, 0 or nil

### `VirtualPresence:setHold(sec)`

Sets the hold time; a hold already running keeps its end.

- `sec` (number) — Seconds >= 0

### `VirtualPresence:getHold() → number Seconds`

Gets the hold time.

**Returns:** number Seconds

---

## objects.VirtualClick

### `VirtualClick:new(name) → VirtualClick The new virtual click instance`

Creates a new VirtualClick instance.

- `name` (string) — Optional name

**Returns:** VirtualClick The new virtual click instance

### `VirtualClick:click(kind)`

Reports a press: fires OnClick, OnDoubleClick or OnLongPress.

- `kind` (string) — "single" (default), "double" or "long"

### `VirtualClick:getValue() → string|nil "single", "double", "long"; nil before the first`

Gets the kind of the last press.

**Returns:** string|nil "single", "double", "long"; nil before the first

---

## ExposedObjects

### `ExposedHandle:name(n) → ExposedHandle self for chaining`

Set the display name (fluent)

- `n` (string) — Display name

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:readonly() → ExposedHandle self for chaining`

Mark as read-only (fluent)

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:mqttOnly() → ExposedHandle self for chaining`

Expose only to MQTT (fluent)

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:homekitOnly() → ExposedHandle self for chaining`

Expose only to HomeKit (fluent)

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:group(g) → ExposedHandle self for chaining`

Set group (fluent)

- `g` (string) — Group name

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:area(a) → ExposedHandle self for chaining`

Set physical area/room (fluent)

- `a` (string) — Area name (e.g., "Kuchnia", "Salon")

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:tags(t) → ExposedHandle self for chaining`

Set tags (fluent)

- `t` (table) — Array of tag strings (e.g., {"critical", "noAutoOff"})

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:description(d) → ExposedHandle self for chaining`

Set description for AI agents (fluent)

- `d` (string) — Free-text description with rules and constraints

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:remote(spec) → ExposedHandle self for chaining`

Make the device reachable from the vclu cloud app: :remote() (or true) lets every member of the home control it, :remote(false) keeps it home whatever the panel's Access page says (and drops its roles), or a table {confirm = true (the person confirms each command), pin = true (each command needs the PIN set with :pin()), readonly = true (seen, never commanded)}. With :roles(...) only people given one of those roles in the cloud reach it. Without it the panel's Access page decides (hidden until opened there). Give the object an id (expose(obj, type, {id = "..."})): the cloud names the device by its path.

- `spec` (table) — nothing, true, false or {confirm, pin, readonly}

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:roles(...) → ExposedHandle self for chaining`

Who reaches the remote device in vclu cloud: people given one of these roles there (e.g. 'domownicy', 'gosia'). Call :remote() first. Without it every member of the home does.

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:automations(spec) → ExposedHandle self for chaining`

Let automations use the device, as the Automations column of the panel's Access page does: :automations() (or true) lets them react to it and control it, {readonly = true} only react to it and read it, :automations(false) keeps them away whatever the page says. Without it the page decides (hidden until opened there). Who may write such an automation from the cloud app still follows :remote() and :roles(); devices that open the house, arm it or heat it stay out of automations anyway.

- `spec` (table) — nothing, true, false or {readonly}

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:pin(p) → ExposedHandle self for chaining`

The PIN each command needs, from the cloud's app, by voice or from an API client: 4 to 8 digits, as a string ("0420") or a number. It stays in vCLU: the cloud, the app and the clients never see it. :remote({pin = true}) says the same and needs it: a device with remote{pin = true} and no PIN is not offered at all. Five wrong PINs in a row lock the device for 30 s.

- `p` (string) — The PIN

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:confirm(on) → ExposedHandle self for chaining`

Each command needs a confirmation, from the cloud's app, by voice or from an API client (confirmed: true): the person or the program says yes first. :confirm(false) takes it back; :remote({confirm = true}) says the same for the cloud's way in.

- `on` (boolean) — Optional: false takes it back

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:maxOn(s) → ExposedHandle self for chaining`

Switch the output off once it has been on for this many seconds, whoever switched it on: a dashboard, Home Assistant, HomeKit, MCP, module code, an OM script or a wall button (maxOn subscribes a Grenton object, also with Sync off). A repeated ON does not extend it; the start survives a restart and a Lua reload (a reload switches nothing off). An off that does not happen is retried with backoff and logged as an error; from the second failed try the home gets one important notification (sender "system:maxOn", along its route; e.g. "Pompa (Kotłownia) nie wyłącza się po 30 min. vclu próbuje dalej.", the dashboard name and area, Polish or with OutputGuard.LANG = "en" English) and one more once it is off. :maxOn(false) removes it. A hidden object is guarded too (by its registry path or id).

- `s` (number) — Seconds > 0, or false

**Returns:** ExposedHandle self for chaining

### `ExposedHandle:update(opts) → boolean Success, false if handle is inactive`

Update options at runtime

- `opts` (table) — Options to merge (filter = false removes a filter)

**Returns:** boolean Success, false if handle is inactive

### `ExposedHandle:rename(newName) → boolean Success, false if handle is inactive`

Rename the exposed object

- `newName` (string) — New display name

**Returns:** boolean Success, false if handle is inactive

### `ExposedHandle:unexpose()`

Remove from exposed objects (idempotent - safe to call multiple times)

### `ExposedHandle:getPath() → string path`

Get the path identifier

**Returns:** string path

### `ExposedHandle:isExposed() → boolean`

Check if still exposed

**Returns:** boolean

### `ExposedHandle:executeScene() → boolean Success, false if handle is inactive or in cooldown`

Execute scene with debounce protection Prevents double-execution from HomeKit echo

**Returns:** boolean Success, false if handle is inactive or in cooldown

### `ExposedHandle:getLastChanged() → number|nil Epoch seconds when state last changed, or nil if never`

Get last changed timestamp (epoch seconds)

**Returns:** number|nil Epoch seconds when state last changed, or nil if never

### `ExposedHandle:isAvailable() → boolean`

Whether vCLU hears from the object's CLU: false once the CLU stops answering (3 renewals, polls or firmware checks in a row and a minute without an answer), true again on its next answer; true for an object on no CLU. A Matter device's object: false while it does not answer. StateBus "availability_changed" {clu, available} tells when it changes.

**Returns:** boolean

### `ExposedHandle:getValue() → any Current value, or nil if handle is inactive`

Get current value from object

**Returns:** any Current value, or nil if handle is inactive

### `ExposedHandle:setValue(value) → boolean Success, false if handle is inactive or readonly`

Set value on object

- `value` (any) — Value to set

**Returns:** boolean Success, false if handle is inactive or readonly

### `ExposedHandle:setClimateMode(mode) → boolean Success, and a string saying why when false`

Switches a climate on or off: "off" calls stop(), its mode when on ("heat" or "cool", ExposedObjects.climateMode) calls start(). Refused when read-only or without start/stop.

- `mode` (string) — off, heat or cool

**Returns:** boolean Success, and a string saying why when false

### `ExposedHandle:setClimatePreset(preset) → boolean Success, and a string saying why when false`

Switches a climate to a preset (ExposedObjects.climatePresets): "none" is setMode(0), "away" setMode(1), "schedule" setMode(2), "boost" heatUp with the expose option boost (default 2 °C for 60 minutes). Refused when read-only or not one of its presets.

- `preset` (string) — none, away, schedule or boost

**Returns:** boolean Success, and a string saying why when false

### `ExposedObjects:get(path) → ExposedHandle or nil when nothing is exposed at that path`

Get an exposed handle by path (fields as in list())

- `path` (string) — Exposed path

**Returns:** ExposedHandle or nil when nothing is exposed at that path

### `ExposedObjects:list() → table path -> handle; stable fields: type, options.name, options.area, options.tags, getValue()`

All exposed objects: the live map, read it and never change it

**Returns:** table path -> handle; stable fields: type, options.name, options.area, options.tags, getValue()

### `ExposedObjects:defaults(path, opts)`

The filter, name or area exposeRegistry() gives the registry object at path: a module sets them before the object is exposed (filter = false: no default filter); after that they change it at once.

- `path` (string) — Registry path, e.g. "CLU220000592.PAN9127"
- `opts` (table) — { filter, name, area }

```lua
ExposedObjects:defaults("CLU220000592.PAN9127", { filter = { delta = 20, heartbeat = 900 } })
```

### `expose(obj, objType, options) → ExposedHandle`

Global function to expose an object. A custom object's onChange(cb) must return a function that removes cb: unexpose() calls it, otherwise the callback stays registered and expose() logs a warning. Options include pulse = ms for a switch that must only pulse, a gate or an intercom's door release: expose(DOMOFON, "switch", { id = "domofon", name = "Domofon", pulse = 1000 }). "on" from Home Assistant, HomeKit, the cloud app, voice, bots or API clients switches it on for that long, then it goes off by itself (a Grenton DOUT is timed on the CLU); "off" does nothing, and through the cloud "open" and "close" pulse too. A pulse asked while one runs is ignored. Lua calling the object itself (DOMOFON:switchOn()) is not limited.

- `obj` (table) — Object to expose
- `objType` (string) — Type (switch, light, sensor, etc.)
- `options` (table) — Optional settings

**Returns:** ExposedHandle

### `exposeRegistry(options) → number Count of exposed objects`

Global function to auto-expose all registry objects Call this after om.lua is loaded to expose all objects to MQTT/HomeKit. Objects can then be modified via their handles. Sensors get a filter: temperature { delta = 0.2, heartbeat = 600 }, humidity { delta = 1, ... }, illuminance { delta = 5, ... }, a module's supply voltage (V) { delta = 0.5, ... }, an analog input none; ExposedObjects:defaults(path, opts) sets one object's options, filter = false for none.

- `options` (table) — Optional default options

**Returns:** number Count of exposed objects

---

## core.Registry

### `_registry:sync(pathOrName, value)`

Synchronize object state from external source (e.g., real CLU scripts). Updates the state via updateState() and publishes one state_changed. Used by real CLU om.lua scripts: VCLU:execute(0, "_:sync('CLU.DOUT1', value)")

- `pathOrName` (string) — Object path or name
- `value` (any) — New state value

### `_registry:event(pathOrName)`

Emit an event on an object. Used by real CLU scripts to forward events: _:event("CLU.DOUT_01.OnSwitchOn")

- `pathOrName` (string) — Full event path (e.g., "CLU.DOUT_01.OnSwitchOn")

### `_registry:get(pathOrName) → table|nil The object if found`

Get an object by name or path.

- `pathOrName` (string) — Object path or name

**Returns:** table|nil The object if found

### `_registry:value(pathOrName) → any|nil The value; nil when the object is missing, has no getValue or no reading yet`

Read an object's value by name or path.

- `pathOrName` (string) — Object path or name

**Returns:** any|nil The value; nil when the object is missing, has no getValue or no reading yet

### `_registry:byTag(tag) → RemoteGroup A group containing all matching objects`

Get all objects with a specific tag.

- `tag` (string) — The tag to search for

**Returns:** RemoteGroup A group containing all matching objects

### `_registry:byTags(...) → RemoteGroup A group containing all matching objects`

Get objects matching any of the specified tags.

**Returns:** RemoteGroup A group containing all matching objects

### `_registry:tags() → table Array of tag strings`

Get all available tags in the registry.

**Returns:** table Array of tag strings

### `_registry:list() → table Array of tables with path, type, and name`

List all registered objects.

**Returns:** table Array of tables with path, type, and name

### `_registry:find(pattern) → table Array of tables with path and obj fields`

Find objects matching a pattern.

- `pattern` (string) — Lua pattern to match against paths

**Returns:** table Array of tables with path and obj fields

### `registerObject(path, obj)`

Register an object in the registry.

- `path` (string) — Full object path (e.g., "CLU.DOUT_01")
- `obj` (table) — The object instance to register

---

## core.Metrics

### `metric(path, getter, opts) → path`

Register a metric for periodic collection.

- `path` (Unique) — metric identifier (e.g., "salda:outsideAir")
- `getter` (Function) — that returns the current value
- `opts` (Optional) — table: {unit="°C", interval=60, decimals=1, cloud=true (also kept in the cloud, as one-minute buckets, when its plan allows), kind="gauge"|"counter" (counter: a reading that only grows, such as energy)}

**Returns:** path

---

## core.Calendar

### `Calendar.new(id)`

Start defining a calendar.

- `id` (string) — Calendar id (letters, digits, _ - .)

### `Builder:name(s)`

Display name. @api public

### `Builder:icon(s)`

Display name. @api public Icon (Bootstrap icon name). @api public

### `Builder:holidays(country)`

Public holidays that make 'workday' and 'holiday': 'pl'. @api public

### `Builder:location(lat, lon)`

Where the house is, for sunrise and sunset in times ('sunset-30m'): degrees, east positive. @api public

### `Builder:notify(channel)`

Default channel for reminders: function(e), an object with :send(e), or true for Notify (sender "calendar:<id>", its route on the Powiadomienia page); false for none. Without it a reminder only fires on('reminder'). @api public

### `Builder:clock(opts)`

Clock guard: { wait = false } plans without waiting for NTP. @api public

### `Builder:daylight(opts)`

When the day starts and ends for isDay(): { from = 'sunrise', to = 'sunset', fallback = { from = '06:00', to = '20:00' } }. Times as in events ('sunrise+30m', 'dusk', '07:00'); the fallback hours are used without :location(). @api public

### `Builder:event(id, opts)`

Add an event (start, end and reminder events). @api public

### `Builder:schedule(id, opts)`

Add a schedule: windows { every, hours, value, ... }, a default value, values = { ... } (the allowed values, required when they are text), and optionally a title and colors = { value = color } for the dashboard. @api public

### `ScheduleHandle:editable(on)`

The schedule just added can be edited from a dashboard: its weekly hours, as far as :roles() allows (see Cal:week).

### `ScheduleHandle:roles(...)`

Who may edit the schedule through a dashboard: people given one of these home roles in vclu cloud (and its owner and admins). Without it everyone the dashboard lets act.

### `Builder:editable(on)`

People may add their own events and skip a day of any event from a dashboard, as far as :roles() allows. Right after Calendar.new().

### `Builder:roles(...)`

Who may change the calendar's events through a dashboard: people given one of these home roles in vclu cloud (and its owner and admins). After :editable().

### `Builder:remote(on)`

vclu cloud may read the calendar's days for voice ("co jutro w kalendarzu?"), to every member of the home whatever the roles of the dashboards that show it, and add an event when the calendar is :editable(), for those :roles() allows. The cloud sees it as two actions of "calendar/<id>": list and add. Right after Calendar.new(). Voice reads every event whatever tags a widget filters, and an event it adds has no tags: show it on a widget without tags.

### `Builder:build()`

Register the calendar and start it. Replaces a calendar with the same id. @api public

### `Calendar.get(id)`

A calendar built with Calendar.new(id):build(), or nil. @api public

### `Calendar.list()`

All calendars in the order they were built. @api public

### `Cal:on(kind, id, fn) → function unsubscribe`

Subscribe: on(kind, fn) or on(kind, id, fn); kinds start, end, reminder, change, ready, edit. At one moment end comes before start; an end from skip, pause or remove has e.cancelled = true. edit fires after a change made while running (a week saved or reset, an event added, removed, skipped, a pause): e = { calendar, id, kind = 'schedule' | 'event', action, title, origin, actor, by }.

**Returns:** function unsubscribe

### `Cal:day(date)`

A day: { date, weekday ('mo'..'su'), workday, holiday, holidayName, namedays, starts, ends }; date as 'YYYY-MM-DD' or a timestamp, today when nil. Names follow :holidays(country). @api public

### `Cal:between(from, to, opts)`

Occurrences between two moments (timestamps, or dates: from its start, to its end), also the ones going on at from; at most 400 days. opts: { tags }. @api public

### `Cal:today(opts)`

Occurrences of today (also the ones that started earlier and still go on). @api public

### `Cal:upcoming(days, opts)`

Occurrences from now for the next n days (default 7). @api public

### `Cal:next(id)`

The next occurrence of an event (not skipped), or nil. @api public

### `Cal:isActive(id)`

Whether an occurrence of the event is going on now (nil until the clock is trusted). @api public

### `Cal:value(id)`

The value of a schedule now (nil until the clock is trusted). @api public

### `Cal:nextChange(id)`

The next change of a schedule within 8 days: { value, at } or nil. @api public

### `Cal:color(id, value)`

The colour given to a value of a schedule (default: its value now), or nil. @api public

### `Cal:segments(id, from, to)`

Spans of a schedule: segments(id, from, to) with timestamps or dates, or segments(id, date) for one day: { {from, to, value, color}, ... }. @api public

### `Cal:sun(date)`

Sunrise, sunset, civil dawn and dusk, and solar noon of a day (date, timestamp or today), or nil without :location(). { sunrise, sunset, dawn, dusk, noon, dayLength } as timestamps; polar = 'day' | 'night' when the sun does not rise or set. @api public

### `Cal:sunPosition(at)`

Where the sun is now (or at a timestamp): { azimuth (degrees from north, 180 south), elevation (degrees above the horizon) }, or nil without :location(). @api public

### `Cal:isDay(at)`

Whether it is day now (or at a timestamp): between :daylight()'s from and to, by the sun with :location(), else by the fallback hours. Nil until the clock is trusted. @api public

### `Cal:isNight(at)`

The opposite of isDay(at); nil until the clock is trusted. @api public

### `Cal:isWorkday(date)`

Whether a date ('YYYY-MM-DD', a timestamp or today) is a workday. @api public

### `Cal:isHoliday(date)`

Whether a date ('YYYY-MM-DD', a timestamp or today) is a workday. @api public Whether a date is a public holiday. @api public

### `Cal:isReady()`

Whether a date ('YYYY-MM-DD', a timestamp or today) is a workday. @api public Whether a date is a public holiday. @api public Whether the clock is trusted and the calendar fires events. @api public

### `Cal:week(id)`

The week of an editable schedule: { format, version, edited, by, at, week = { mo = { {from, to, value}, ... }, ..., su }, fixed (the module's other windows), values, default, colors, title, roles }. week is the saved one, or the module's weekly windows.

### `Cal:setWeek(id, week, opts) → number the new version`

Save a week for an editable schedule (the module's fixed windows stay after it): setWeek(id, { mo = { { from = '06:00', to = '08:00', value = 'komfort' } }, ... }, { version = n }). With version, raises when the week changed since. The value applies at once.

**Returns:** number the new version

### `Cal:resetWeek(id, opts) → number the new version`

Back to the module's hours. resetWeek(id, { version = n }) as setWeek.

**Returns:** number the new version

### `Cal:add(opts) → string id`

Add a user event (saved, survives a restart). Fields as in :event without functions.

**Returns:** string id

### `Cal:update(id, opts)`

Change a user event: its fields again, as in add (the id stays). An occurrence going on ends first. @api public

### `Cal:remove(id)`

Remove a user event. @api public

### `Cal:skip(id, date)`

Cancel one occurrence of an event (by its date). @api public

### `Cal:unskip(id, date)`

Undo skip(). @api public

### `Cal:pause(range, opts)`

Pause events in a range of days: pause('2026-12-24..2027-01-02', { tags = {'dzieci'} }). @api public

### `Cal:resume()`

Remove all pauses. @api public

### `Cal:paused()`

Pauses not over yet: { {from, to, tags}, ... }. @api public

### `Cal:info()`

State for MCP and the panel: ready, reason, events, schedules. @api public

---

## Dashboard

### `SectionHandle:button(id, label, icon, onTap, opts)`

Add a button widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "power", "door-open")
- `onTap` (function) — Callback fired on button press: function()
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool, confirm=string, hold=true|ms (press and hold 800 ms or 300-5000 ms; not with confirm)}

### `SectionHandle:toggle(id, label, icon, getValue, onToggle, opts)`

Add a toggle widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "lightbulb", "lamp")
- `getValue` (function) — Returns current state: function() -> boolean|number (truthy=on)
- `onToggle` (function) — Called with desired state: function(bool) — use switchOn/switchOff, NOT toggle()
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool, hold=true|ms (press and hold 800 ms or 300-5000 ms to switch)}

### `SectionHandle:slider(id, label, min, max, getValue, onSet, opts)`

Add a slider widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `min` (number) — Minimum slider value
- `max` (number) — Maximum slider value
- `getValue` (function) — Returns current value: function() -> number
- `onSet` (function) — Called with new value: function(number)
- `opts` (table) — Optional: {step=number, unit=string, icon=string, disabled=function()->bool, visible=function()->bool}

### `SectionHandle:status(id, label, icon, getValue, unit, opts)`

Add a status widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "thermometer-half", "droplet")
- `getValue` (function) — Returns current value: function() -> number|string
- `unit` (string) — Unit suffix displayed after value (e.g., "°C", "%", "lx")
- `opts` (table) — Optional: {decimals=0-6 (a number is shown rounded to that many places), disabled=function()->bool, visible=function()->bool, color=string|function()->string|nil}

### `SectionHandle:latency(id, label, icon, opts)`

Add a tile with the page's round trip to vCLU, measured by the page itself (in the header, a chip): "24 ms", red over 300 ms, "offline" with no connection. Over the WebSocket it is a ping and its answer; while the page polls, the time of a poll (which includes reading the values). vCLU computes nothing for it, and it has no value in getValues.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (default "speedometer2")
- `opts` (table) — Optional: {span=number, size='large'}

### `SectionHandle:link(id, label, icon, url, opts)`

Add a link widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name
- `url` (string) — |function http(s):// URL, a path starting with /, tel:, mailto: or a dashboard id; or function() -> one of these (anything else: no link, the tile disabled)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `SectionHandle:chart(id, label, metricPath, opts)`

Add a chart widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g., "Temperatura 24h")
- `metricPath` (string) — Metric path registered via metric() (e.g., "temp:salon", "salda:outsideAir"), or one vCLU writes itself: "vclu:disk_free_bytes", "vclu:history_bytes", "vclu:log_bytes_per_hour" (every 15 min), "runtime:memory_mb", "runtime:goroutines" (every minute), "matter:devices", "matter:fabrics", "matter:sessions", "matter:commands", "matter:failures" (every minute while the Matter bridge runs; commands and failures in that minute), "runtime:busy_percent", "runtime:loop_lag_ms" (every 10 s)
- `opts` (table) — Optional: {range=string (any duration such as "30m", "2h", "24h", "7d"; default "2h", or the first of ranges; 30m/2h/24h/7d have tuned refresh, others refresh every 60 s), ranges={durations up to "366d"} (the viewer switches between them on the chart, e.g. {"24h", "7d", "30d", "90d", "365d"}; beyond what vCLU keeps the chart comes from the cloud for metrics with cloud = true), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), min=n, max=n (Y axis), fill=bool (default true), refresh=seconds, span=n, color=string, visible=function()->bool}

### `SectionHandle:bars(id, label, metricPath, opts)`

Add a bar chart of a metric to this section: one bar per hour, day, week or month of the house's zone.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g., "Energia dziennie")
- `metricPath` (string) — Metric path registered via metric() (e.g., "energia:licznik"), or one vCLU writes itself (see chart), or a function returning the samples itself: function() -> {{t = unix seconds, v = number}, ...} (any order, up to 10000, read when the page asks, kept as long as the function keeps them; e.g. a plugin's manual meter readings)
- `opts` (table) — Optional: {range=string (a duration up to "366d"; default "7d"), bucket="1h"|"1d"|"1w"|"1mo" (weeks from Monday, calendar months; default "1h" below 2 days, "1d" up to 62, "1w" up to 182, else "1mo"; at most 744 bars), agg="avg"|"sum"|"max"|"min"|"delta" (default "avg", the mean of the samples; sum depends on the sampling interval; delta: what a growing counter such as a kWh meter added in each bar, a single bad reading or a reset adds nothing), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), decimals=0-6, color=string, compare=metricPath or function (a second bar beside each), compareLabel=string, visible=function()->bool, span=n, size=string, refresh=seconds (at least 30)}; samples are kept metrics.retentionDays (default 7) days, older ones come from the cloud for metrics with cloud = true

### `SectionHandle:calendar(id, label, cal, opts)`

Add a calendar widget to this section: a month grid and the day of a tapped date.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `cal` (table) — Calendar from Calendar.new(...):build(), or its id
- `opts` (table) — Optional: {view="month"|"day", tags={...}, schedules={ids drawn as 24 h bars in the day view} or true for all of the calendar's, holidays=true (holiday names, on by default), namedays=false (name days in the day view), sun=true (sunrise and sunset in the day view, with :location()), span=n, visible=function()->bool}; what is off is not sent to the browser

### `SectionHandle:schedule(id, label, cal, scheduleId, opts)`

Add a schedule widget to this section: the week of an editable calendar schedule, edited on the page by who the schedule's :roles() allow. A CLU's scheduler takes the calendar's place: schedule(id, label, _:get("CLU212345678.SCH0001"), opts), its week plan in steps of 15 minutes, with a switch to start and stop it.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `cal` (table) — Calendar from Calendar.new(...):build(), or its id; or a CLU's scheduler (RemoteScheduler)
- `scheduleId` (string) — An editable schedule of the calendar (:schedule(...):editable()); with a scheduler, opts
- `opts` (table) — Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}

```lua
dash:section("Ogrzewanie"):schedule("tydzien", "Tydzień", _:get("CLU212345678.SCH0001"))
```

### `SectionHandle:eventScheduler(id, label, obj, opts)`

Add an event scheduler widget: the rules of a CLU's event scheduler (EventScheduler), each switched on and off and deleted, new ones added (time and days), the scheduler started and stopped. The CLU keeps the rules: every change goes to it and the list is read back.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `obj` (table) — The scheduler, a RemoteEventScheduler: _:get("CLU212345678.SCH0001")
- `opts` (table) — Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}; a scheduler made readonly() is shown without controls

```lua
dash:section("Ogród"):eventScheduler("podlewanie", "Podlewanie", _:get("CLU212345678.SCH0001"))
```

### `SectionHandle:select(id, label, icon, options, getValue, onSelect, opts)`

Add a select widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name
- `options` (table) — Array of strings or {value=any, label=string} (a list, not a function)
- `getValue` (function) — Returns current selected value: function() -> any
- `onSelect` (function) — Called with selected value: function(any)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `SectionHandle:image(id, label, url, opts)`

Add an image widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `url` (string) — |function Image URL, "media:<name>" (a picture of Media in the panel), or function() -> either
- `opts` (table) — Optional: {refresh=seconds (reloads the image), height=px, align="center"|"right" (the label), camera=id (the Camera.register camera it shows when url is not Camera.snapshotUrl(id); false: not a camera), visible=function()->bool}

### `SectionHandle:frame(id, label, url, opts)`

Add a framed page (a Grafana panel, a device's page) to this section. The viewer's browser loads it, not vclu. Never sent through vclu cloud: remote viewers do not see it. Not on a plugin's dashboard.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `url` (string) — An http:// or https:// address, at most 2048 characters
- `opts` (table) — Optional: {height=px (50-2000, default 300), aspect="16:9" (instead of height), fullscreen=true (a button opening the page over the whole dashboard), visible=function()->bool, span=n}

### `SectionHandle:group(label, icon, opts)`

Add a group label widget to this section.

- `label` (string) — Group heading text
- `icon` (string) — Bootstrap icon name (optional)
- `opts` (table) — Optional: {visible=function()->bool (false or nil hides the label and the widgets after it, up to the next group)}

### `SectionHandle:cover(id, label, icon, fns, opts)`

Add a cover widget to this section. Buttons up/stop/down call open/stop/close. With set, a 0-100% slider is shown under them. With setTilt, a 0-90° slat slider is shown while getTilt gives a number (0 = open, 90 = closed, as in Grenton). Position 0 = closed, 100 = open, as in Grenton; nil (not reported yet) is shown as --. getState lights the button of the movement: 0 = stopped, 1 = up, 2 = down.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "arrows-expand")
- `fns` (table) — {getPosition=function()->number|nil, getState=function()->number|nil, open=function(), close=function(), stop=function(), set=function(position), getTilt=function()->number|nil, setTilt=function(angle)}
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `SectionHandle:covers(id, label, list, opts)`

Add a cover group: one tile moving several covers, with their counts and average position. Buttons up/stop/down call open/stop/close on each cover, the slider setPosition on those with a position, the slat slider (shown when a cover reports getTilt) setTilt on those with a tilt; commands go out 50 ms apart and a new movement (or slat) command drops what is left of the previous one; stop ends both.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `list` (table) — Covers (RemoteCover, VirtualCover) or their paths, _:byTag(...), or a function returning one (read each time; missing paths skipped)
- `opts` (table) — Optional: {icon=string (default "window"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:gate(id, label, opts)`

Add a gate (or a door lock): its state, Open, Close and Stop. Open and Close are pressed and held (Close shown only with close), Stop is a tap.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `opts` (table) — {open=function() (required), close=function()?, stop=function()?, state=function()->"open"|"closed"|"opening"|"closing"|"moving"|nil, hold=true|false|ms (default true = 800 ms; 300-5000), icon=string (default "door-closed"), disabled=function()->bool, visible=function()->bool, span=n}

### `SectionHandle:player(id, label, src, opts)`

Add a media player: artwork, title and artist, previous/play-pause/next, volume, mute and power.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g. the room)
- `src` (table) — A MusicCast device (Plugin.getPlugin("@vclu/musiccast"):create{...}) or a table of functions {getState=function()->{playing, title, artist, album, artwork (http(s) URL or "media:<name>"), volume (0-100), muted, power, online}, play?, pause?, next?, previous?, setVolume?(percent), setMute?(bool), on?, off?}; a missing function hides its button
- `opts` (table) — Optional: {icon=string (default "music-note-beamed"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:forecast(id, label, src, opts)`

Add a weather forecast: the next days (icon, max/min, rain) and a chart of the next hours. src gives {days={{date='YYYY-MM-DD', iconName (or icon), min, max, rain (mm), pop (0-1, or a percent when above 1)}}, hours={{at (unix s), temp, rain}}, updated (optional unix s, shown as "odświeżono HH:MM")}, or nil while there is no forecast yet; days before today in the house's time zone are dropped; opts.hours counts hours: the current one and hours-1 after it (hourly data gives exactly that many points).

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `src` (function) — A function returning the forecast, or the Weather plugin (Plugin.getPlugin("@vclu/weather"))
- `opts` (table) — Optional: {days=1-7 (default 5), hours=0-48 (default 24, 0 hides the chart), unit=string (default "°C"), icon=string (default "cloud-sun"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:table(id, label, rows, opts)`

Add a table: rows from a function, read on every poll, in the columns of opts.columns. Numbers are rounded to the column's decimals, booleans show as ✓ and —, nil as an empty cell; a header tap sorts on the page; on a phone each row is a card. rows must be a list (1..n, no holes); the first 1000 are read and sorted, at most 200 go to the page.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `rows` (function) — Returns the rows: function() -> { {key=value, ...}, ... } (nil or {} shows "brak danych")
- `opts` (table) — {columns={{key=string, label=string?, unit=string?, decimals=0-6?, align="left"|"right"?}, ...} (required), sort=column key (ascending, before limit, empty cells last; default: the order rows gives), desc=true (sort descending), limit=1-200, color=function(row, key)->colour name|#hex|rgb()|hsl()|nil (the cell's colour), icon=string (default "table"), disabled=function()->bool, visible=function()->bool, span=n, size=string}

### `SectionHandle:energy(id, label, opts)`

Add an energy flow: PV, grid, battery and home as nodes, with the power flowing between them. Each function returns the power now (W, or kW with unit="kW"), nil while there is no reading; pv is 0 or more, grid is + taken from the grid and - given to it, battery + charging and - discharging (invert flips one that counts the other way). A node without its function is left out (a house without a battery); home without one is pv + grid - battery, at least 0 (PV without a reading counts as 0). A function that fails shows "—" on its node, the rest of the tile stays.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `opts` (table) — {pv=fn, grid=fn, battery=fn, batterySoc=fn (%), home=fn, unit="W"|"kW" (default "W"), invert={grid=bool, battery=bool}, today={pv=fn, grid_import=fn, grid_export=fn, home=fn} (kWh today, shown under the nodes), icon=string (default "lightning-charge"), disabled=function()->bool, visible=function()->bool, span=n (default 2)}

### `SectionHandle:dimmer(id, label, icon, fns, opts)`

Add a dimmer widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "brightness-high")
- `fns` (table) — {get=function()->number(0-100), set=function(number 0-100), switchOn=function()?, switchOff=function()?, isOn=function()->bool? (default: get() > 0)}
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `SectionHandle:color(id, label, icon, fns, opts)`

Add a color picker widget to this section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "palette")
- `fns` (table) — {getColor=function()->{r,g,b}, setColor=function(r,g,b), get?/set? brightness 0-100, switchOn?, switchOff?, isOn?, getWhite?/setWhite? white 0-100}, or a RemoteRGBLight (white when it has one)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `SectionHandle:colorTemp(id, label, fns, opts)`

Add a colour temperature slider (warm to cool white) to this section. The slider runs warm to cool over a gradient; the value shows as "3000 K" and a word (warm, neutral, cool). A set outside min..max is clamped to it; a reading outside is shown as it is. A toggle when there are switchOn and switchOff, a brightness slider when there are getBrightness and setBrightness.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `fns` (table) — {getKelvin=function()->number|nil, setKelvin=function(kelvin), isOn?, switchOn?, switchOff?, getBrightness?/setBrightness? 0-100}, or an object with getColorTemp/setColorTemp in kelvin (and its switchOn/switchOff/getBrightness/setBrightness when it has them); a two-channel warm/cold white: require("lib/cct").mix(warm, cold)
- `opts` (table) — Optional: {min=2700, max=6500, step=50, unit="kelvin"|"mired" (the functions speak mireds, e.g. Zigbee color_temp), icon=string (default "lightbulb"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:thermostat(id, label, icon, fns, opts)`

Add a thermostat: current temperature, target and +/- for the target. Shows the current temperature and the target ("--" until reported); + and - change the target by step and setTarget is called once, 1 s after the last tap; the chosen value shows until the thermostat reports a new target, at most 90 s. Without setTarget (or opts.readonly) there are no buttons; with getMode the target is set only in manual mode (0), as lib/panel does. The action endpoint refuses a set outside min..max. Modes: a switch under the target. A thermostat object gets the modes in its MODES and "off" (stop; another mode starts it again) by itself: a VirtualThermostat manual (0) and holiday (1), a RemoteThermostat manual, holiday and schedule (2, the CLU's AutoMode). A table of functions gets one with fns.getMode, fns.setMode and opts.modes; getMode gives one of the values, setMode(value) gets the chosen one. In a mode marked readonly (holiday, schedule) there are no + and -. opts.readonly locks the switch too.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — |nil Bootstrap icon name (default "thermometer-half")
- `fns` (table) — {getCurrent=function()->number|nil, getTarget=function()->number|nil, setTarget=function(number)?, getState=function()->number|bool? (1/true active, 0/false off), getMode=function()->number? (0 manual, 1 holiday, 2 schedule, 3 heat-up), setMode=function(value)? (with opts.modes)}, or a thermostat object (RemoteThermostat, VirtualThermostat: getValue, getTarget, setSetpoint, getState, getMode, setMode?)
- `opts` (table) — Optional: {min=5, max=35, step=0.5, unit="°C", readonly=bool or function()->bool (true: no buttons and no mode switch; a function locks them while it returns true), modes={ {value=number|string, label=string, icon=string?, readonly=bool? (no + and - in this mode)}, ... } or {[value]=label} (ordered by value) or false (no switch for an object), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:gauge(id, label, getValue, opts)`

Add a gauge: a value on an arc or a bar between min and max, coloured by thresholds. style="arc" (default) is a 240° arc with the value in the middle, "bar" a horizontal bar with the value at its right; from each threshold's value on the fill takes its colour; a value outside min..max is drawn at the end, the number shows it as it is.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `getValue` (function) — Returns the value: function() -> number|nil (nil shows a dash)
- `opts` (table) — Optional: {min=0, max=100 (above min), unit=string, decimals=0-6, style="arc"|"bar", thresholds={{value, color}, ...} (ascending), target=number|function()->number|nil (a marker, e.g. a power limit), icon=string (default "speedometer2"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string (the fill below the first threshold)}

### `SectionHandle:input(id, label, icon, onSubmit, opts)`

Add a text field with a send button: onSubmit(text) gets the trimmed text (empty text is not sent). onSubmit may return false, "message" (or nil, "message") to refuse: the message shows under the field and the text stays; otherwise the field clears (a returned string is a toast).

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — |nil Bootstrap icon name (default "input-cursor-text")
- `onSubmit` (function) — Called with the text: function(text) -> nil | string | false, message
- `opts` (table) — Optional: {placeholder=string, button=string (a text button; default an icon), maxLength=1-1000 (default 200, checked by vCLU too), disabled=function()->bool, visible=function()->bool, span=n}

### `SectionHandle:list(id, label, getItems, opts)`

Add an editable list: items from getItems(), a checkbox with onToggle, a delete button with onDelete, a text field below with onAdd (as section:input's onSubmit), the item's text edited in place with onEdit. Items keep the order getItems gives; done ones are struck through. An item id the page sends is checked against getItems() before a callback runs.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `getItems` (function) — Returns the items: function() -> { {id=string|number, label=string, done=bool?, note=string?}, ... }
- `opts` (table) — Optional: {onToggle=function(itemId, done), onDelete=function(itemId), onAdd=function(text) -> nil | string | false, message, onEdit=function(itemId, text) -> as onAdd (a tap on the item's text edits it), placeholder=string, empty=string (no items, default "—"), icon=string (default "list-check"), maxItems=1-1000 (shown, default 100), maxLength=1-1000 (onAdd's and onEdit's text, default 200), disabled=function()->bool, visible=function()->bool, span=n}

### `SectionHandle:scene(id, label, draw, opts)`

Add a scene: a drawing described by data (docs/scene-contract.md) that the panel and the apps draw and animate. draw(s) builds it once per definition (a reload, a dynamic dashboard's period) with s:size, s:rect{...}, s:group{...} and the other node methods (core.Draw); values() gives the variables its bindings read, on every poll; a tap or a drag runs opts.actions[action](value) through the usual access checks (readonly, remote confirm, roles), with the value a region of the scene can send. A scene that does not build (an unknown key, a region without a label, over the limits) is the tile's error with the module's line, logged once; the rest of the dashboard stays.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (a client that cannot draw scenes shows it on a plain tile)
- `draw` (function) — Builds the scene: function(s) s:size(w, h); s:rect{...} end
- `opts` (table) — Optional: {values=function()->{name=number|boolean|string}, actions={name=function(value)->nil|string}, icon=string (the plain tile's, default "easel"), visible=function()->bool, span=n, size=string, remote=false|"readonly"|{confirm=true}}

```lua
section:scene('akwa', 'Akwarium', function(s) s:size(400, 240); s:rect{ w = 400, h = 240, fill = '#2f8f86' } end, { values = function() return { temp = 25.5 } end })
```

### `SectionHandle:widget(wtype, id, label, options, opts)`

Add a widget a plugin (plugin:widget) or a module (Draw.widget) defines: a scene drawn from the options given here, which the type checks at this line (unknown, missing or of the wrong type). A plugin's code gets value options as their value of the moment and object options read-only; it changes a home object only through an action mapped here in opts.actions, which runs as this module's code; a mapped function checks value itself: the plugin's scene decides what a tap or drag sends. A type whose plugin is not running is the tile's error, not the module's.

- `wtype` (string) — "<short id>.<name>" (the short id is the part after the slash; "@ns/short.name" when two plugins share it), or a module's "<set>.<name>"
- `id` (string) — Unique widget identifier
- `label` (string) — Display label (a client that cannot draw scenes shows it on a plain tile)
- `options` (table) — |nil The widget's options, as its type declares them
- `opts` (table) — |nil {actions={name=function(value)->nil|string} (yours, in place of the plugin's), icon, visible, span, size, remote=false|"readonly"|{confirm=true}}

```lua
section:widget('aquarium.aquarium', 'akwa', 'Akwarium', { size = { 400, 240 }, temp = _:get('CLU212345678.ONE0001'), light = _:get('CLU212345678.DOU0012') }, { actions = { toggle_light = function() _:get('CLU212345678.DOU0012'):switch() end } })
```

### `SectionHandle:chip(id, icon, fn, opts)`

Add a chip to the header: an icon and a short text from fn, hidden while fn returns nil.

- `id` (string) — Unique widget identifier
- `icon` (string) — Bootstrap icon name (e.g., "alarm", "water", "shield")
- `fn` (function) — function() -> string|nil|{text=string, icon=string, color=string}; nil hides the chip
- `opts` (table) — Optional: {color=string|function()->string|nil, link=URL or dashboard id, disabled=function()->bool, visible=function()->bool}

### `SectionHandle:area(area, opts)`

Fill this section with a widget for every device expose() put in an area, picked by kind: a light, switch or lock a toggle, a dimmer a dimmer, an RGB light the colour widget, a light with getColorTemp/setColorTemp the colour temperature (2700-6500 K), a cover a cover, temperature and humidity a status; lights first, then covers, then the rest by name. Filled when something is exposed or unexposed, so devices a plugin exposes later show up; widgets added by hand come after them; a read-only device's widget is disabled. Like the panel, expose(obj, type, { dashboard = false }) keeps an object off dashboards and dashboard = true puts one of those kinds on them even when kinds leaves it out (other kinds have no widget and log a warning). Widget ids are "area:" .. path, other bytes as %XX. Anyone who can open the dashboard controls what is exposed in the area later: use :auth('session') or 'pin'; access profiles of MQTT, HomeKit and MCP do not apply here.

- `area` (string) — Area name, or a list of names (one room under two names)
- `opts` (table) — Optional: {kinds={"light","dimmer","cover","temperature","humidity"} (also "switch", "lock"), skip={path, ...}}

### `SectionHandle:floor(floor, opts)`

Add one section per area on a floor (delegates to DashboardBuilder:floor).

### `SectionHandle:room(id, area, opts)`

Add a room tile: the area's name, how many lights and switches are on and covers open, its temperature and humidity ("Sypialnia · 2 włączone · 21,5 °C · 60 %"); a tap opens the room's widgets, chosen as section:area does (same kinds, skip and ids), over the page. Lights, dimmers and switches count as on above 0, covers as open above 0 or while moving; only what the room shows is counted. Temperature and humidity default to the area's devices of that kind (the average of several, left out with none).

- `id` (string) — Unique widget identifier
- `area` (string) — Area name, or a list of names (one room under two names)
- `opts` (table) — Optional: {title=string, temperature=path|function()->number, humidity=path|function()->number, kinds, skip (as section:area), icon=string, link=dashboard id|/path|http(s) URL (opens it instead of the room), disabled=function()->bool (also disables the room's widgets), visible=function()->bool, span=n, size=string, color=string}

### `SectionHandle:when(periods, fn)`

Conditional block: only execute fn if current time matches any of the given periods.

- `periods` (table) — Array of period names ("morning","afternoon","evening","night")
- `fn` (function) — Receives self (SectionHandle) as argument

### `SectionHandle:section(name, icon, opts)`

Start a new section (delegates to DashboardBuilder:section).

### `SectionHandle:header()`

Start a header section (delegates to DashboardBuilder:header).

### `SectionHandle:build()`

Finalize and register the dashboard (delegates to DashboardBuilder:build).

### `SectionHandle:name(s)`

Set dashboard name (delegates to DashboardBuilder:name).

### `SectionHandle:theme(t)`

Set dashboard name (delegates to DashboardBuilder:name). Set dashboard theme (delegates to DashboardBuilder:theme).

### `SectionHandle:poll(n)`

Set dashboard name (delegates to DashboardBuilder:name). Set dashboard theme (delegates to DashboardBuilder:theme). Set dashboard poll interval (delegates to DashboardBuilder:poll).

### `SectionHandle:tabGroup(g)`

Set dashboard name (delegates to DashboardBuilder:name). Set dashboard theme (delegates to DashboardBuilder:theme). Set dashboard poll interval (delegates to DashboardBuilder:poll). Add dashboard to a tab group (delegates to DashboardBuilder:tabGroup).

### `SectionHandle:remote(spec)`

Make the dashboard reachable through vclu cloud (see DashboardBuilder:remote).

### `SectionHandle:roles(...)`

Who sees the remote dashboard in vclu cloud (see DashboardBuilder:roles).

### `SectionHandle:width(w)`

Set the page width (delegates to DashboardBuilder:width).

### `SectionHandle:part(p)`

Set how much of the page's width this section takes, so sections stand side by side: 'half', 'third' or 'quarter' of a wide screen (a third or a quarter takes half on a portrait tablet; on a phone every section takes the whole width), 'full' (default) the whole width. A third or a quarter shows its tiles in at most 2 columns unless section(name, icon, { columns = n }) says otherwise. :width() is the page's.

- `p` (string) — "full", "half", "third" or "quarter"

### `SectionHandle:side(where)`

Put the header in a column beside the sections on a wide screen (wall tablets): on the left (default) or the right; on a phone and a portrait tablet it stays above them.

- `where` (string) — "left" (default, also without an argument) or "right"

### `DashboardBuilder:name(s)`

Set the display name for this dashboard.

- `s` (string) — Display name shown in navigation

### `DashboardBuilder:icon(s)`

Set the icon for this dashboard.

- `s` (string) — Bootstrap icon name (e.g., "house", "thermometer", "camera-video")

### `DashboardBuilder:columns(n)`

Set the number of grid columns.

- `n` (number) — Number of columns (default 3)

### `DashboardBuilder:width(w)`

Set the page width: 'full' fills the screen edge to edge (wall tablets), 'normal' (default) keeps wide screens centred.

- `w` (string) — "full" or "normal"

### `DashboardBuilder:auth(s)`

Set the authentication mode ("public", "pin").

- `s` (string) — Auth mode: "public" (no auth) or "pin" (requires PIN)

### `DashboardBuilder:pin(s)`

Set the PIN code: without :auth(...) the panel asks for it too (auth "pin"); :auth("public") keeps the panel open and the PIN only for remote{pin = true}.

- `s` (string) — PIN code

### `DashboardBuilder:poll(n)`

Set the poll interval in seconds. A page gets state changes at once over its WebSocket; values that no state change shows (the time, a variable) are read again every n seconds, and a page without the socket polls them that often.

- `n` (number) — Poll interval in seconds (default 2)

### `DashboardBuilder:theme(t)`

Set the dashboard theme: a table, or a function returning one that vclu calls each time the page or its definition is served (an error or no table: no theme, logged once until it gives one again).

- `t` (table) — {accent, background, cardBg, text (CSS colours), wallpaper ("media:<name>", a /path of this vclu or an https:// address; anything else is dropped with a log line)}, or a function returning it

### `DashboardBuilder:tabGroup(name)`

Add this dashboard to a named tab group for navigation.

- `name` (string) — Tab group name (dashboards with same group show as tabs)

### `DashboardBuilder:remote(spec)`

Make the dashboard reachable from the apps: :remote() (or true) through vclu cloud and on the home network, :remote(false) to take it back, or a table {pin = true (remote viewers also enter the PIN), poll = seconds (default 5, at least 2), lan = true (only on the home network, never through the cloud)}. Every member of the home sees it, or with :roles(...) only those given one of those roles in the cloud. Without it the dashboard never leaves the house. Widgets narrow it with opts.remote: false (not sent), 'readonly', or {confirm = true}.

- `spec` (boolean) — |table|nil nothing or true, false, or the options

### `DashboardBuilder:roles(...)`

Who sees the remote dashboard in vclu cloud: people given one of these roles there (e.g. 'domownicy', 'gosia'). The cloud decides; vCLU only passes the names on. Without it every member of the home sees it. A function instead of names decides again and again (e.g. the cleaner only on Tuesdays 9-13): it returns the roles as a table, and the cloud gets each change within about 15 s; nil, an empty table or an error hide the dashboard from everyone in the cloud.

### `DashboardBuilder:car()`

Mark the dashboard for the apps' car screen: at most 6 widgets in one section (no header), only toggle, button, gate (with hold = false) and cover, no hold, no visible, no remote = false, no lan = true (a car is away from home); it must be :remote(). It may have :remote({ pin = true }) with its :pin(): the apps keep the PIN on the phone behind Face ID or the fingerprint and send it with the action; it is never typed in the car. Checked when the module loads; it stays an ordinary dashboard too. A label over 12 characters is cut in the car (a warning).

### `SectionHandle:car()`

Mark the dashboard for the apps' car screen (see DashboardBuilder:car).

### `DashboardBuilder:header()`

Start a header section (must be called before any section).

### `DashboardBuilder:section(name, icon, opts) → SectionHandle Handle for adding widgets to this section`

Start a new named section for grouping widgets.

- `name` (string) — Section title
- `icon` (string) — Bootstrap icon name
- `opts` (table) — Optional: {columns=number, covers=true (the header counts the section's covers open, moving and closed), visible=function()->bool (false or nil hides the section; it also goes when none of its widgets is shown)}

**Returns:** SectionHandle Handle for adding widgets to this section

### `DashboardBuilder:floor(floor, opts)`

Add one section per area on a floor (expose(..., { area = "Salon", floor = "Parter" })), each filled as section:area; areas with nothing to show are left out. Read each time the dashboard is, so new areas show up. Start a section() to add widgets by hand after it. With rooms = true: one section named after the floor with a room tile per area (section:room).

- `floor` (string) — Floor name
- `opts` (table) — Optional: {order={area, ...} (first, in this order; the rest by name), titles={[area]=title}, kinds, skip, rooms=true, visible=function()->bool (each of its sections)}

### `DashboardBuilder:part(p)`

Set the part of the page the last section takes (see SectionHandle:part); after dash:floor(), each of its sections.

- `p` (string) — "full", "half", "third" or "quarter"

### `DashboardBuilder:room(id, area, opts)`

Add a room tile to the current section (see SectionHandle:room).

- `id` (string) — Unique widget identifier
- `area` (string) — Area name, or a list of names
- `opts` (table) — Optional: as SectionHandle:room

### `DashboardBuilder:button(id, label, icon, onTap, opts)`

Add a button widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "power", "door-open")
- `onTap` (function) — Callback fired on button press: function()
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool, confirm=string, hold=true|ms (press and hold 800 ms or 300-5000 ms; not with confirm)}

### `DashboardBuilder:toggle(id, label, icon, getValue, onToggle, opts)`

Add a toggle widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "lightbulb", "lamp")
- `getValue` (function) — Returns current state: function() -> boolean|number (truthy=on)
- `onToggle` (function) — Called with desired state: function(bool) — use switchOn/switchOff, NOT toggle()
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool, hold=true|ms (press and hold 800 ms or 300-5000 ms to switch)}

### `DashboardBuilder:slider(id, label, min, max, getValue, onSet, opts)`

Add a slider widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `min` (number) — Minimum slider value
- `max` (number) — Maximum slider value
- `getValue` (function) — Returns current value: function() -> number
- `onSet` (function) — Called with new value: function(number)
- `opts` (table) — Optional: {step=number, unit=string, icon=string, disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:status(id, label, icon, getValue, unit, opts)`

Add a status widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "thermometer-half", "droplet")
- `getValue` (function) — Returns current value: function() -> number|string
- `unit` (string) — Unit suffix displayed after value (e.g., "°C", "%", "lx")
- `opts` (table) — Optional: {decimals=0-6 (a number is shown rounded to that many places), disabled=function()->bool, visible=function()->bool, color=string|function()->string|nil}

### `DashboardBuilder:link(id, label, icon, url, opts)`

Add a link widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name
- `url` (string) — |function http(s):// URL, a path starting with /, tel:, mailto: or a dashboard id; or function() -> one of these (anything else: no link, the tile disabled)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:chart(id, label, metricPath, opts)`

Add a chart widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g., "Temperatura 24h")
- `metricPath` (string) — Metric path registered via metric() (e.g., "temp:salon", "salda:outsideAir"), or one vCLU writes itself: "vclu:disk_free_bytes", "vclu:history_bytes", "vclu:log_bytes_per_hour" (every 15 min), "runtime:memory_mb", "runtime:goroutines" (every minute), "matter:devices", "matter:fabrics", "matter:sessions", "matter:commands", "matter:failures" (every minute while the Matter bridge runs; commands and failures in that minute), "runtime:busy_percent", "runtime:loop_lag_ms" (every 10 s)
- `opts` (table) — Optional: {range=string (any duration such as "30m", "2h", "24h", "7d"; default "2h", or the first of ranges; 30m/2h/24h/7d have tuned refresh, others refresh every 60 s), ranges={durations up to "366d"} (the viewer switches between them on the chart, e.g. {"24h", "7d", "30d", "90d", "365d"}; beyond what vCLU keeps the chart comes from the cloud for metrics with cloud = true), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), min=n, max=n (Y axis), fill=bool (default true), refresh=seconds, span=n, color=string, visible=function()->bool}

### `DashboardBuilder:bars(id, label, metricPath, opts)`

Add a bar chart of a metric to the current section: one bar per hour, day, week or month of the house's zone.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g., "Energia dziennie")
- `metricPath` (string) — Metric path registered via metric() (e.g., "energia:licznik"), or one vCLU writes itself (see chart), or a function returning the samples itself: function() -> {{t = unix seconds, v = number}, ...} (any order, up to 10000, read when the page asks, kept as long as the function keeps them; e.g. a plugin's manual meter readings)
- `opts` (table) — Optional: {range=string (a duration up to "366d"; default "7d"), bucket="1h"|"1d"|"1w"|"1mo" (weeks from Monday, calendar months; default "1h" below 2 days, "1d" up to 62, "1w" up to 182, else "1mo"; at most 744 bars), agg="avg"|"sum"|"max"|"min"|"delta" (default "avg", the mean of the samples; sum depends on the sampling interval; delta: what a growing counter such as a kWh meter added in each bar, a single bad reading or a reset adds nothing), unit=string ("B" or "B/h": bytes shown in KB, MB, GB or TB), decimals=0-6, color=string, compare=metricPath or function (a second bar beside each), compareLabel=string, visible=function()->bool, span=n, size=string, refresh=seconds (at least 30)}; samples are kept metrics.retentionDays (default 7) days, older ones come from the cloud for metrics with cloud = true

### `DashboardBuilder:calendar(id, label, cal, opts)`

Add a calendar widget to the current section: a month grid and the day of a tapped date.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `cal` (table) — Calendar from Calendar.new(...):build(), or its id
- `opts` (table) — Optional: {view="month"|"day", tags={...}, schedules={ids drawn as 24 h bars in the day view} or true for all of the calendar's, holidays=true (holiday names, on by default), namedays=false (name days in the day view), sun=true (sunrise and sunset in the day view, with :location()), span=n, visible=function()->bool}; what is off is not sent to the browser

### `DashboardBuilder:schedule(id, label, cal, scheduleId, opts)`

Add a schedule widget to the current section: the week of an editable calendar schedule, edited on the page by who the schedule's :roles() allow. A CLU's scheduler takes the calendar's place: schedule(id, label, _:get("CLU212345678.SCH0001"), opts), its week plan in steps of 15 minutes, with a switch to start and stop it.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `cal` (table) — Calendar from Calendar.new(...):build(), or its id; or a CLU's scheduler (RemoteScheduler)
- `scheduleId` (string) — An editable schedule of the calendar (:schedule(...):editable()); with a scheduler, opts
- `opts` (table) — Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}

```lua
dash:section("Ogrzewanie"):schedule("tydzien", "Tydzień", _:get("CLU212345678.SCH0001"))
```

### `DashboardBuilder:eventScheduler(id, label, obj, opts)`

Add an event scheduler widget: the rules of a CLU's event scheduler (EventScheduler), each switched on and off and deleted, new ones added (time and days), the scheduler started and stopped. The CLU keeps the rules: every change goes to it and the list is read back.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `obj` (table) — The scheduler, a RemoteEventScheduler: _:get("CLU212345678.SCH0001")
- `opts` (table) — Optional: {span=n, visible=function()->bool, disabled=function()->bool, remote=false|'readonly'}; a scheduler made readonly() is shown without controls

```lua
dash:section("Ogród"):eventScheduler("podlewanie", "Podlewanie", _:get("CLU212345678.SCH0001"))
```

### `DashboardBuilder:select(id, label, icon, options, getValue, onSelect, opts)`

Add a select widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name
- `options` (table) — Array of strings or {value=any, label=string} (a list, not a function)
- `getValue` (function) — Returns current selected value: function() -> any
- `onSelect` (function) — Called with selected value: function(any)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:image(id, label, url, opts)`

Add an image widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `url` (string) — |function Image URL, "media:<name>" (a picture of Media in the panel), or function() -> either
- `opts` (table) — Optional: {refresh=seconds (reloads the image), height=px, align="center"|"right" (the label), camera=id (the Camera.register camera it shows when url is not Camera.snapshotUrl(id); false: not a camera), visible=function()->bool}

### `DashboardBuilder:frame(id, label, url, opts)`

Add a framed page (a Grafana panel, a device's page) to the current section. The viewer's browser loads it, not vclu. Never sent through vclu cloud: remote viewers do not see it. Not on a plugin's dashboard.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `url` (string) — An http:// or https:// address, at most 2048 characters
- `opts` (table) — Optional: {height=px (50-2000, default 300), aspect="16:9" (instead of height), fullscreen=true (a button opening the page over the whole dashboard), visible=function()->bool, span=n}

### `DashboardBuilder:group(label, icon, opts)`

Add a group label widget to the current section.

- `label` (string) — Group heading text
- `icon` (string) — Bootstrap icon name (optional)
- `opts` (table) — Optional: {visible=function()->bool (false or nil hides the label and the widgets after it, up to the next group)}

### `DashboardBuilder:cover(id, label, icon, fns, opts)`

Add a cover widget to the current section. Buttons up/stop/down call open/stop/close. With set, a 0-100% slider is shown under them. With setTilt, a 0-90° slat slider is shown while getTilt gives a number (0 = open, 90 = closed, as in Grenton). Position 0 = closed, 100 = open, as in Grenton; nil (not reported yet) is shown as --. getState lights the button of the movement: 0 = stopped, 1 = up, 2 = down.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "arrows-expand")
- `fns` (table) — {getPosition=function()->number|nil, getState=function()->number|nil, open=function(), close=function(), stop=function(), set=function(position), getTilt=function()->number|nil, setTilt=function(angle)}
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:gate(id, label, opts)`

Add a gate (or a door lock) to the current section: its state, Open, Close and Stop. Open and Close are pressed and held (Close shown only with close), Stop is a tap.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `opts` (table) — {open=function() (required), close=function()?, stop=function()?, state=function()->"open"|"closed"|"opening"|"closing"|"moving"|nil, hold=true|false|ms (default true = 800 ms; 300-5000), icon=string (default "door-closed"), disabled=function()->bool, visible=function()->bool, span=n}

### `DashboardBuilder:covers(id, label, list, opts)`

Add a cover group to the current section: one tile moving several covers, with their counts and average position. Buttons up/stop/down call open/stop/close on each cover, the slider setPosition on those with a position, the slat slider (shown when a cover reports getTilt) setTilt on those with a tilt; commands go out 50 ms apart and a new movement (or slat) command drops what is left of the previous one; stop ends both.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `list` (table) — Covers (RemoteCover, VirtualCover) or their paths, _:byTag(...), or a function returning one (read each time; missing paths skipped)
- `opts` (table) — Optional: {icon=string (default "window"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `DashboardBuilder:player(id, label, src, opts)`

Add a media player to the current section: artwork, title and artist, previous/play-pause/next, volume, mute and power.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label (e.g. the room)
- `src` (table) — A MusicCast device or a table of functions {getState, play?, pause?, next?, previous?, setVolume?, setMute?, on?, off?}
- `opts` (table) — Optional: {icon=string, disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `DashboardBuilder:forecast(id, label, src, opts)`

Add a weather forecast to the current section: the next days and a chart of the next hours.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `src` (function) — A function returning {days={...}, hours={...}, updated?} or nil, or the Weather plugin
- `opts` (table) — Optional: {days=1-7, hours=0-48, unit=string, icon=string, disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `DashboardBuilder:table(id, label, rows, opts)`

Add a table to the current section: rows from a function, in the columns of opts.columns.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `rows` (function) — Returns the rows: function() -> { {key=value, ...}, ... }
- `opts` (table) — {columns={{key, label?, unit?, decimals?, align?}, ...} (required), sort, desc, limit=1-200, color=function(row, key), icon, disabled, visible, span, size}

### `DashboardBuilder:energy(id, label, opts)`

Add an energy flow to the current section: PV, grid, battery and home with the power between them.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `opts` (table) — {pv=fn, grid=fn, battery=fn, batterySoc=fn, home=fn, unit="W"|"kW", invert={grid, battery}, today={pv, grid_import, grid_export, home}, icon=string, disabled=function()->bool, visible=function()->bool, span=n}

### `DashboardBuilder:dimmer(id, label, icon, fns, opts)`

Add a dimmer widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "brightness-high")
- `fns` (table) — {get=function()->number(0-100), set=function(number 0-100), switchOn=function()?, switchOff=function()?, isOn=function()->bool? (default: get() > 0)}
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:color(id, label, icon, fns, opts)`

Add a color picker widget to the current section.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — Bootstrap icon name (e.g., "palette")
- `fns` (table) — {getColor=function()->{r,g,b}, setColor=function(r,g,b), get?/set? brightness 0-100, switchOn?, switchOff?, isOn?, getWhite?/setWhite? white 0-100}, or a RemoteRGBLight (white when it has one)
- `opts` (table) — Optional: {disabled=function()->bool, visible=function()->bool}

### `DashboardBuilder:gauge(id, label, getValue, opts)`

Add a gauge to the current section: a value on an arc or a bar between min and max. style="arc" (default) is a 240° arc with the value in the middle, "bar" a horizontal bar with the value at its right; from each threshold's value on the fill takes its colour; a value outside min..max is drawn at the end, the number shows it as it is.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `getValue` (function) — Returns the value: function() -> number|nil (nil shows a dash)
- `opts` (table) — Optional: {min=0, max=100 (above min), unit=string, decimals=0-6, style="arc"|"bar", thresholds={{value, color}, ...} (ascending), target=number|function()->number|nil (a marker, e.g. a power limit), icon=string (default "speedometer2"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string (the fill below the first threshold)}

### `DashboardBuilder:input(id, label, icon, onSubmit, opts)`

Add to the current section a text field with a send button: onSubmit(text) gets the trimmed text (empty text is not sent). onSubmit may return false, "message" (or nil, "message") to refuse: the message shows under the field and the text stays; otherwise the field clears (a returned string is a toast).

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — |nil Bootstrap icon name (default "input-cursor-text")
- `onSubmit` (function) — Called with the text: function(text) -> nil | string | false, message
- `opts` (table) — Optional: {placeholder=string, button=string (a text button; default an icon), maxLength=1-1000 (default 200, checked by vCLU too), disabled=function()->bool, visible=function()->bool, span=n}

### `DashboardBuilder:list(id, label, getItems, opts)`

Add an editable list to the current section: items from getItems(), a checkbox with onToggle, a delete button with onDelete, a text field below with onAdd (as section:input's onSubmit), the item's text edited in place with onEdit. Items keep the order getItems gives; done ones are struck through. An item id the page sends is checked against getItems() before a callback runs.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `getItems` (function) — Returns the items: function() -> { {id=string|number, label=string, done=bool?, note=string?}, ... }
- `opts` (table) — Optional: {onToggle=function(itemId, done), onDelete=function(itemId), onAdd=function(text) -> nil | string | false, message, onEdit=function(itemId, text) -> as onAdd (a tap on the item's text edits it), placeholder=string, empty=string (no items, default "—"), icon=string (default "list-check"), maxItems=1-1000 (shown, default 100), maxLength=1-1000 (onAdd's and onEdit's text, default 200), disabled=function()->bool, visible=function()->bool, span=n}

### `DashboardBuilder:colorTemp(id, label, fns, opts)`

Add a colour temperature slider (warm to cool white) to the current section. The slider runs warm to cool over a gradient; the value shows as "3000 K" and a word (warm, neutral, cool). A set outside min..max is clamped to it; a reading outside is shown as it is. A toggle when there are switchOn and switchOff, a brightness slider when there are getBrightness and setBrightness.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `fns` (table) — {getKelvin=function()->number|nil, setKelvin=function(kelvin), isOn?, switchOn?, switchOff?, getBrightness?/setBrightness? 0-100}, or an object with getColorTemp/setColorTemp in kelvin (and its switchOn/switchOff/getBrightness/setBrightness when it has them); a two-channel warm/cold white: require("lib/cct").mix(warm, cold)
- `opts` (table) — Optional: {min=2700, max=6500, step=50, unit="kelvin"|"mired" (the functions speak mireds, e.g. Zigbee color_temp), icon=string (default "lightbulb"), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `DashboardBuilder:thermostat(id, label, icon, fns, opts)`

Add a thermostat to the current section: current temperature, target and +/- for the target. Shows the current temperature and the target ("--" until reported); + and - change the target by step and setTarget is called once, 1 s after the last tap; the chosen value shows until the thermostat reports a new target, at most 90 s. Without setTarget (or opts.readonly) there are no buttons; with getMode the target is set only in manual mode (0), as lib/panel does. The action endpoint refuses a set outside min..max. Modes: a switch under the target. A thermostat object gets the modes in its MODES and "off" (stop; another mode starts it again) by itself: a VirtualThermostat manual (0) and holiday (1), a RemoteThermostat manual, holiday and schedule (2, the CLU's AutoMode). A table of functions gets one with fns.getMode, fns.setMode and opts.modes; getMode gives one of the values, setMode(value) gets the chosen one. In a mode marked readonly (holiday, schedule) there are no + and -. opts.readonly locks the switch too.

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `icon` (string) — |nil Bootstrap icon name (default "thermometer-half")
- `fns` (table) — {getCurrent=function()->number|nil, getTarget=function()->number|nil, setTarget=function(number)?, getState=function()->number|bool? (1/true active, 0/false off), getMode=function()->number? (0 manual, 1 holiday, 2 schedule, 3 heat-up), setMode=function(value)? (with opts.modes)}, or a thermostat object (RemoteThermostat, VirtualThermostat: getValue, getTarget, setSetpoint, getState, getMode, setMode?)
- `opts` (table) — Optional: {min=5, max=35, step=0.5, unit="°C", readonly=bool or function()->bool (true: no buttons and no mode switch; a function locks them while it returns true), modes={ {value=number|string, label=string, icon=string?, readonly=bool? (no + and - in this mode)}, ... } or {[value]=label} (ordered by value) or false (no switch for an object), disabled=function()->bool, visible=function()->bool, span=n, size=string, color=string}

### `DashboardBuilder:scene(id, label, draw, opts)`

Add a scene to the current section: a drawing described by data that the panel and the apps draw and animate (as section:scene).

- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `draw` (function) — Builds the scene: function(s) s:size(w, h); s:rect{...} end
- `opts` (table) — Optional: {values=function()->table, actions={name=function(value)}, icon, visible, span, size, remote}

### `DashboardBuilder:widget(wtype, id, label, options, opts)`

Add a widget a plugin or a module defines to the current section (as section:widget).

- `wtype` (string) — "<plugin>.<name>" or a module's "<set>.<name>"
- `id` (string) — Unique widget identifier
- `label` (string) — Display label
- `options` (table) — |nil The widget's options
- `opts` (table) — |nil {actions, icon, visible, span, size, remote}

### `DashboardBuilder:when(periods, fn)`

Conditional block: only execute fn if current time matches any of the given periods.

- `periods` (table) — |string Period name(s): "morning","afternoon","evening","night"
- `fn` (function) — Receives self (DashboardBuilder) as argument

### `DashboardBuilder:build()`

Finalize and register the dashboard in the global registry.

### `Dashboard.new(id)`

Create a new DashboardBuilder for the given ID.

### `Dashboard.dynamic(id, builderFn)`

Register a dynamic dashboard that rebuilds on every definition request. The builder function receives a fresh DashboardBuilder and should configure it. build() is called automatically if the function doesn't call it.

- `id` (string) — Dashboard ID
- `builderFn` (function) — (DashboardBuilder) Builder function

### `Dashboard.timeOfDay() → string "morning"|"afternoon"|"evening"|"night"`

Return current time-of-day period name.

**Returns:** string "morning"|"afternoon"|"evening"|"night"

### `Dashboard.periodLabel(period)`

Return human-friendly label for a period.

---

## core.Draw

### `DrawHandle:size(w, h) → table the scene (s), for a chain`

The scene's size in its own units; the tile keeps its aspect ratio and scales it to its width.

- `w` (number) — Width above 0
- `h` (number) — Height above 0

**Returns:** table the scene (s), for a chain

### `DrawHandle:bg(color) → table the scene (s)`

The tile's background: a colour or a theme token (default "$surface").

- `color` (string) — "#rrggbb", "#rrggbbaa" or a token such as "$surface2", "$accent/55"

**Returns:** table the scene (s)

### `DrawHandle:fog(color) → table the scene (s)`

The colour depth fades towards (a group's z); a group's own fog takes over inside it.

- `color` (string) — A colour or a theme token

**Returns:** table the scene (s)

### `DrawHandle:i18n(langs) → table the scene (s)`

Translations of the scene's strings (texts, labels, map results, formats); Polish is the source. Several calls add up.

- `langs` (table) — { en = { ["Salon"] = "Living room", ["%.1f °C"] = "%.1f °C" } }

**Returns:** table the scene (s)

### `DrawHandle:symbol(name) → table the symbol's builder: its node methods add to the symbol`

A drawing defined once and placed by s:use{ symbol = name, x, y, scale, params }. Inside it {p = "name"} is a parameter's value, and a binding to "$name" reads the variable the parameter names.

- `name` (string) — The symbol's name

**Returns:** table the symbol's builder: its node methods add to the symbol

```lua
local mcb = s:symbol('mcb'); mcb:rect{ w = 21, h = 84, fill = Draw.bind('$state', { map = { [true] = '#d9343c', [false] = '#2fae5f' } }) }
```

### `DrawHandle:rect(t) → table the same builder, for a chain`

A rectangle: x, y (0), w, h, r (corner radius), fill and stroke (stroke, sw, cap, dash, flow); show, opacity; tap or drag makes it a region (it needs a fill and a label).

- `t` (table) — The node's keys

**Returns:** table the same builder, for a chain

### `DrawHandle:ellipse(t) → table the same builder`

An ellipse: cx, cy (0), rx, ry (= rx), arc = {start, end} (degrees, 0 at the top, clockwise; only a stroke), fill and stroke; tap or drag on a full ellipse.

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:path(t) → table the same builder`

A path: d (SVG path data, starting with M), fill and stroke; flow = {speed, dash, idle} moves dashes along it.

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:text(t) → table the same builder`

One line of text: text (a string or a binding with format), x, y (its middle), size (12), weight (400), align ("left", "center", "right"), mono, maxW (shrinks to fit), fill ("$text").

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:icon(t) → table the same builder`

An icon every client ships, by name (alert, bulb, drop, fan, filter, flame, home, lock, power, pylon, shield, sun, thermo, unlock, walk): x, y (its centre), size (24), sw (2), fill ("$text").

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:image(t) → table the same builder`

A picture stretched to x, y, w, h: href = "media:<name>" (the media library) or a PNG or JPEG data URI up to 256 KiB; a binding's value "media:<name>" is given its address too.

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:use(t) → table the same builder`

Places a symbol: symbol (its name), x, y, scale, params = {name = value} for its {p = name} and "$name" bindings. Not inside a symbol.

- `t` (table) — The node's keys

**Returns:** table the same builder

### `DrawHandle:group(t) → table the group's builder: its node methods add children`

A group: x, y, rotate, scale, z (0 front .. 1 back), fog, clip (a rect, ellipse or path table with kind), behave (sway, wander, school, emit, spin, pulse, or a list), press, tap or drag with area = {x, y, w, h}. Its children are added through the builder it returns.

- `t` (table) — |nil The group's keys

**Returns:** table the group's builder: its node methods add children

```lua
s:group{ x = 336, y = 25, press = 0.86, tap = { action = 'pump', label = 'Pompa', area = { -18, -18, 36, 36 } } }:ellipse{ rx = 16, fill = '$accent' }:icon{ name = 'drop', size = 18 }
```

### `Draw.bind(name, form) → table the binding`

A binding: the property follows the widget's variable name through the form's mapping (map, range with to or colors, format, abs, tween), as {bind = name, ...}.

- `name` (string) — The variable from opts.values ("$name" inside a symbol: the variable its parameter names)
- `form` (table) — |nil { map = { [true] = 1, [false] = 0, ["else"] = 0.5 } } or { range = {16, 26}, to = {-135, 135}, tween = 120 } or { format = "%.1f °C" }

**Returns:** table the binding

```lua
s:text{ text = Draw.bind('temp', { format = '%.1f °C' }) }
```

### `Draw.widget(name, spec)`

Defines a widget type in a module, placed with section:widget("<set>.<name>", ...). The spec is plugin:widget's: options checked at the user's line, draw(s, o, given) builds the scene once per definition (given: { name = true } for each option the user gave, also a value option that reads nil for now), values(o) gives its variables on every poll, actions = { name = function(o, value) } run on its taps and drags, strings = { en = {...} } translates its Polish strings. A module's type goes before a plugin's of the same name.

- `name` (string) — "<set>.<name>", lower-case letters, digits and _
- `spec` (table) — { options = { size = { type = "numbers", count = 2, required = true } }, draw = function(s, o, given) end, values = function(o) end, actions = {}, strings = {} }

```lua
Draw.widget("dom.kafel", { options = { kolor = { type = "color", default = "$accent" } }, draw = function(s, o) s:size(100, 40); s:rect{ w = 100, h = 40, fill = o.kolor } end })
```

---

## lib.panel

### `Panel.lang(code)`

Sets Panel.strings to a language ("pl"); English is the default.

- `code` (string) — Language code from Panel.languages

### `Panel.map(s)`

Text with the letters the panel lacks replaced.

### `Panel.text(s)`

Text as the panel can print it: letters mapped, cut to MAX_TEXT.

### `Screen:text(x, y, s, font)`

Text at x, y (y is the top), font 1-3; cut to 15 characters.

### `Screen:textRight(y, s, font, right)`

Text aligned to the right edge (or to x as its right end).

### `Screen:textCenter(y, s, font, x0, x1)`

Text centred between x0 and x1 (default: the whole width).

### `Screen:float(x, y, n, precision, font)`

A number printed by the panel itself, with precision 0-2.

### `Screen:line(x, y, xe, ye, color)`

A line from x, y to xe, ye (color 1 white, 0 black).

### `Screen:rule(y)`

A horizontal rule across the screen.

### `Screen:point(x, y, color)`

One pixel.

### `Screen:icon(x, y, file)`

An icon from the panel's card: file name without .bmp (most are 64 x 32, arrows 16 x 16).

### `Panel.new(obj) → Panel`

Takes over a panel.

- `obj` (RemotePanel) — The panel from the OM import

**Returns:** Panel

### `Panel.find(id)`

A panel from the OM import by its object id or name ("PAN1085"), or nil.

### `Panel:buttons(map)`

Which physical button is in which corner.

- `map` (table) — { tl = "btn1", tr = "btn2", bl = "btn3", br = "btn4" }

### `Panel:back(corner)`

The corner that is back on every screen (default "tr"; ok is below or above it).

### `Panel:home(page)`

The home page (a menu); without an argument, goes home.

### `Panel:sleepAfter(seconds)`

After this many seconds without input: the idle screen, or home.

### `Panel:onGesture(name, fn)`

A gesture handler: name "swipe:up" / "swipe:down" / "swipe:left" / "swipe:right".

### `Panel:onProximity(fn)`

Called when someone comes close to the panel.

### `Panel:open(page)`

Opens a page on top of the current one.

### `Panel:goBack()`

Closes the current page; on home, goes to the idle screen.

### `Panel:goHome()`

Closes every page and shows home.

### `Panel:goIdle()`

Closes every page and shows the idle screen (or home).

### `Panel:name(name, page)`

Names a page so panel:open("name") and gestures can open it.

### `Panel:debounce(key, seconds, fn)`

Runs fn once, seconds after the last call with this key.

### `Panel:notify(text, opts)`

Shows a message over the current page; OK, back or the timeout closes it.

- `text` (string)
- `opts` (table) — |nil { beep = true, seconds = 30, title = "..." }

### `Panel:redraw(full)`

Asks for a redraw; changes within REDRAW_MS make one frame.

- `full` (boolean) — Kept for callers; every frame redraws the whole screen

### `Panel.register(name, factory)`

Adds a page type: Panel.<name>(...) calls factory(...) and returns the page.

### `Panel.menu(name, submenus)`

A list of rows; up/down move, OK opens or edits, back leaves (or cancels an edit).

- `name` (string) — Title
- `submenus` (table) — |nil Menus to add as submenus (empty ones are left out)

### `Menu:item(label, page)`

A row that opens a page or a submenu (also Menu:submenu).

### `Menu:submenu(label, menu)`

A row that opens a menu; a menu with no rows adds nothing. Without a label: the menu's name.

### `Menu:toggle(label, obj)`

A row with an on/off object (or its registry path); OK switches it. No object: no row.

### `Menu:value(label, src, format, page)`

A read-only value; with a page (e.g. Panel.chart), OK opens it.

### `Menu:number(label, get, set, opts)`

A number edited in place: OK, then +/-, OK sets it once, back cancels.

- `label` (string) — Row label
- `get` (function) — Returns the current value
- `set` (function) — Gets the new value once, on OK
- `opts` (table) — { step = 1, min, max, format = "%.1f", watch = obj }

### `Menu:dimmer(obj, opts)`

A dimmer's brightness edited in place, 0-100 by 10; 0 shows OFF. No object: no row.

- `obj` (table) — |string Object with getBrightness/setBrightness (percent), or its path; without them the row switches it on and off
- `opts` (table) — |nil { step = 10, format }

### `Menu:choice(label, get, set, opts)`

One of a list of options edited in place.

- `label` (string) — Row label
- `get` (function) — Returns the current option
- `set` (function) — Gets the chosen option once, on OK
- `opts` (table) — { options = { "A", "B" }, watch = obj }

### `Menu:action(label, fn, opts)`

A row that runs fn(panel) (or opens a page); opts.confirm asks first.

### `Panel.kind(obj) → string|nil "switch", "light", "dimmer", "cover", "temperature", "sensor", ...`

What device an object is: its expose() type, else the one of its Grenton type (TypeMap).

**Returns:** string|nil "switch", "light", "dimmer", "cover", "temperature", "sensor", ...

### `Panel.press(obj)`

One press on a device: a cover opens (closes when open), anything else switches.

### `Menu:add(label, obj, opts)`

A row for a device, by what it is (Panel.kind): a switch or light switches, a dimmer edits its brightness, a cover opens its page, a sensor's value opens its chart (a binary sensor's its history). No label: the name from expose().

- `label` (string) — |nil Row label
- `obj` (table) — |string Object or registry path; missing: no row
- `opts` (table) — |nil { kind, format, chart = false, history = false, readonly = true } readonly: the state only, nothing switches (expose(..., { readonly = true }) sets it)

### `Menu:gate(obj, opts)`

A gate (or a door, a window): open or closed, OK shows when it changed.

- `obj` (table) — |string A binary input or its path; missing: no row
- `opts` (table) — |nil { open = 1 } the value that means open (a Grenton input wired to "closed" gives 0 when open)

### `Menu:thermostat(label, obj, opts)`

A Grenton thermostat: the temperature at its sensor; OK opens its page with the target. + and - write the set point by hand, so only in manual mode (in holiday or auto mode the thermostat follows its own value or the schedule, and the page only shows).

- `label` (string) — Row label and page title
- `obj` (table) — |string A RemoteThermostat or its path; missing: no row
- `opts` (table) — |nil { readonly = true (the page shows, nothing changes), step = 0.5, min, max (what + and - can reach), format = "%.1f" }

### `Menu:cover(label, obj)`

A cover: its position (^ or v while it moves); OK opens its page.

### `Panel.cover(name, obj)`

A cover on its own page: up opens, down closes, OK stops; position and movement follow.

- `name` (string) — Title
- `obj` (table) — |string Cover (open, close, stop, getPosition) or its path

### `Panel.area(area, opts)`

A menu of the devices expose() put in an area, each with its row (Menu:add), named as in Home Assistant and HomeKit; filled each time it opens, so devices a plugin exposes later show up. Rows added by hand come after the devices. Lights, dimmers and covers first, then temperature and humidity; switches (pumps, gates, door openers) and sensors only when asked for in kinds. Like homekit and mqtt, expose(obj, type, { panel = false }) keeps an object off the panels and panel = true puts it on whatever its kind (e.g. the intercom).

- `area` (string) — |table Area name, or several (one room under two names)
- `opts` (table) — |nil { title, kinds = { "light", "dimmer", "cover", "temperature", "humidity" }, skip = { path } }

### `Panel.floor(floor, opts)`

A menu of the areas on a floor (expose(..., { area = "Salon", floor = "Parter" })), each a Panel.area of that floor only (an area name may be on two floors); areas with nothing for the panel are left out. Filled each time it opens.

- `floor` (string) — Floor name
- `opts` (table) — |nil { title, order = { area, ... } (first, in this order; the rest by name), titles = { [area] = title }, kinds, skip }

### `Panel.confirm(text, fn, heading)`

Asks before running fn(panel): OK runs it and closes, back closes.

### `Panel.toggle(obj, name)`

One on/off object on its own page; OK switches.

### `Panel.value(name, src, format)`

One value on its own page.

### `Panel.chart(name, src, opts) → table|nil The page; nil when src has no history (so a menu row gets no OK)`

Hourly bars of a value's history: up and down pick an hour, its time and value show on the right. Each bar is the time-weighted mean of that hour; the last is the current one.

- `name` (string) — Title
- `src` (table) — |function An object with history (obj:history(n)) or a function returning changes newest first ({ value, atMs })
- `opts` (table) — { hours = 12, format = "%.1f" }

**Returns:** table|nil The page; nil when src has no history (so a menu row gets no OK)

### `Panel.thermostat(o)`

Current and set temperature; +/- change the set point, written 1 s after the last press. Without set (or while canSet() is false) the page only shows them.

- `o` (table) — { name, current = obj|fn, get = fn, set = fn|nil, canSet = fn|nil, step = 0.5, min, max, format = "%.1f" }

### `Panel.history(name, src, opts) → table|nil The page; nil when src has no history`

The last changes of an object, newest first, as a list: when and what.

- `name` (string) — Title
- `src` (table) — |function Object with :history(n), or a function returning { {value, atMs}, ... }
- `opts` (table) — |nil { count = 10, format = "%s" | fn(value) | { [value] = text } }

**Returns:** table|nil The page; nil when src has no history

### `Panel.corners(opts)`

A page where each corner is one button, e.g. home with the room's lights; no back. A corner with a device does what its row would (a light or dimmer switches, a cover opens or closes), with a function calls fn(panel); a corner with only a label shows it and leaves its LED off; a path not in the registry keeps the label only. clock draws the time in the middle (refreshed every minute), draw anything else there.

- `opts` (table) — { tl = { "Swiatlo", obj|path|fn }, tr, bl, br, clock = true, draw = fn(screen, panel), every, watch }

### `Panel.idle(rows)`

The idle screen: time, date and a few values; any button opens home.

- `rows` (table) — { { "Salon", obj|fn, "%.1f" }, ... }

### `Panel.cleaning(seconds)`

Locks the panel for cleaning: a countdown, inputs ignored, buzzer and LEDs off.

---

## objects.RemotePanel

### `RemotePanel:addButton(index, button)`

Attaches a PANEL_BUTTON of the same module (the OM import does this).

- `index` (number) — Button index on the module (0-15; 0-3 are page 1)
- `button` (RemotePanelButton)

### `RemotePanel:getButton(index) → RemotePanelButton|nil`

Gets an attached button.

- `index` (number) — Button index on the module

**Returns:** RemotePanelButton|nil

### `RemotePanel:displayOn()`

Switches the display on.

### `RemotePanel:beep(freq, ms, volume)`

Beeps.

- `freq` (number) — Frequency 30-5700 Hz (default 2000)
- `ms` (number) — Duration 1-2000 ms (default 100)
- `volume` (number) — Volume 0-16 (default 8)

### `RemotePanel:setPage(nr)`

Shows one of Grenton's built-in pages (1-4).

### `RemotePanel.click(name, input)`

Entry point for the CLU: every panel event in Object Manager calls click("<panel name>", "<input>"). Never raises into the CLU's request.

- `name` (string) — Panel object name or id
- `input` (string) — Input (btn1..btn4, btn1:long, swipe:up, proximity, wake, ...)

---

## core.Camera

### `Camera.register(id, opts)`

Register a camera: its snapshot for dashboards (Camera.snapshotUrl), and its RTSP streams for the apps at home. Video never goes through vCLU or the cloud: the apps play a stream from the camera itself, on the LAN only.

- `id` (string) — Unique camera ID (used in URL): [a-z0-9_-], up to 32 characters
- `opts` (table) — {url = snapshot URL, auth = "digest"|"basic"|nil, username, password, streams = {name = RTSP URL without credentials} (names [a-z0-9_], up to 16 characters; the apps offer main, sub, third first, the rest by name), streamUsername, streamPassword (the streams' credentials, default username and password: they reach the phones that play them, so give the camera a view-only user)}

```lua
Camera.register("gate", {url = "http://192.168.0.203/ISAPI/Streaming/channels/102/picture", auth = "digest", username = "view", password = "secret", streams = {main = "rtsp://192.168.0.203:554/Streaming/channels/101", sub = "rtsp://192.168.0.203:554/Streaming/channels/102"}})
```

### `Camera.snapshotUrl(id) → string URL path for image widget`

Get the snapshot URL for a registered camera.

- `id` (string) — Camera ID

**Returns:** string URL path for image widget

---

## GPIO_DOUT

### `GPIO_DOUT:new(name, pin, opts) → GPIO_DOUT instance`

Create a new GPIO_DOUT object

- `name` (string) — Global name (e.g., "RELAY1")
- `pin` (number) — BCM pin number
- `opts` (table) — Optional: {activeLow = bool}

**Returns:** GPIO_DOUT instance

---

## GPIO_DIN

### `GPIO_DIN:new(name, pin, pull) → GPIO_DIN instance`

Create a new GPIO_DIN object

- `name` (string) — Global name (e.g., "BTN1")
- `pin` (number) — BCM pin number
- `pull` (string) — "up", "down", or "off" (default: "up")

**Returns:** GPIO_DIN instance

---

## integrations.mqtt.MqttClient

### `MQTT:new(id)`

Create new MQTT instance (an id already in use destroys the old instance, with a warning).

### `MQTT:getId()`

Get instance ID.

### `MQTT:setUrl(url) → self for chaining`

Set broker URL

- `url` (string) — Broker URL (e.g., "tcp://192.168.1.100" or "ssl://broker.example.com")

**Returns:** self for chaining

### `MQTT:setHost(host) → self for chaining`

Set broker host (alias for setUrl with tcp:// prefix)

- `host` (string) — Broker host (e.g., "192.168.1.100" or "broker.example.com")

**Returns:** self for chaining

### `MQTT:setPort(port) → self for chaining`

Set broker port

- `port` (number) — Broker port (default 1883, or 8883 for SSL)

**Returns:** self for chaining

### `MQTT:setClientId(clientId) → self for chaining`

Set client ID

- `clientId` (string) — Unique client identifier

**Returns:** self for chaining

### `MQTT:setCredentials(username, password) → self for chaining`

Set authentication credentials

- `username` (string) — Username
- `password` (string) — Password

**Returns:** self for chaining

### `MQTT:setTopicPrefix(prefix) → self for chaining`

Set topic prefix for all publish/subscribe operations

- `prefix` (string) — Prefix (e.g., "grenton", "home/grenton")

**Returns:** self for chaining

### `MQTT:setQoS(qos) → self for chaining`

Set default QoS level

- `qos` (number) — QoS level (0, 1, or 2)

**Returns:** self for chaining

### `MQTT:setKeepAlive(seconds) → self for chaining`

Set keep alive interval

- `seconds` (number) — Keep alive interval in seconds

**Returns:** self for chaining

### `MQTT:setAutoReconnect(enabled, intervalMs) → self for chaining`

Enable/disable auto reconnect

- `enabled` (boolean) — Auto reconnect flag
- `intervalMs` (number) — Reconnect interval in milliseconds (optional)

**Returns:** self for chaining

### `MQTT:isConnected() → boolean True if connected`

Get connection status (synced with Go backend)

**Returns:** boolean True if connected

### `MQTT:getUrl() → string Full broker URL`

Get broker URL (full with port)

**Returns:** string Full broker URL

### `MQTT:getTopicPrefix() → string Topic prefix`

Get topic prefix

**Returns:** string Topic prefix

### `MQTT:connect() → boolean Success`

Connect to broker

**Returns:** boolean Success

### `MQTT:disconnect(removeInstance) → boolean Success`

Disconnect from broker

- `removeInstance` (boolean) — Remove from instance registry (default: true)

**Returns:** boolean Success

### `MQTT:destroy() → boolean Success`

Destroy client: unsubscribe on the broker, disconnect, drop subscriptions, handlers and the registry entry

**Returns:** boolean Success

### `MQTT:publish(topic, payload, qos, retain) → boolean Success`

Publish message to topic

- `topic` (string) — Topic (prefix will be added if set)
- `payload` (string) — |table Message payload (table will be JSON encoded)
- `qos` (number) — QoS level (optional, uses default)
- `retain` (boolean) — Retain flag (optional, uses default)

**Returns:** boolean Success

### `MQTT:subscribe(topic, callback) → boolean Success`

Subscribe to topic

- `topic` (string) — Topic pattern (prefix will be added if set)
- `callback` (function) — Callback function(topic, payload, qos, retain)

**Returns:** boolean Success

### `MQTT:unsubscribe(topic) → boolean Success`

Unsubscribe from topic

- `topic` (string) — Topic pattern

**Returns:** boolean Success

### `MQTT:onConnect(callback) → self for chaining`

Register OnConnect handler

- `callback` (function) — Callback function()

**Returns:** self for chaining

### `MQTT:onDisconnect(callback) → self for chaining`

Register OnDisconnect handler

- `callback` (function) — Callback function()

**Returns:** self for chaining

### `MQTT:onMessage(callback) → self for chaining`

Register OnMessage handler (global, for all subscriptions)

- `callback` (function) — Callback function(topic, payload, qos, retain)

**Returns:** self for chaining

### `MQTT:onError(callback) → self for chaining`

Register OnError handler

- `callback` (function) — Callback function(error)

**Returns:** self for chaining

### `MQTT:loadDiscoveryMessages(messages) → self`

Load discovery messages prepared elsewhere (each {topic, payload, retain})

- `messages` (table) — Array of {topic, payload, retain} from Go

**Returns:** self

### `MQTT:addDiscoveryMessage(topic, payload) → self`

Add single discovery message

- `topic` (string) — Full topic (e.g., "homeassistant/switch/.../config")
- `payload` (string) — |table JSON payload

**Returns:** self

### `MQTT:configureDiscovery(config) → self`

Configure discovery settings

- `config` (table) — {autoPublish}

**Returns:** self

### `MQTT:publishAllDiscovery() → number Number of messages published`

Publish all loaded discovery messages

**Returns:** number Number of messages published

### `MQTT:removeAllDiscovery() → number Number of messages published`

Remove all discovery (publish empty payloads)

**Returns:** number Number of messages published

### `MQTT:publishState(topic, state) → boolean Success`

Publish state update for object

- `topic` (string) — State topic (from discovery message)
- `state` (any) — State value

**Returns:** boolean Success

---

## MatterDevices

### `MatterSwitch:switchOn()`

Switches on (shown at once; the device confirms).

### `MatterSwitch:switchOff()`

Switches off.

### `MatterSwitch:setValue(v)`

1 on, anything else off.

### `MatterSwitch:toggle()`

Toggles.

### `MatterDimmer:setValue(v)`

Brightness 0..1; 0 switches off.

### `MatterDimmer:setBrightness(percent)`

Brightness in percent.

### `MatterDimmer:switchOn()`

Switches on at the device's last brightness.

### `MatterDimmer:switchOff()`

Switches off.

### `MatterDimmer:toggle()`

Toggles.

### `MatterDimmer:setHueSaturation(hue, saturation)`

Colour as hue (0..360) and saturation (0..1); a light without colour refuses it.

### `MatterDimmer:setColorTemperature(kelvin)`

White colour temperature in kelvin; a light without colour refuses it.

---

## PluginAPI

### `Plugin:dashboard(id) → table DashboardBuilder (in a module: the access chain)`

A dashboard of the plugin's own: the builder of Dashboard.new (name, icon, auth, poll, section, widgets, build). Its id is <shortId>_<id> ("-" as "_"), at /d/<that id>; auth is "session" unless set. Widgets reaching the house by name (area, floor, room, covers, calendar, schedule, chart, bars) are not available, nor scene: :widget(name, id, label, options, opts) places the plugin's own plugin:widget (by its name; no object options, no "user" actions, no opts.actions; plugin:has("dashboard:widget")). Removed when the plugin stops. In a module, Plugin.getPlugin(id):dashboard(id) is the same chain for who opens a dashboard the plugin declares in plugin.json "dashboards": name, icon, auth ("session", "pin", "public", "off": not served, not listed), pin, remote and roles, as on Dashboard.new; each call applies at once (no :build()), a new chain replaces the last, a Lua reload clears it. The widgets stay the plugin's; a plugin never sets this for itself or another plugin.

- `id` (string) — Lower-case letters, digits and _ (in a module: the id in plugin.json "dashboards")

**Returns:** table DashboardBuilder (in a module: the access chain)

```lua
Plugin.getPlugin("@vclu/zakupy"):dashboard("lista"):name("Zakupy"):auth("public"):remote({ pin = false }):roles("domownicy")
```

### `Plugin:widget(name, spec) → string The type's full name, "<plugin id>.<name>"`

A dashboard widget the user places on a dashboard of theirs: section:widget("<shortId>.<name>", id, label, options, opts). The core checks the options at the user's line; draw(s, o, given) builds the scene once per definition (Draw's builder, docs/scene-contract.md), values(o) gives its variables on every poll, actions[name](o, value) runs on a tap or a drag after the dashboard's checks, and strings translates the scene's Polish strings. In o a "value" option is its value of the moment (nil before a home object's first report: given.name is true for every option the user gave, so draw keeps the part it needs) and an "object" option a home object read-only: the plugin changes only its own objects; an action marked "user" is one the user maps in opts.actions to act on the house. The plugin places it on its own dashboard too: plugin:dashboard(id) ... :widget(name, ...). Removed when the plugin stops.

- `name` (string) — Lower-case letters, digits and _; the type is "<shortId>.<name>"
- `spec` (table) — { options = { name = { type = "number"|"numbers"|"string"|"color"|"bool"|"list"|"value"|"object", required, default, count } }, draw = function(s, o, given), values = function(o), actions = { name = function(o, value) | "user" }, strings = { en = { ["Polish"] = "English" } } }

**Returns:** string The type's full name, "<plugin id>.<name>"

```lua
plugin:widget("aquarium", { options = { temp = { type = "value" } }, draw = function(s, o) s:size(400, 240); s:text{ x = 200, y = 120, text = Draw.bind("temp", { format = "%.1f °C" }) } end, values = function(o) return { temp = o.temp } end })
```

### `Plugin:notify(opts) → string|nil The notification's id; nil and why when no channel took it`

A notification (permission notify). Its sender is the plugin ("plugin:<id>"): where it goes is the user's route for it on the Powiadomienia page, a push to the admins by default; the plugin names no channel or person. The user may mute it. Limited to 2 a minute and 10 an hour. plugin.json declares "requires": {"vclu": ">=1.17.0"}: an older vclu refuses the permission.

- `opts` (table) — { title, body, priority = "normal"|"high", tag (a newer one with it replaces the older in the app), open (a dashboard of plugin.json "dashboards") }

**Returns:** string|nil The notification's id; nil and why when no channel took it

```lua
plugin:notify({ title = "Zmywarka", body = "Skończyła", tag = "dishwasher" })
```

### `Plugin:notifyChannel(name, spec) → string The channel's id`

A channel notifications can go through (permission notifyChannel), id "<plugin id>:<name>": the user routes senders to it on the Powiadomienia page. Where it delivers (a chat id, an address) is the plugin's own config: one recipient more is one channel more. send(msg) gets only what is routed to it, msg = { id, title, body, priority, tag, link, from } (link: the dashboard's path, "/d/<id>", or nil, also for a LAN-only one; from: the sender's id), and returns true when delivered, or false and why; an error or anything but true (nil too) is tried once more. At most 4 channels a plugin. plugin.json declares "requires": {"vclu": ">=1.17.0"}: an older vclu refuses the permission.

- `name` (string) — Lower-case letters, digits and _
- `spec` (table) — { label = "Telegram: rodzina", send = function(msg) end }

**Returns:** string The channel's id

```lua
plugin:notifyChannel("rodzina", { label = "Telegram: rodzina", send = function(msg) local ok, err = sendMessage(config.chat, msg.title .. "\n" .. (msg.body or "")); return ok == true, err end })
```

---

## Wire

### `Wire.value(path) → function A read for a widget`

An object's value (feature 0, or the object's value feature: a GATE MODBUS object's): from the registry for an object on the Sync list, else asked.

- `path` (string) — "CLU221000002.DOU0001", or "CLU221000002" for the CLU's own

**Returns:** function A read for a widget

### `Wire.feature(path, index) → function A read for a widget`

A feature of an object (or of the CLU) by its number, asked in the background.

- `path` (string) — "CLU221000002.DIN0001", or "CLU221000002"
- `index` (number) — Feature number

**Returns:** function A read for a widget

### `Wire.variable(clu, name) → function A read for a widget`

A user feature of the CLU (a variable defined in Object Manager), asked in the background.

- `clu` (string) — "CLU221000002"
- `name` (string) — The user feature, e.g. "setpoint"

**Returns:** function A read for a widget

### `Wire.isOn(read) → function A read of true, false or nil`

A read as on or off: 0, "", "0" and false are off; nothing and -1 are unknown (nil).

- `read` (function) — A read (Wire.value, ...)

**Returns:** function A read of true, false or nil

### `Wire.text(read, onText, offText) → function A read of the text`

A read shown as one of two texts, as myGrenton's indications.

- `read` (function) — A read
- `onText` (string) — Shown when on
- `offText` (string) — Shown when off

**Returns:** function A read of the text

### `Wire.percent(read) → function A read of the value times 100; what is no number passes as it is`

A read of 0-1 shown as 0-100: a dimmer's or an LED's level, which myGrenton shows in %.

- `read` (function) — A read (Wire.value, ...)

**Returns:** function A read of the value times 100; what is no number passes as it is

### `Wire.fromPercent(action) → function The action for a 0-100 slider`

An action that takes 0-100 and sends 0-1: Wire.percent's other half, for a slider.

- `action` (function) — An action with Wire.INPUT (Wire.set(..., Wire.INPUT))

**Returns:** function The action for a 0-100 slider

### `Wire.set(path, index, value) → function An action for a widget`

Sets a feature of an object: obj:set(index, value).

- `path` (string) — "CLU221000002.DOU0001"
- `index` (number) — Feature number
- `value` (any) — A number, a string, or Wire.INPUT for what the user enters

**Returns:** function An action for a widget

### `Wire.execute(path, index, value) → function An action for a widget`

Runs a method of an object: obj:execute(index[, value]).

- `path` (string) — "CLU221000002.DOU0001"
- `index` (number) — Method number
- `value` (any) — Optional: a number, a string, or Wire.INPUT

**Returns:** function An action for a widget

### `Wire.script(clu, name) → function An action for a widget`

Runs a script of the CLU with the given arguments.

- `clu` (string) — "CLU221000002"
- `name` (string) — The script

**Returns:** function An action for a widget

### `Wire.setVariable(clu, name, value) → function An action for a widget`

Sets a user feature of the CLU (a variable defined in Object Manager), without waiting for the answer; the widget shows the new value until the CLU is asked again.

- `clu` (string) — "CLU221000002"
- `name` (string) — The user feature, e.g. "setpoint"
- `value` (any) — A number, a string, a boolean, or Wire.INPUT for what the user enters

**Returns:** function An action for a widget

### `Wire.onOff(onAction, offAction) → function The toggle's action`

A toggle's action from the actions for on and for off (either may be nil: switching that way then fails).

- `onAction` (function) — |nil Run to switch on
- `offAction` (function) — |nil Run to switch off

**Returns:** function The toggle's action

### `Wire.load(module) → boolean Whether it loaded`

Loads a dashboard page on its own: one that fails is logged and listed in Wire.errors, and the others still load.

- `module` (string) — The page's module, e.g. "dashboards/imported/page_1700000000001"

**Returns:** boolean Whether it loaded

---

## core.Bind

### `bind(a, b, opts) → function Call it to remove the binding; a Lua reload removes every binding`

Keeps two objects in step. A change of a is written to b, and with two ways a change of b to a; a change bind wrote does not come back. nil is never written.

- `a` (table) — An object with onChange and a value (switch, dimmer, cover, sensor, plugin control)
- `b` (table) — The other object
- `opts` (table) — Optional: {oneWay = true: only a to b; initial = a|b|false: whose value is copied at start (default a); map = function(v) a to b, unmap = function(v) b to a; revert = true: a write to b that fails, that b answers with another value, or after which b reports nothing within Bind.REVERT_SECONDS, sets a back to b's value with a log line; a function(why, value) instead of true is called in place of the line}

**Returns:** function Call it to remove the binding; a Lua reload removes every binding

```lua
bind(lamp, zigbee, { map = function(v) return v * 100 end, unmap = function(v) return v / 100 end })
```

---

## core.Cloud

### `Cloud.notify(opts, body) → string|nil The notification's id; nil and the reason when not sent`

Sends a notification through Notify as the sender "general": a push to the members' phones unless its route says otherwise (to narrows the push). opts: title (required), body, priority ("normal" or "high"), to ("all", "admins" or a list of cloud ids), tag (a newer one with the same tag replaces it), open (a dashboard id; left out of the push for one with :remote({lan = true})), actions (up to 3 buttons { label, run = function(who) ... end, roles = { "admin" } (who may press it; "admin" includes the owner), id }; run returns the text shown, or false and why), expires (seconds the buttons work, default 3600). A title over 200 bytes or a body over 2000 is cut, with a warning in the log. Cloud.notify(title, body) is the short form.

- `opts` (table) — |string The options, or the title
- `body` (string) — |nil The body, with a title

**Returns:** string|nil The notification's id; nil and the reason when not sent

### `Cloud.channel(opts) → table An object with :send(e)`

A channel for Calendar:notify and other code that takes an object with :send(e): each event becomes a notification with the event's title.

- `opts` (table) — |nil Options of Cloud.notify for every event (to, priority, open)

**Returns:** table An object with :send(e)

### `Cloud.presence() → table List of { user = "cloud:<id>", name, home (boolean), since (unix seconds of the last change) }`

Everyone who shares their presence with this home, sorted by name.

**Returns:** table List of { user = "cloud:<id>", name, home (boolean), since (unix seconds of the last change) }

### `Cloud.isHome(who) → boolean|nil true or false, nil when they do not share their presence`

Whether someone is at home, by their name or cloud id.

- `who` (string) — A name as in the cloud ("Anna") or "cloud:<id>"

**Returns:** boolean|nil true or false, nil when they do not share their presence

### `Cloud.disable() → boolean|nil true, or nil and an error (e.g. not paired)`

Switches the connection to the cloud off, keeping the pairing: access from away (dashboards, devices and voice through the cloud) and notifications stop until Cloud.enable() or the switch on the cloud page. The app on the home's network keeps working (up to a week without the cloud); to end that too, unpair. It is saved and survives a restart; the cloud shows the home as switched off and sends no offline alert.

**Returns:** boolean|nil true, or nil and an error (e.g. not paired)

### `Cloud.enable() → boolean|nil true, or nil and an error (e.g. not paired)`

Switches the connection to the cloud on again, with the same pairing.

**Returns:** boolean|nil true, or nil and an error (e.g. not paired)

### `Cloud.enabled() → boolean`

Whether vCLU is paired with the cloud and the connection is switched on.

**Returns:** boolean

### `Cloud.anyoneHome() → boolean`

Whether anyone who shares their presence is at home (false when nobody shares it).

**Returns:** boolean

### `Cloud.onPresence(fn) → function Call it to stop`

Calls fn(e) when someone comes home or leaves: e = { user, name, home, since, anyone } (anyone: whether anyone is at home after this change). Runs as that person (origin "remote").

- `fn` (function) — The handler

**Returns:** function Call it to stop

---

## core.Matter

### `Matter.bridge() → Bridge`

The bridge (there is one).

**Returns:** Bridge

### `Bridge:name(n) → Bridge self`

Turns the bridge on with this name (shown in the ecosystems, at most 32 bytes) once the load is complete; nothing when it was switched off on the Matter page or is not paired yet. Removing the call does not turn the bridge off: that is the Matter page's switch.

- `n` (string)

**Returns:** Bridge self

### `Bridge:status() → table The state, with sessions, commands, failures and lastCommand`

The bridge's state: enabled, running, name, port, devices, fabrics, windowOpen, error, keptOff (code asks for the bridge, the Matter page keeps it off), sessions (the ecosystems' secure sessions), commands and failures (from the ecosystems since vclu started; failures are refused, failed or timed out) and lastCommand (unix seconds, nil before the first).

**Returns:** table The state, with sessions, commands, failures and lastCommand

### `Matter.device(id) → table|nil`

A device paired on the Matter devices page (vclu as the controller): its first function (the plug, the light) for "gniazdko_salon", another of its functions for "gniazdko_salon.power". The object is the registry's matter.<id>: switchOn/switchOff/toggle/getValue/onChange like any switch, dimmer or sensor. nil when there is no such device.

- `id` (string) — the device's id, shown on the Matter devices page

**Returns:** table|nil

```lua
Matter.device("gniazdko_salon"):switchOn()
```

### `Bridge:fabrics() → table`

The paired ecosystems: { index, name, vendorId, added } each.

**Returns:** table

---

## core.Notifications

### `Notifications.on(fn) → function Call it to stop`

Calls fn(n) for each notification of the panel's bell: n = { id, kind ("state"|"event"), source ("update"|"plugin"|"module"|"login"|"lock"), level ("info"|"warning"|"error"), key, msg, params, title, body, detail, count, first, last (RFC 3339), link, resolved }. msg (e.g. "notify.login.failed") and params (e.g. params.ip) are stable, for code; title and body are English made from them, detail is raw text (a module's error) or nil.

- `fn` (function) — The handler

**Returns:** function Call it to stop

---

## core.Notify

### `Notify.channel(name, spec) → string The channel's id (its name)`

A channel notifications can go through: send(msg) gets msg = { id, title, body, priority, tag, link, from } and returns true when delivered, or false and why; an error, false or anything but true (nil too) is tried once more. Routes name it by its name.

- `name` (string) — Lower-case letters, digits and _ (at most 32), not "push"
- `spec` (table) — { label = "ntfy: Jan", send = function(msg) ... return true end }

**Returns:** string The channel's id (its name)

```lua
Notify.channel("ntfy_jan", { label = "ntfy: Jan", send = function(msg) return HTTP:new():post("https://ntfy.sh/dom-jan", msg.title).status == 200 end })
```

### `Notify.route(sender, list)`

Where a sender's notifications go unless the Powiadomienia page says otherwise: a list of channel ids; { id, high = true } takes high priority only. Again replaces it.

- `sender` (string) — "general", a module's :from() id, "plugin:<id>", "calendar:<id>" or "system:maxOn"
- `list` (table) — Channel ids: "push", "push:admins", a module's channel, "<plugin id>:<name>"

```lua
Notify.route("alarm", { "push", "@vclu/telegram:rodzina", { "ntfy_jan", high = true } })
```

### `Notify.new(title) → table The builder`

A notification to build: :body(text), :priority("high"), :tag(t), :open(dashboardId), :actions{...}, :from(id), then :send(). A title over 200 bytes or a body over 2000 is cut, with a warning in the log.

- `title` (string) — The title

**Returns:** table The builder

### `Builder:body(text)`

The text under the title; over 2000 bytes it is cut. @api public

### `Builder:priority(p)`

"normal" (default) or "high": a route's channels marked high get high only; high sounds at once in the app. @api public

### `Builder:tag(t)`

A newer notification with the same tag replaces the older (in the app). @api public

### `Builder:from(id)`

Who speaks ("alarm", "pralka"): its route, mute and counters; without it "general". @api public

### `Builder:open(dashboardId)`

The dashboard a tap opens (its id, as Cloud.notify's open); other channels get it as msg.link, a LAN-only one (:remote({lan = true})) neither. @api public

### `Builder:actions(list)`

Up to 3 buttons in the app (push only), as Cloud.notify's actions: { label, run = function(who) ... end, roles = { "admin" }, id }. @api public

### `Builder:send()`

Sends it. @return string|nil The id; nil and why when no channel took it @api public

### `Notify.send(title, body)`

Notify.new(title):body(body):send(), sender "general"; a title over 200 bytes or a body over 2000 is cut. @return string|nil The id; nil and why @api public

---

## grenton.CLU_REMOTE

### `CLU_REMOTE:get(name) → any Number, string or boolean; nil when not set, or nil and an error when the CLU did not answer`

Reads a user feature (a variable defined in Object Manager) from the CLU. Blocks until the CLU answers, like execute.

- `name` (string) — Feature name, e.g. "temp_zadana"

**Returns:** any Number, string or boolean; nil when not set, or nil and an error when the CLU did not answer

### `CLU_REMOTE:getAsync(name, done)`

Reads a user feature without blocking: done(value, err) is called when the CLU answers, with the value as get returns it.

- `name` (string) — Feature name, e.g. "temp_zadana"
- `done` (function) — Called with the value, or nil and an error

### `CLU_REMOTE:set(name, value) → boolean true when the CLU answered, or nil and an error`

Sets a user feature on the CLU. Blocks until the CLU answers, like execute.

- `name` (string) — Feature name, e.g. "temp_zadana"
- `value` (any) — Number, string, boolean or nil

**Returns:** boolean true when the CLU answered, or nil and an error

### `CLU_REMOTE:bind(name, obj, opts) → function Call it to remove the binding`

Keeps a user feature equal to an object's value (bind one way, object to feature). Writes it when the value changes, without waiting for the CLU, and again whenever the CLU reports another value (a restart, a configuration from OM, a script that wrote it). The feature is the one picked on the Grenton page, or added for this Lua state; Sync must be on for the CLU's reports, and a feature added after the start is subscribed 3 s later. A type changed on the Grenton page moves the binding to the new object. nil is not written, nor a virtual object's default (no initial, nothing saved, never set): the CLU's value seeds it; with map it is not seeded, and nothing is written until it is set.

- `name` (string) — Feature name, e.g. "ha_temp_balkon"
- `obj` (table) — Object with onChange and a value (Remote*, Virtual*, a plugin sensor)
- `opts` (table) — Optional: {script = "HaZmiana": an OM script run after a write caused by a change; type = "number"|"string"|"boolean" for a feature not on the Grenton page (default: the type of the object's value, else number); map = function(v) as in bind}

**Returns:** function Call it to remove the binding

```lua
CLU221000290:bind("ha_pralka", pralka, { script = "HaZmiana" })
```

### `CLU_REMOTE:firmware() → string|nil Firmware version`

The firmware the CLU reported for get(17), e.g. "04.08.05" or "05.15.12-2607". Asked when its objects are subscribed; nil until the CLU answered.

**Returns:** string|nil Firmware version

---

## lib.cct

### `M.mix(warm, cold, opts) → table {getKelvin, setKelvin, getBrightness, setBrightness (0-100), isOn, switchOn, switchOff}`

A warm and a cold dimmer as the functions of section:colorTemp.

- `warm` (table) — The warm white channel (getValue/setValue 0..1)
- `cold` (table) — The cold white channel (getValue/setValue 0..1)
- `opts` (table) — Optional: {warm=2700, cold=6500} the kelvin of each channel alone

**Returns:** table {getKelvin, setKelvin, getBrightness, setBrightness (0-100), isOn, switchOn, switchOff}

---

## lib.tasmota

### `M.switch(topic, opts) → VirtualSwitch`

A relay as a VirtualSwitch (1 on, 0 off).

- `topic` (string) — The device's Topic, e.g. "tasmota_75088A"
- `opts` (table) — Optional: relay (1 = POWER, 2 = POWER2...), name (object name)

**Returns:** VirtualSwitch

### `M.dimmer(topic, opts) → VirtualDimmer`

A dimmer (Tasmota Dimmer 0..100) as a VirtualDimmer (0..1; 0 = off).

- `topic` (string) — The device's Topic
- `opts` (table) — Optional: name (object name)

**Returns:** VirtualDimmer

### `M.sensor(topic, path, opts) → VirtualNumber`

A sensor value as a VirtualNumber, from tele/<topic>/SENSOR and the answer to Status 10.

- `topic` (string) — The device's Topic
- `path` (string) — Field in the SENSOR JSON, e.g. "ENERGY.Power" or "DS18B20.Temperature"
- `opts` (table) — Optional: unit, name (object name)

**Returns:** VirtualNumber

### `M.online(topic) → boolean`

Whether the device is online (its LWT is Online).

- `topic` (string) — The device's Topic

**Returns:** boolean

### `M.devices() → table list of { topic, name, device, relays, lights, ip, mac }`

Tasmota devices seen on MQTT discovery (tasmota/discovery/<mac>/config), sorted by topic. Nothing is created from them; add a device with a line in a module.

**Returns:** table list of { topic, name, device, relays, lights, ip, mac }

---

## objects.RemoteEventScheduler

### `RemoteEventScheduler.checkRule(rule) → string|nil, string|nil The rule as it is sent (days sorted, each once), or nil and why it is refused`

Checks a rule before it is sent: "minute hour * * days", minutes 0-59, hours 0-23, days * or a comma list of 0-6; day of month and month are always *.

- `rule` (string) — The rule

**Returns:** string|nil, string|nil The rule as it is sent (days sorted, each once), or nil and why it is refused

```lua
local rule, why = RemoteEventScheduler.checkRule("30 6 * * 1,2,3,4,5")
```

### `RemoteEventScheduler.parseRules(text) → table|nil`

Reads the CLU's rule list {{id, state, "rule"}, ...} into a list sorted by id. An entry is { id, enabled, rule, minute, hour, days } (days nil: every day; minute, hour and days nil when the rule does not read as one). Empty for an empty list or N\A, nil for no text or text that is not a rule list.

- `text` (string) — RuleList as the CLU gives it

**Returns:** table|nil

### `RemoteEventScheduler:refresh() → RemoteEventScheduler self`

Reads the rules, the next rule and the state from the CLU again, in the background. A read already on its way is followed by one more.

**Returns:** RemoteEventScheduler self

### `RemoteEventScheduler:getRules() → table|nil`

The rules as last read, sorted by id: { id, enabled, rule, minute, hour, days } each, days nil for every day. nil until the first read, which this starts.

**Returns:** table|nil

### `RemoteEventScheduler:getNextRule() → table|nil`

The rule that fires next, as an entry of getRules(); nil when none or not read yet.

**Returns:** table|nil

### `RemoteEventScheduler:getCurrentRule() → table|nil`

The rule that has just fired (the CLU keeps it for a minute), as an entry of getRules(); nil when none (N\A) or not read yet. Read with the list, so up to REFRESH_SECONDS late.

**Returns:** table|nil

### `RemoteEventScheduler:getState() → number|nil`

The scheduler's state: 1 running, 0 stopped, nil until read.

**Returns:** number|nil

### `RemoteEventScheduler:isRunning() → boolean|nil`

Whether the scheduler runs its rules (nil until read).

**Returns:** boolean|nil

### `RemoteEventScheduler:readonly() → RemoteEventScheduler self`

Makes the scheduler read-only: its rules are shown, every change is refused.

**Returns:** RemoteEventScheduler self

### `RemoteEventScheduler:isReadOnly() → boolean`

Whether changes are refused (readonly()).

**Returns:** boolean

### `RemoteEventScheduler:addRule(rule) → boolean|nil, string|nil true when sent (the list is read again), or nil and why it is refused (nothing sent)`

Adds a rule (AddRule). The rule is checked first (checkRule); a full list is refused.

- `rule` (string) — "minute hour * * days", e.g. "30 6 * * 1,2,3,4,5"

**Returns:** boolean|nil, string|nil true when sent (the list is read again), or nil and why it is refused (nothing sent)

```lua
_:get("CLU212345678.SCH0001"):addRule("30 6 * * 1,2,3,4,5")
```

### `RemoteEventScheduler:deleteRule(id) → boolean|nil, string|nil As addRule`

Deletes the rule with this id (DeleteRule).

- `id` (number) — Rule id, 1-16

**Returns:** boolean|nil, string|nil As addRule

### `RemoteEventScheduler:enableRule(id) → boolean|nil, string|nil As addRule`

Switches the rule with this id on (EnableRule).

- `id` (number) — Rule id, 1-16

**Returns:** boolean|nil, string|nil As addRule

### `RemoteEventScheduler:disableRule(id) → boolean|nil, string|nil As addRule`

Switches the rule with this id off (DisableRule); it stays on the list.

- `id` (number) — Rule id, 1-16

**Returns:** boolean|nil, string|nil As addRule

### `RemoteEventScheduler:start() → boolean|nil, string|nil As addRule`

Starts the scheduler: its enabled rules fire again (Start).

**Returns:** boolean|nil, string|nil As addRule

### `RemoteEventScheduler:stop() → boolean|nil, string|nil As addRule`

Stops the scheduler: no rule fires until start (Stop).

**Returns:** boolean|nil, string|nil As addRule

---

## objects.RemoteFeature

### `RemoteFeature:getValue() → number|string|boolean|nil`

The value last reported by the CLU (or written by setValue); nil before the first report.

**Returns:** number|string|boolean|nil

### `RemoteFeature:setValue(value)`

Writes the feature on the CLU (setVar, without waiting for the answer); the value is kept at once and the CLU's report confirms it.

- `value` (number) — |string|boolean A value of the feature's type

---

## objects.RemoteGateAlarm

### `RemoteGateAlarm.disarmAllowed() → boolean`

Whether the configuration allows disarming a GATE Alarm's zones and sections (grenton.gateAlarm.allowDisarm in .vclu.json, default false).

**Returns:** boolean

### `RemoteGateAlarm:getValue() → number|nil`

The value the GATE reported (feature 0).

**Returns:** number|nil

### `RemoteGateSatelZone:armZone()`

Arms the partition (execute 0 ArmZone); the GATE reports the state.

### `RemoteGateSatelZone:disarmZone()`

Disarms the partition (execute 1 DisarmZone). Refused unless grenton.gateAlarm.allowDisarm is true in .vclu.json.

### `RemoteGateSatelZone:isArmed() → boolean|nil`

Whether the partition is armed (nil while the GATE has not reported it).

**Returns:** boolean|nil

### `RemoteGateSatelZone:onArm(callback)`

Registers a callback for when the partition is armed.

### `RemoteGateSatelZone:onDisarm(callback)`

Registers a callback for when the partition is disarmed.

### `RemoteGateSatelInput:onSwitchOn(callback)`

Registers a callback for when the input is violated.

### `RemoteGateSatelInput:onSwitchOff(callback)`

Registers a callback for when the input is back to normal.

### `RemoteGateSatelOutput:switchOn()`

Switches the output on (execute 0); the GATE reports the state.

### `RemoteGateSatelOutput:switchOff()`

Switches the output off (execute 1).

### `RemoteGateSatelOutput:toggle()`

Switches the output off when it is on, else on.

### `RemoteGateSatelOutput:setValue(value)`

1 (or true) switches on, anything else off.

- `value` (number) — 0 or 1

### `RemoteGateSatelOutput:onSwitchOn(callback)`

Registers a callback for when the output switches on.

### `RemoteGateSatelOutput:onSwitchOff(callback)`

Registers a callback for when the output switches off.

### `RemoteGateSatel:isConnected() → boolean|nil`

Whether the GATE is connected to the panel (nil while not reported).

**Returns:** boolean|nil

### `RemoteGateSatel:onConnected(callback)`

Registers a callback for when the GATE connects to the panel.

### `RemoteGateSatel:onDisconnected(callback)`

Registers a callback for when the GATE loses the panel.

### `RemoteGateJablotronSection:arm()`

Arms the section (execute 0).

### `RemoteGateJablotronSection:armPartially()`

Arms the section partially (execute 1).

### `RemoteGateJablotronSection:disarm()`

Disarms the section (execute 2). Refused unless grenton.gateAlarm.allowDisarm is true in .vclu.json.

### `RemoteGateJablotronSection:onArm(callback)`

Registers a callback for when the section is armed.

### `RemoteGateJablotronSection:onDisarm(callback)`

Registers a callback for when the section is disarmed.

---

## objects.RemoteGateModbus

### `RemoteGateModbus:getValue() → number|nil`

The value the GATE reported.

**Returns:** number|nil

### `RemoteGateModbusBinarySensor:onSwitchOn(callback)`

Registers a callback for when the value turns on.

### `RemoteGateModbusBinarySensor:onSwitchOff(callback)`

Registers a callback for when the value turns off.

### `RemoteGateModbusSwitch:switchOn()`

Writes 1; the GATE reports the value.

### `RemoteGateModbusSwitch:switchOff()`

Writes 0.

### `RemoteGateModbusSwitch:toggle()`

Switches off when on, else on.

### `RemoteGateModbusSwitch:setValue(value)`

1, true, "1" or "on" switches on; 0, false, "0" or "off" off; anything else is an error.

- `value` (any) — The state

### `RemoteGateModbusNumber:setValue(value)`

Writes the value to the register; the GATE reports it back.

- `value` (number) — The value (scaled as the object's Divisor in Object Manager)

---

## objects.RemoteScheduler

### `RemoteScheduler.decode(text, max) → table|nil, string|nil The plan, or nil and why it does not read`

Reads Data into a plan: days[0..6] (0 Sunday) of 96 codes, and the scale (div or mul by k). A plan without the scale takes it from max as Object Manager does (k = 8100 / max).

- `text` (string) — Data as the CLU gives it
- `max` (number) — |nil The scheduler's Max, for a plan without the scale

**Returns:** table|nil, string|nil The plan, or nil and why it does not read

### `RemoteScheduler.encode(plan) → string`

Writes a plan as Data, with the scale it was read with.

- `plan` (table) — As decode gives it

**Returns:** string

### `RemoteScheduler:label(value, text) → RemoteScheduler self`

Names a value of the plan on the tile: label(0, "off"):label(1, "on"). The name is shown and chosen instead of the number; it is written to the CLU as the number.

- `value` (number) — A value of the plan
- `text` (string) — Its name

**Returns:** RemoteScheduler self

```lua
_:get("CLU212345678.SCH0001"):label(0, "off"):label(1, "on")
```

### `RemoteScheduler:week() → table`

The plan as the week tile has it: { format = 1, version, week = { mo = { {from, to, value}, ... }, ..., su }, values, default, step = 15, running, omitted }; values are text (names given by label), omitted the Min or Max the plan's scale cannot write exactly. Raises before the first read and for a plan that does not read.

**Returns:** table

### `RemoteScheduler:nextChange() → table|nil`

The next change of the plan from now: { value (text), at (timestamp) }, nil when the plan is the same all week or not read.

**Returns:** table|nil

### `RemoteScheduler:refresh() → RemoteScheduler self`

Reads the plan, Min, Max, the state and the value from the CLU again, in the background. A read already on its way is followed by one more.

**Returns:** RemoteScheduler self

### `RemoteScheduler:getValue() → number|nil`

The value now (feature 2), nil until read.

**Returns:** number|nil

### `RemoteScheduler:getMin() → number|nil`

Min (feature 3), nil until read.

**Returns:** number|nil

### `RemoteScheduler:getMax() → number|nil`

Max (feature 4), nil until read.

**Returns:** number|nil

### `RemoteScheduler:getData() → string|nil`

Data as last read, nil until read.

**Returns:** string|nil

### `RemoteScheduler:isRunning() → boolean|nil`

Whether the plan runs (State 1), nil until read.

**Returns:** boolean|nil

### `RemoteScheduler:readonly() → RemoteScheduler self`

Makes the scheduler read-only: its plan is shown, every change is refused.

**Returns:** RemoteScheduler self

### `RemoteScheduler:isReadOnly() → boolean`

Whether changes are refused (readonly()).

**Returns:** boolean

### `RemoteScheduler:setWeek(week, opts) → number the version the edit was made on`

Saves a week from the tile on the CLU (Data, feature 0): setWeek({ mo = { { from = "06:00", to = "08:00", value = "21" } }, ... }, { version = n }). Times in steps of 15 minutes, values from week().values; all 7 days, a stretch left out is the default. Unchanged slots keep their codes. The plan is written in the background, only when the CLU still has the plan of that version, and read again; raises when refused (nothing is sent).

**Returns:** number the version the edit was made on

### `RemoteScheduler:start() → boolean|nil, string|nil true when sent (read again), or nil and why it is refused (nothing sent)`

Starts the scheduler: the plan sets the value again (Start).

**Returns:** boolean|nil, string|nil true when sent (read again), or nil and why it is refused (nothing sent)

### `RemoteScheduler:stop() → boolean|nil, string|nil As start`

Stops the scheduler: the value stays until start (Stop).

**Returns:** boolean|nil, string|nil As start

---

