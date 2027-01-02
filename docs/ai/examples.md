# vCLU Code Examples — Cookbook

Code patterns for the AI agent. One pattern per category.

## Scena (scene)

Manual trigger, exposed as a scene. The user runs it from the dashboard, HomeKit, MQTT or MCP.

```lua
--- Scena: Tryb Film
local function movieMode()
    _registry:get("custom:living_main"):set(0, 20)
    _registry:get("custom:living_cover"):set(0, 0)
end

local scene = { execute = function(self) movieMode() end }
expose(scene, "scene", {
    name = "Film", path = "scene:movie", area = "Salon", group = "Sceny",
}):description("Light 20%, close the blinds. Undo: scene:normal")
```

## Automatyzacja (event-driven)

Reaction to an event (motion sensor, state change). A light on motion is a `VirtualPresence`,
not a hand-made `setTimeout`: a new motion counts the time again, so the light does not go off
while someone moves.

```lua
--- Automation: kitchen motion sensor -> counter light on, off 5 min after the last motion
local kitchen = VirtualPresence:new("kuchnia", { trigger = { "s:kitchen_motion" }, hold = 300 })
kitchen:onSwitchOn(function() _registry:get("custom:kitchen_counter"):set(0, 80) end)
kitchen:onSwitchOff(function() _registry:get("custom:kitchen_counter"):set(0, 0) end)
```

Any other change: `StateBus:getShared():on("state_changed", function(data) ... end)`, one event
per change with the fields `path`, `old` and `value`.

## Harmonogram (schedule)

A fixed time or a time window: use `Calendar`, not a `setInterval` that polls the clock.
It plans from the wall clock in the `datetime` zone (DST included), waits until NTP has set
the clock, and does not fire moments skipped by a clock jump.

```lua
--- Schedule: the office light at 17:00 on workdays (public holidays excluded)
-- File: modules/kalendarz/init.lua (require("kalendarz") in modules/init.lua)
local dom = Calendar.new('dom'):holidays('pl')
    :event('biuro', { every = 'workday', time = '17:00' })
    :build()
dom:on('start', 'biuro', function() _registry:get("custom:office_light"):set(0, 1) end)
return dom
```

## Calendar: events and schedules of values

One calendar per house, built in one module; other modules take it with `Calendar.get('dom')` (or
`require('kalendarz')`) and add `:on()` handlers. Building the same id again replaces the calendar,
and the handlers of the earlier one stop. Rules: `every` = `'day'`, `'workday'`,
`'weekend'`, `'holiday'`, a weekday (`'mo'`..`'su'`) or a list of them, `'month'` (with `day = 10`,
`day = -1` the last, or `on = 'first mo'` / `'last fr'` / `'last workday'`), `'year'` (with
`date = 'MM-DD'`, or `month = 10, on = 'last su'`); `dates = { 'YYYY-MM-DD', ... }` for a schedule published as a list of days (waste collection); `weeks`/`months`/`years = n` every n-th (needs `from`); `from`, `to`, `times`
bound the series; a one-off has `date = 'YYYY-MM-DD'` or a range `'a..b'` (all day). No `time`
means all day. With `:location(lat, lon)` a time can be the sun: `time = 'sunset-30m'`, `'sunrise+15m'`,
`'dawn'`/`'dusk'` (civil twilight, better for lights than sunset), a window `hours = { 'sunset', 'sunrise' }`
(ends the next morning), and the hours the sun stands on a facade: `sun = { azimuth = { 135, 225 }, elevation = 15 }`
(degrees from north, 180 south; the lowest elevation or `{ low, high }`). `dom:sun(date)` gives sunrise, sunset, dawn,
dusk; `dom:sunPosition()` the azimuth and elevation now. Use these instead of the sun-position plugin's events.

"Is it dark now" is `dom:isNight()` (and `dom:isDay()`), not a day/night schedule or a
`datetime.between('21:00', '06:00')`. The day lasts from sunrise to sunset; `:daylight()` moves its
bounds with the same times as events. Without `:location()` the fallback hours decide (default
06:00-20:00). A polar day or night is day or night all day; offsets that leave no day make it night.

```lua
-- File: modules/kalendarz/init.lua
local dom = Calendar.new('dom'):location(52.14, 20.72)
    :daylight({ from = 'sunrise+30m', to = 'dusk', fallback = { from = '06:30', to = '21:00' } })
    :build()

-- File: modules/korytarz/init.lua: the hall light on motion, only in the dark
local czujnik = _registry:get("custom:hall_pir")
czujnik:onChange(function(v)
    if v == 1 and Calendar.get('dom'):isNight() then
        _registry:get("custom:hall_light"):set(0, 1)
    end
end)
```

```lua
-- shade the south rooms while the sun is on that side and high enough to heat them
:schedule('rolety-poludnie', { values = { 'otwarte', 'zaslon' }, default = 'otwarte',
    { every = 'day', sun = { azimuth = { 135, 225 }, elevation = 15 }, value = 'zaslon' } })
```

`except` drops dates or ranges, `moves = { ['2026-11-10'] = '2026-11-12' }` moves one.

```lua
-- File: modules/kalendarz/init.lua, the whole calendar in one place
local dom = Calendar.new('dom'):name('Dom'):holidays('pl'):location(52.23, 21.01)
    :event('ogrod', { every = 'day', time = 'sunset-30m' })              -- garden lights before dark
    :notify(function(e) Logger:getShared():info('%s', e.text) end)   -- or an object with :send(e), or true: through Notify
    :event('bio', { title = 'Bio', icon = 'trash', every = 'tu', weeks = 2, from = '2026-10-27',
        time = '06:30', remind = '-12h' })
    :event('szkola', { title = 'Szkoła', every = 'workday', time = '08:00', duration = '6h',
        tags = { 'dzieci' }, catchup = true, except = { '2026-12-22..2027-01-06' } })
    :event('rolety', { every = 'day', time = '21:00', jitter = '15m' })   -- presence simulation
    :schedule('taryfa', { default = 'droga', title = 'Taryfa',            -- last window wins
        values = { 'droga', 'tania' },                                     -- a value not listed is a build() error
        colors = { tania = 'success', droga = 'danger' },                  -- dashboard bars and tiles
        { every = 'workday', hours = '13:00-15:00', value = 'tania' },
        { every = 'day', hours = '22:00-06:00', value = 'tania' },
        { every = 'weekend', value = 'tania' } })
    :build()

dom:on('start', 'szkola', function(e) end)   -- e: id, title, at, ends, date, tags, catchup
dom:on('end', 'szkola', function(e) end)
dom:on('reminder', function(e) end)          -- e.offset = '-12h', e.text
dom:on('change', 'taryfa', function(v, old) end)   -- old == nil: the first value after start

dom:value('taryfa'); dom:isActive('szkola'); dom:next('bio'); dom:today(); dom:upcoming(7)
dom:isNight()              -- true from sunset to sunrise (:daylight() moves them); isDay(ts) at a moment
dom:nextChange('taryfa')   -- { value = 'droga', at = ts } within 8 days; same-value windows are not a change
dom:color('taryfa')        -- colour of the value now
dom:segments('taryfa', '2026-10-20')       -- one day: { {from, to, value, color}, ... }; or (id, from, to)
dom:between('2026-11-01', '2026-11-30')    -- occurrences in a range (dates or timestamps), each with date..last
dom:day('2026-11-11')                      -- { date, weekday, workday, holiday, holidayName, namedays, starts, ends }
dom:add({ title = 'Goście', date = '2026-11-14..2026-11-16' })   -- saved, survives a restart
dom:skip('bio', '2026-11-10'); dom:pause('2026-12-24..2027-01-02', { tags = { 'dzieci' } })
```

- `catchup = true`: after a start or a clock jump during an occurrence, `start` fires with `e.catchup`.
- `skip`, `pause` or `remove` of an occurrence going on fires its `end` at once (`e.cancelled`), so what its start switched on goes off. At one moment `end` fires before `start`: a light handed from one event to the next stays on.
- `build()` refuses what would otherwise pass silently: a schedule without `default`, a schedule of text without `values` (the error lists the values to copy) or a window value or `default` not in it, `colors` for a value the schedule does not have, `remind` without a sign (`'-12h'` before, `'+1h'` after), `every = 'workday'`/`'holiday'` without `:holidays('pl')`, `except`/`moves` on a day that is not one of the series, `duration` without `time`, `on('change', <event>)`. The widget refuses unknown options and schedules or tags its calendar does not have.
- `day = 31` skips months without a 31st; the last day of every month is `day = -1`.
- Until the clock is trusted `value()`/`isActive()`/`isDay()`/`isNight()` return nil; `:clock({ wait = false })` skips the wait.
- Test with `vclu_draft_test` and `advance`: the virtual clock drives the calendar.
- `vclu_calendar` reads the house's calendars as they run: a day (`date = 'tomorrow'`) or up to 62 days, with holidays, events in local time and each schedule's value now and next change. Read it before changing a calendar module.

### A schedule people change from a dashboard or the app

The module gives the shape (values, default, exceptions); people change the weekly hours on the
page, through vclu cloud too. The code that reacts with `value()` and `on('change')` stays as it is.

```lua
-- File: modules/kalendarz/init.lua
local dom = Calendar.new('dom'):holidays('pl')
    :schedule('komfort', { title = 'Ogrzewanie', values = { 'eco', 'komfort' }, default = 'eco',
        colors = { komfort = 'warning' },
        -- weekly windows first: every = weekdays, 'day' or 'weekend', hours, value
        { every = { 'mo', 'tu', 'we', 'th', 'fr' }, hours = '06:00-08:00', value = 'komfort' },
        { every = 'weekend', hours = '08:00-22:00', value = 'komfort' },
        -- then the fixed ones, which the page shows but does not change
        { every = 'holiday', hours = '08:00-22:00', value = 'komfort' } })
        :editable():roles('rodzice')   -- without roles: everyone the dashboard lets act
    :build()

-- who changed what, as a push to the phones
dom:on('edit', 'komfort', function(e)
    Cloud.notify({ title = 'Ogrzewanie', body = 'Harmonogram zmieniony' .. (e.by and ' (' .. e.by .. ')' or '') })
end)

-- File: modules/dashboards/dom.lua
Dashboard.new('dom'):remote()
    :section('Ogrzewanie', 'thermometer-half')
    :schedule('ogrz', 'Ogrzewanie', Calendar.get('dom'), 'komfort')
    :build()
```

- A week saved from a dashboard wins over the module's weekly windows: `vclu_calendar` marks such a schedule `edited: { by, at }`. Changing the hours in the module's code does nothing then; read the week with `Calendar.get('dom'):week('komfort')` and change it with `setWeek`/`resetWeek` (ask the user first: a person set it).
- Events a person added from a dashboard keep who added them (shown on the calendar widget) and are removed a year after they end; the module's own `cal:add` events are not.
- `every = 'workday'` is refused in an editable schedule (a week has no holidays): use the weekdays and a fixed `{ every = 'holiday', ... }` window after them.
- With `roles`, a person through the cloud edits with one of those home roles (the owner and admins always); in the house without a token only on a dashboard with `:auth('pin')` or `'session'`; a device API client never.
- `dom:week('komfort')`, `dom:setWeek('komfort', week, { version = n })` and `dom:resetWeek('komfort')` do the same from code; a week saved by someone survives a restart until reset.
- `edit` fires for events too (`add`, `update`, `remove`, `skip`, `unskip`, `pause`, `resume`), with `e.origin` and `e.actor` of who did it, and `e.by` for a message: the person's name as the calendar widget shows it, `'panel'` for the web panel, the dashboard's name for a PIN page, `nil` for a module's own change and for a person whose name vclu does not know.

The calendar's own events the same way: `Calendar.new('dom'):editable():roles('rodzice')`, right
after `new()`, lets those people add their own events on the calendar widget (day view), change and
remove them, and skip or bring back a day of any event; the module's events stay its own.
`dom:update(id, opts)` changes a user event from code.

For voice through vclu cloud add `:remote()` (with `editable()` and `roles()`, right after `new()`):
every member of the home may ask what is in the calendar on a day (the roles of the dashboards
showing it do not apply), and those the roles allow may add
an event ("dodaj spotkanie z Kowalskim jutro o 15"), after confirming it. Voice reads every event
whatever tags a widget filters, and one it adds has no tags, so show it on a widget without tags:

```lua
local rodzina = Calendar.new('rodzina'):editable():roles('rodzice'):remote():name('Rodzina'):build()
```

## Expose z pluginu

Wrapping a plugin object. The plugin loads after the modules, so use setTimeout.

```lua
--- Expose a plugin object (delayed, because the plugin loads after the modules)
EventBus:getShared():setTimeout(function()
    local plugin = Plugin.getPlugin("@vclu/my-plugin")
    if not plugin then
        Logger:getShared():warn("[EXPOSE] Plugin not loaded")
        return
    end
    expose(plugin:get("sensor1"), "temperature", {
        name = "Czujnik temp", path = "plugin:sensor1",
        area = "Kotlownia",
    })
end, 5000)
```

## Who opens a plugin's dashboard

A plugin builds its dashboards (declared in its plugin.json `"dashboards"`, see `vclu_runtime_schema`
plugins[].dashboards) behind login; who else opens them is set in a module, with the same chain as
`Dashboard.new` (name, icon, auth, pin, remote, roles; no widgets, no `:build()`). The plugin wizard's
Dashboards step writes this to `modules/plugins/<ns>__<id>.lua`; by hand it is the same code.

```lua
local zakupy = Plugin.getPlugin("@vclu/zakupy")
if zakupy then
    -- the kitchen tablet without login, the vclu app for two roles, with a PIN there
    zakupy:dashboard("lista")
        :name("Zakupy")
        :auth("public")
        :pin("4321")
        :remote({ pin = true })
        :roles("domownicy", "gosia")
end
-- :auth("off"): not served (404) and not listed; without :roles() every member sees it in the app
```

## Devices in the cloud app and in automations

What the app reaches and what automations may use can be set in code instead of the Access page
(the page then shows a LUA badge and cannot change it). Without `:automations()` the page's
Automations column decides, hidden until opened there.

```lua
expose(_:get("CLU1.DOU0001"), "light", { id = "biuro_led", name = "LED", area = "Biuro" })
    :remote():roles("domownicy")   -- the app: only the "domownicy" role
    :automations()                 -- automations may react to it and switch it
expose(_:get("CLU1.DIN0001"), "motion", { id = "biuro_ruch", name = "Ruch", area = "Biuro" })
    :automations({ readonly = true }) -- only a trigger
expose(_:get("CLU1.LED0001"), "light", { id = "biuro_tasma", name = "Taśma LED", area = "Biuro" })
    :remote():automations(false)     -- in the app, never in an automation
```

An automation written in the app gets no more than its author: a device behind `:roles()` only
for those roles, a device with a PIN or a confirmation only as a trigger.

To check the result, the Access page's "What each person sees" shows, for a role or everyone,
the devices and dashboards a member gets, the ones left out with a reason code
(`not_exposed`, `hidden_access_page`, `kept_home`, `roles`, `pin_missing`), name warnings
(`name_id_only`, `name_duplicate`, `no_area`) and why automations from the app do not reach a
device (`automations_hidden`, `automations_module`, `automations_app_off`). A fix marked LUA is
made in the module, at the file and line shown. Give each remote device a name people say and
an area, e.g. `expose(_:get("CLU212345678.DOU0001"), "light", { id = "salon_lampa", name = "Lampa", area = "Salon" })`.

## Plugin actions in the cloud app

A plugin's actions (`plugin.json` "actions") reach the cloud app only when the user's module grants
them, as `:remote()` does for a device. A plugin cannot grant its own.

```lua
local zakupy = Plugin.getPlugin("@vclu/zakupy")
zakupy:action("*"):remote()                      -- every action plugin.json declares
zakupy:action("clear_all"):remote(false)         -- but this one stays home
zakupy:action("add", "list"):remote():roles("domownicy")
zakupy:action("clear_all"):remote():pin("0420")  -- 4-8 digits, as text when it starts with 0
```

A named action wins over `"*"` whatever the order of the lines. `"*"` covers only actions declared
in `plugin.json`: one a new version adds waits for the user's permission in the update window.
There is no `"-name"` form: `:action("-clear_all")` is an error pointing to `:remote(false)`.
`"confirm": true` from `plugin.json` holds in the app too; vclu checks the grant, roles, PIN,
params and confirmation of every call.

## A plugin reaching a service on this machine

A plugin's HTTP and WebSocket reach a service running next to vclu (matter-server on
`127.0.0.1:5580`) only on a port its `plugin.json` lists in `lan.ports`; the user allows `lan`
when installing. Without the list a WebSocket to this machine is refused, and vclu's own ports
(panel, API, MCP, the MQTT broker) are refused even when listed.

```json
"permissions": { "lan": { "ports": [5580], "why": "matter-server on this machine" } }
```

```lua
local ws = plugin:websocket("ws://127.0.0.1:5580/ws")
ws:onOpen(function() ws:send('{"message_id":"1","command":"start_listening"}') end)
ws:onClose(function(code, reason) plugin:log("warn", "matter-server: " .. reason) end)
```

The same holds for the machine's LAN address, `::1` and a name resolving to the machine.

## Noisy sensor: reporting threshold

A 1-Wire thermometer jumps 22.1 <-> 22.2. `filter` passes to history,
HA/MQTT and `onChange` only changes of at least `delta` from the last
reported value; `heartbeat` (s) reports a smaller change if that much time
has passed since the last report. `getValue()` returns the raw reading.

```lua
expose(_:get("CLU220000592.ONE3544"), "temperature", {
    name = "Temperatura", area = "Pokój gościnny",
    filter = { delta = 0.2, heartbeat = 600 },
})
```

Sensors from the Object Manager import that no module exposes get a filter
from `exposeRegistry()`: temperature `{ delta = 0.2, heartbeat = 600 }`,
humidity `{ delta = 1, heartbeat = 600 }`, light `{ delta = 5, heartbeat = 600 }`,
a module's supply voltage (`POW…`, a `voltage` in V) `{ delta = 0.5, heartbeat = 600 }`;
an analog input (`ANA…`, also a `voltage`) has none, so its `onChange` sees every change.
A sensor exposed by hand has only the filter you write. To change the filter
(or the name, area) of one imported sensor, set it in a module (it runs before
`exposeRegistry()`; later it changes the exposed object at once):

```lua
ExposedObjects:defaults("CLU220000592.PAN9127", { filter = { delta = 20, heartbeat = 900 } })
ExposedObjects:defaults("CLU220000592.PAN9128", { filter = false })  -- every change
```

## Object without history

Computed or technical values you do not want in history. Events
still go to HA, MQTT and `watch`; `lastChange()` returns nil.

```lua
expose(debugCounter, "number", { name = "Licznik debug", readonly = true, history = false })
```

## Notifications: senders, channels, routes

A sender says what (`Notify.send`, `:from('alarm')`), a channel knows where, a route joins them.
Never name a channel or a person in the sender's code: change the route instead. With no route a
sender sends a push to every member in the app (a plugin's to the admins). A route set on the
Powiadomienia page wins over the one in code.

```lua
-- modules/powiadomienia.lua: the channels and the routes of the house, in one place
local http = HTTP:new('ntfy')

-- a channel knows its recipient: one recipient more is one channel more
Notify.channel('ntfy_jan', {
    label = 'ntfy: Jan',
    send = function(msg)                 -- msg = { id, title, body, priority, tag, link, from }
        local r = http:post('https://ntfy.sh/dom-jan', msg.title .. '\n' .. (msg.body or ''))
        if r.status ~= 200 then return false, 'ntfy answered ' .. tostring(r.status) end   -- tried once more after 10 s
        return true
    end,
})

-- '@vclu/telegram:rodzina' is a plugin's channel ("<plugin id>:<name>"); { ..., high = true }: high priority only
Notify.route('alarm', { 'push', '@vclu/telegram:rodzina', { 'ntfy_jan', high = true } })
Notify.route('system:maxOn', { 'push:admins', 'ntfy_jan' })      -- vclu's own sender
Notify.route('calendar:smieci', { '@vclu/telegram:rodzina' })       -- reminders of Calendar.new('smieci'):notify(true)

-- modules/alarm.lua: the sender says only what happened
_:get('CLU212345678.DIN0001'):onChange(function(v)
    if v == 1 then
        Notify.new('Ruch w salonie'):from('alarm'):priority('high'):open('alarm'):send()
    end
end)
Notify.send('Pralka', 'Skończyła')       -- the sender 'general'
```

A channel's `send` returns `true` when it delivered; `nil` (no `return`) counts as a failure and is
tried once more, as `false`. A title over 200 bytes or a body over 2000 is cut (a warning in the
log), `Cloud.notify`'s too; a plugin's longer one is an error. A calendar with `:notify(true)` is on
the Powiadomienia page under its `:name()` from the start.

`vclu_draft_test` sends nothing: each notification is a `notify` entry in `blocked_calls` with
the channels it would go to (by the code's route or the default). `vclu_runtime_schema` has the
live channels, senders and routes in effect under `notify`.

## Output switched off after a set time: maxOn

A pump, valve, heater or contactor that must not run for long: `:maxOn(seconds)` on its expose
handle, instead of an auto-off written in a module. It counts every way the output goes on: a
dashboard, Home Assistant, HomeKit, MCP, module code, an OM script, a wall button.

```lua
CLU212345678.DOU0001:expose({ name = "Pompa cyrkulacyjna" }):maxOn(1800)  -- off 30 min after it went on
expose(heater, "switch", { id = "grzalka" }):maxOn(3600)
```

What happens when:

| Event | What maxOn does |
|---|---|
| The output goes on again while on | Nothing: the deadline stays where the first ON put it. Within a run the window is timed on a clock that NTP does not move. |
| It is switched on with a button on the CLU | Seen through the subscription: `:maxOn` subscribes the object, also with Sync off on the Grenton page (only the guarded outputs then). |
| vCLU restarts | The start is kept (wall clock). Once the CLU sends the first value (no report within 10 s: the output is read once): still on and within the limit, it goes on to the old deadline; past it, off at once; on with no start kept, a new window. A start the clock cannot vouch for (set before the clock was right, or the clock went back) opens a new window. No value for a minute while a window is open: an error and a notification. |
| vCLU reloads (promote, edit) | Nothing is switched off, unlike `VirtualThermostat`: a running pump would stop on every promote. The new state goes on with the kept start. |
| The off does not happen (CLU offline) | The output is checked 5 s after the off (a Grenton output is read back). Still on or no answer: tried again after 10 s, 20 s, 40 s ... up to every 5 min, until it is off; from the second failure on, an error in the log and one notification (Notify, sender `system:maxOn`, high priority: the device's name and area, "Pompa (Kotłownia) nie wyłącza się po 30 min. vclu próbuje dalej."), however many retries, and one more once it is off. Someone switching it on meanwhile (not the CLU's own report) opens a new window. |
| Many outputs on one CLU reach the limit together | Their offs and read-backs go out one by one, `batchDelay` (Grenton page, 30-100 ms) apart: a CLU drops a burst of packets. Other CLUs and virtual objects are not held up. |
| vCLU is down at the deadline | Nothing switches it off until vCLU is back; then it goes off at once. The CLU itself does not end it. |

`:maxOn(false)` takes it off; `unexpose()` too. A hidden object (`hidden = true`) is guarded too,
by its registry path or its id. A start kept for an output no module guards any more is dropped
a minute after the modules load (not after a load with a failed module), so a `:maxOn` added back
later starts a new window.

## Meter readings: power, energy, voltage, current

A meter (Modbus, Tasmota, an inverter) exposed as `power`, `energy`, `voltage` or `current` is a
read-only Home Assistant sensor with `device_class` and `state_class`, so it shows in the Energy
dashboard and keeps long-term statistics. The unit is `unit`, else the object's
(`VirtualNumber`'s), else W, kWh, V, A; Home Assistant's own are allowed: W, kW; kWh, Wh, MWh;
V, mV, kV; A, mA (another raises). The value is published as it is, never converted. HomeKit
has no accessory for them, as for `number`. They take no commands.

An `energy` value is the meter's running total, never a sum the module counts itself: a total
that drops looks like a meter reset to Home Assistant. A virtual object without `initial` is
not published until its first value, so a restart does not send 0. A meter that counts both
ways takes `state_class = "total"`; `device_class` and `state_class` given to `expose()` win
over the type's.

```lua
expose(meter_power, "power", { name = "Moc", path = "licznik:moc", area = "Kotłownia" })
expose(meter_total, "energy", { name = "Pobór", path = "licznik:energia", unit = "kWh" })
expose(meter_volt, "voltage", { name = "Napięcie L1", path = "licznik:napiecie" })
-- a meter that counts both ways: an option still wins
expose(net, "energy", { name = "Bilans", path = "licznik:bilans", state_class = "total" })
```

## Button presses: click

A wall button's single, double and long presses, for automations in Home Assistant (an `event`
entity) and Apple Home (a programmable switch). `button` is something else: a button to press
from Home Assistant. A click has no state and takes no commands; it leaves no history entry.

The source is any object that fires `OnClick` (single), `OnDoubleClick` (double) or
`OnLongPress` (long). `VirtualClick:new(name)` makes one, `:click(kind)` reports a press
(`"single"` by default). `kinds` lists the presses the button has (Home Assistant's
`event_types`, the presses Apple Home offers); without it a Grenton input has single and long,
anything else all three.

```lua
-- a button from MQTT (e.g. Zigbee2MQTT's action)
local btn = VirtualClick:new("przycisk_salon")
expose(btn, "click", { name = "Przycisk salon", path = "salon:przycisk", area = "Salon" })
MQTT:subscribe("zigbee2mqtt/przycisk_salon/action", function(topic, action)
    local kinds = { single = "single", double = "double", hold = "long" }
    if kinds[action] then btn:click(kinds[action]) end
end)

-- a doorbell: one kind, shown in HA as a doorbell
local bell = VirtualClick:new("dzwonek")
expose(bell, "click", { name = "Dzwonek", kinds = { "single" }, device_class = "doorbell" })

-- a Grenton input: in Object Manager its OnClick and OnLongPress call a script on vCLU with
-- _:event("CLU220000592.DIN0001.OnClick") and _:event("CLU220000592.DIN0001.OnLongPress")
expose(_:get("CLU220000592.DIN0001"), "click", { name = "Włącznik hol" })
```

## Expose with metadata

Full metadata for the AI agent: area, group, tags, description.

```lua
expose(pump, "switch", {
    name = "Pompa cyrkulacyjna",
    path = "hw:pump_circ",
    area = "Kotlownia",
    group = "Ogrzewanie",
}):tags({"critical", "dependsOn:hw:boiler", "noAutoOff"})
  :description("Domestic hot water. 3x a day for 5 min. Do not turn on when the boiler is OFF.")
```

## Read a value for a message

`_:value(path)` gives the value, or nil when the object is gone or has no reading yet, so a
status message never fails on a stale path. Turn 0/1 into words with a table.

```lua
local GATE = { [0] = "open", [1] = "closed" }

local function status()
    return "Gate: " .. (GATE[_:value("CLU220000592.DIN0095")] or "no reading")
end
```

## Walk the exposed objects

What `expose()` describes once (type, name, area, tags) can be read back instead of keeping a
second list. `ExposedObjects:list()` is the live map path -> handle: read it, never change it.

```lua
local function temperatures()
    local out = {}
    for path, h in pairs(ExposedObjects:list()) do
        if h.type == "temperature" then
            out[path] = { name = h.options.name, area = h.options.area, value = h:getValue() }
        end
    end
    return out
end
```

## MQTT Tasmota

A Tasmota device is one line with `lib/tasmota`; the topic is the device's Topic (Tasmota:
Configuration → MQTT). The library keeps the state from the device (`stat/<topic>/POWER`,
`RESULT`, `tele/<topic>/STATE`), sends commands, never sends a state from the device back, and
asks for the state on start and when the device comes back online. `expose` stays in the module.
A sensor is read-only (expose it with `readonly = true`). The device keeps Tasmota's default
Full Topic (`%prefix%/%topic%/`). The library subscribes `stat/<topic>/+` and `tele/<topic>/+`; MQTT keeps one callback per
pattern, so do not subscribe those patterns in the module (a single topic such as
`tele/<topic>/SENSOR` is fine).

So far only a Sonoff Basic (one relay, Tasmota 13.3.0) is used with vCLU, and the tests replay
its messages. Relays 2 and up, the dimmer and sensors follow Tasmota's documented messages but no
such device has been tried; colour lights, shutters and button events are not supported.

```lua
--- modules/tasmota/init.lua
local tasmota = require("lib/tasmota")

local lamp = tasmota.switch("tasmota_75088A")                    -- { relay = 2 } for POWER2
expose(lamp, "light", { path = "tasmota.biurko", name = "Lampka biurko", area = "Biuro" })

local plug = tasmota.sensor("tasmota_gniazdko", "ENERGY.Power", { unit = "W" })
expose(plug, "power", { path = "tasmota.gniazdko_moc", name = "Gniazdko moc", area = "Biuro" })

-- tasmota.dimmer(topic) for a dimmer, tasmota.online(topic) from LWT,
-- tasmota.devices() lists what Tasmota's own discovery announced (nothing is created from it)
```

For any other MQTT device, `MQTT` is the default client, set up in the web UI (Integrations →
MQTT → Client); a client for another broker is `MQTT:new()` with `:setHost(...)`, `:connect()`.
Subscribe callback: `function(topic, payload, qos, retain)`. In `vclu_draft_test`, the step
`{"mqtt": "stat/tasmota_75088A/POWER", "payload": "ON"}` delivers a message to the module.

### Two objects in step (bind)

`bind(a, b)` keeps two objects equal: a relay over Wi-Fi and a virtual DOUT that Object Manager sees, a Zigbee lamp and a `VirtualDimmer`, a plugin sensor and a `VirtualSensor`. One call instead of two `onChange` callbacks; it does not loop.

```lua
bind(dout, relay)                                         -- both ways, dout's value first
bind(sensor, virtualSensor, { oneWay = true })            -- sensor -> virtualSensor only
bind(lamp, zigbee, {                                      -- 0..1 dimmer, 0..100 device
    map = function(v) return v * 100 end,
    unmap = function(v) return v / 100 end,
})
bind(cover, shutter, { initial = shutter,                 -- the device's position at start,
    map = function(v) return 100 - v end,                 -- and its 0 = open
    unmap = function(v) return 100 - v end })
local unbind = bind(a, b)  -- unbind() stops it; a reload removes every binding
```

- Any object with `onChange` and a value: `getValue`/`setValue`, a cover's `getPosition`/`setPosition`, a plugin control's `get`/`set`, a virtual object's `updateState`. Both ways each side must be writable; `oneWay` needs only `b` writable.
- `true`/`false` go as 1/0 to a side that holds a number; `nil` is never written. A device's report of what bind wrote (also rounded: 33 for 33.3) is not copied back; any other value is a change, at once for a switch or a text. A cover or dimmer reporting positions on the way is followed once its reports stop for `Bind.SETTLE_MS` (2 s): stopped half-way, its position is copied to the other side. Binding the same pair again replaces the binding.
- A Grenton object has no value until its first report; bind copies it once it has one.
- Not in plugins: a plugin's sandbox does not change objects outside it.

A CLU user feature follows an object with `CLU<serial>:bind` (Home Assistant, Satel, Modbus values for OM scripts and myGrenton):

```lua
CLU221000290:bind("ha_temp_balkon", balkon)                       -- a number feature
CLU221000290:bind("ha_pralka", pralka, { script = "HaZmiana" })   -- OM script after each change
CLU221000290:bind("ha_stan", alarm, { type = "string", map = function(v)
    if v == 1 then return "on" end
    return "off"
end })
```

- Written when the value changes, without waiting for the CLU; written again (without the script) whenever the CLU reports another value: after a restart or a configuration sent from OM. Sync must be on (Grenton page) for the CLU's reports; a feature bound after the start (from a timer) is subscribed 3 s later. Anything else writing the feature on the CLU is written over. A type changed on the Grenton page moves the binding to the new object (a warning in the log).
- The feature is the one ticked on the Grenton page (with its type), or one bind adds while the module runs (`type`: `"number"`, `"string"` or `"boolean"`; default the type of the object's value, else a number). It must exist in OM on the CLU.
- `script` is the name of an OM script without arguments (not a Lua keyword); it runs after a write caused by a change, not at start nor after a write again.

### Virtual Objects

Virtual objects (`VirtualSwitch`, `VirtualDimmer`, `VirtualCover`, `VirtualSensor`, `VirtualNumber`, `VirtualPresence`)
provide ready-made state management, `onChange` with unsubscribe, events and integration with `expose()`.
Use them instead of hand-building tables.

| Class | _type | Methods |
|-------|-------|--------|
| `VirtualSwitch` | DOUT | `switchOn`, `switchOff`, `toggle`, `on`, `off`, `getValue`, `setValue` |
| `VirtualDimmer` | DIMMER | `switchOn`, `switchOff`, `toggle`, `getBrightness`, `setBrightness`, `getValue`, `setValue` |
| `VirtualCover` | ROLLER | `open`, `close`, `stop`, `up`, `down`, `getPosition`, `setPosition` |
| `VirtualSensor` | DIN | `getValue`, `isActive` (read-only, use `updateState()` from callback) |
| `VirtualNumber` | AnalogOUT | `getValue`, `setValue`, `getMeta()` — constructor: `VirtualNumber:new(name, {min, max, step, unit, initial, persist})` |
| `VirtualText` | TEXT | `getValue`, `setValue` — constructor: `VirtualText:new(name, {initial, maxLength, persist})` |
| `VirtualThermostat` | THERMOSTAT | `getValue` (temperature), `getTarget`, `getSetpoint`, `setSetpoint`, `getState`, `start`, `stop`, `getMode`, `setMode(0 set point / 1 holiday)`, `getFault`, `getDirection` — see below |
| `VirtualPresence` | DIN | `getValue`, `isActive`, `onSwitchOn`, `onSwitchOff`, `getReason`, `getRemaining`, `getDuration`, `trigger(sec)`, `setOverride(1/0/nil)`, `setHold`, `getHold` — see below |

`VirtualThermostat:new(name, {source, output, hysteresis = 0.5, direction = "heat"|"cool", setpoint = 21, holiday = 16, min = 5, max = 35, staleAfter = 900, maxOn, lease, persist})`
switches `output` (anything with `switchOn`/`switchOff`) by `source` (anything with `getValue`/`onChange`): on at target − hysteresis, off at target + hysteresis (cooling the other way), only on a crossing. No change from the source for `staleAfter` s (for a Grenton source: no report from its CLU, which repeats the value in every subscription renewal) switches the output off (`getFault() == "stale"`, logged once); `maxOn` s on in one go stops it until a setting changes. Before a reload or a stop vCLU switches every thermostat's output off, and a new one (also after a restart) starts with it off and waits for a reading that arrives after it. `lease` (s, at least 30; a Grenton DOUT or dimmer only, anything else is an error) switches the output on for that long and renews it every quarter while it should be on, so the CLU switches it off by itself when vCLU stops answering; a renewal of an output that is on is not a change (no history entry, no event), while one switched off in Grenton (a button) goes on again with the next renewal. `persist` keeps the set point, mode and state. It is a thermostat for `expose()` (Home Assistant climate, an Apple Home Thermostat), `lib/panel` (`menu:add`, `menu:thermostat`) and `section:thermostat`; which sensors to average or a schedule belong in a module:

```lua
-- an electric heater on a Grenton relay
local th = VirtualThermostat:new("salon", { source = _:get("z2m.salon_temp"), output = _:get("CLU1.DOU0123"),
    setpoint = 21, holiday = 16, persist = true,
    maxOn = 3 * 3600, -- at most 3 h on in one go
    lease = 90 })     -- the CLU switches the relay off 90 s after vCLU stops
expose(th, "climate", { name = "Salon", area = "Salon", min = 18, max = 24 })
```

`OnSettingsChange` comes once per changed field, with `(field, value, old)`: a set point change in
set point mode gives `_point` and then `_target`, a switch to holiday `_mode` and `_target`. React to
the field you need, or a notification goes out twice; `RemoteThermostat` reports the same way.

```lua
th:onEvent("OnSettingsChange", function(field, value)
    if field == "_target" then print("target " .. value) end
end)
```

`maxOn` has no default. Set it where hours on without a break mean something is wrong: an
electric heater, a boost, a towel rail. Leave it out for a whole house or floor heating in winter:
in a long frost the heating may rightly run for hours, and a `maxOn` stop holds it off until
someone changes a setting.

**`VirtualThermostat` is comfort control, not a safety device.** Every guard switches the output
off, so a long failure in winter means a cold house, not an overheated one. Keep the heating's own
safety in place: the boiler's or heat pump's limits, a floor heating safety thermostat, frost
protection.

What happens when:

| Event | What the thermostat does |
|---|---|
| The source stops reporting | No change of its value for `staleAfter` (900 s) switches the output off, `getFault()` is `"stale"`; a sensor stuck on one value counts as no change. A Grenton source counts its CLU's reports instead, the same value too (the CLU repeats it in every subscription renewal, about every 30 s): a stable temperature is not stale, a CLU offline or a subscription lost for `staleAfter` is. The next change (or report) takes it back. |
| The source reports nonsense (85 °C, -40 °C) | Not handled: any finite number is a reading. 85 °C switches heating off, -40 °C on, and it stays on while the readings keep changing; only `maxOn`, if set, stops it. Text that is not a number and NaN are ignored (no reading, so stale in the end); numeric text such as `"85"` is a reading. Filter a sensor you do not trust in a module. |
| The output's command is lost | Without `lease` not handled: a command goes once, on a crossing, and the output is not read back, so a lost on leaves it off and a lost off leaves it on until the thermostat switches the other way; `stop()`, `maxOn`, stale and a reload take it as off and do not send the off again. With `lease`: a lost on is sent again by the next renewal (at most a quarter of `lease` later), a lost off ends when the last renewal's time runs out (at most `lease`). |
| vCLU reloads | The output is switched off before the reload; the new thermostat starts off and waits for a fresh reading. |
| vCLU is killed, crashes or the server loses power | Without `lease` (and on any output other than a Grenton DOUT or dimmer) the output stays as it was until vCLU starts again, then it is switched off and waits for a reading. With `lease` the CLU switches it off by itself at most `lease` s after the last renewal it got. |
| The CLU restarts | The thermostat does not see it. Without `lease` the output stays as the CLU starts it until the next crossing; with `lease` the next renewal switches it on again if it should be on. |

`VirtualPresence:new(name, {trigger, keep, door, hold = 300, doorGrace = 10})` makes one presence per room from
many sensors (objects or registry paths; active is `1` or `true`). A source needs `getValue()` (Grenton,
virtual, Satel, GPIO objects); a plugin sensor has `get()`, so bridge it through a `VirtualSensor`:
`s:onChange(function(v) vs:updateState(v) end)`. It is on while a `trigger`
(motion detector, button) is active, or a `keep` source (radar, TV, a socket drawing power) is
active after a start, or the `door` (`1` = open) is closed with someone inside, and for `hold` s
after the last of these ends; a new signal during the hold extends it without a second
`OnSwitchOn`. A `keep` source never starts it, so a radar seeing a curtain does not light an empty
room. The door is "wasp in a box": once someone is seen inside after it closed (a trigger goes
on, or one on at the closing is still on `doorGrace` s later) presence stays until the door
opens, then the hold runs. A trigger that clears within `doorGrace` is someone leaving, so
closing the door behind you lets the hold run out; a door closed on an empty room does not start
it. A detector with a long timeout of its own (many Zigbee occupancy sensors) needs a larger
`doorGrace`, or goes in `keep`. It starts empty, also after a reload. `getReason()` says
what holds it (`"trigger: satel.zone.3"`, `"keep: zigbee.salon.tv"`, `"door"` while the closed door holds it, `"hold 42 s"`,
`"override"`, nil when empty); `getRemaining()` and `getDuration()` give seconds; `trigger(sec)`
is a signal from code; `setOverride(1)` forces present (guests), `setOverride(0)` empty (alarm
armed), `setOverride(nil)` returns to the sensors; `setHold(sec)` (a module or the calendar sets
day and night) applies from the next hold.

**Never make a light switched by the presence its own `keep` source:** the light keeps the
presence and the presence keeps the light on forever. `new()` does not check for it.

```lua
local bath = VirtualPresence:new("lazienka", {
    trigger = { "satel.zone.3" },                -- PIR
    keep = { "z2m.lazienka_radar" },             -- not the bathroom light itself
    door = "satel.zone.7", hold = 120 })
bath:onSwitchOn(function() _:get("CLU1.DOU0124"):switchOn() end)
bath:onSwitchOff(function() _:get("CLU1.DOU0124"):switchOff() end)
expose(bath, "occupancy", { name = "Łazienka", area = "Łazienka" })
```

Every `Virtual*:new(name, opts)` takes `initial` and `persist`: with `persist = true` (or a key string) the value survives reloads and restarts, e.g. `VirtualSwitch:new("tryb_nocny", { initial = 0, persist = true })`. State of an automation itself: `local st = persist("name", { pauseUntil = 0 })`, then `st.pauseUntil = ...` is saved. Avoid persist for values changing every second (each save rewrites a KV file).

```lua
--- Dimmer: Zigbee lamp via MQTT
local lamp = VirtualDimmer:new("Lampa salon")

MQTT:subscribe("zigbee2mqtt/lampa_salon", function(topic, payload)
    local data = JSON.decode(payload)
    if data and data.brightness then
        lamp:updateState(data.brightness / 254)  -- Zigbee 0-254 -> 0.0-1.0
    end
end)

lamp:onEvent("OnChange", function(val)
    MQTT:publish("zigbee2mqtt/lampa_salon/set", JSON.encode({
        brightness = math.floor(val * 254)
    }))
end)

expose(lamp, "dimmer", { name = "Lampa salon", path = "z2m:lampa_salon", area = "Salon" })
```

### VirtualNumber with a range

Numeric value with min/max/step validation. `setValue()` clamps automatically.
`getMeta()` returns {min, max, step, unit} — useful in dashboards.

```lua
--- Target temperature with range 16-30, step 0.5
local target = VirtualNumber:new("TARGET_TEMP", {min = 16, max = 30, step = 0.5, unit = "°C"})
target:expose()

target:onChange(function(val, old)
    Logger:getShared():info("[TEMP] changed " .. old .. " -> " .. val)
    MQTT:publish("heating/target", tostring(val))
end)

-- On the dashboard: slider with a range
:slider('target', 'Docelowa', 16, 30,
    function() return target:getValue() end,
    function(v) target:setValue(v) end)
```

### VirtualText

Text value. Useful as a status flag, label, or any string.
`setValue()` converts to a string. Optional `maxLength` truncates.

```lua
--- Alarm status
local alarm_status = VirtualText:new("ALARM_STATUS", {initial = "OK"})
alarm_status:expose()

alarm_status:onChange(function(val, old)
    Logger:getShared():info("[ALARM] " .. old .. " -> " .. val)
end)

-- Setting from MQTT, an automation, a scene:
alarm_status:setValue("ARMED")
alarm_status:setValue("ALARM!")

-- On the dashboard: status widget
:status('alarm', 'Alarm', 'shield-check',
    function() return alarm_status:getValue() end)
```

## Grenton objects without a proxy: call a script on the CLU

vCLU generates proxies only for some Grenton classes (DOUT, DIN, DIMMER, LEDRGB, ROLLER, analog I/O, 1-Wire, panel sensors and buttons, thermostats, a Z-Wave CLU's presence sensors). A presence sensor (`PRE…`) is a `RemotePresenceSensor`, read only: `getValue()` 1 or 0, `isActive()`, exposed as `occupancy`. A thermostat (`THE…`) is a `RemoteThermostat`: `getValue()` is the temperature at its sensor, `getTarget()` the target in effect, `getSetpoint()`/`setSetpoint(v)` the set point by hand, `getState()`, `getMode()` (0 set point, 1 holiday, 2 auto from the CLU's schedule, 3 heat-up), `start()`/`stop()`, `setMode(0|1|2)`, `heatUp(°C, minutes)` (add it to Grenton → Sync for values). The Object Manager import, `exposeRegistry()` (unless the owner switched on "Expose CLU thermostats" on the Grenton page) and `group:expose()` leave it out (`vclu_registry` lists it under `not_exposed`, with a line that exposes it); `expose(th, "climate", { name = "Salon", area = "Salon", min = 18, max = 24 })` shows it in Home Assistant and as a Thermostat in Apple Home with its temperature, target and off/heat, and a target set there goes to `setSetpoint`. In Home Assistant off/heat calls `stop()`/`start()` and the presets switch the mode: none (set point), away (holiday), schedule (auto), boost (`heatUp`, `boost = { delta = 2, minutes = 60 }` by default, `boost = false` drops it); a target set while on holiday or schedule changes the set point, not the target in effect. Apple Home shows the mode only. `readonly = true`: shown only. For anything else (a thermostat's schedule, a module without a proxy) do not invent methods: write a script in Object Manager on the CLU and call it from vCLU. Each imported CLU is a global `CLU<serial>` (a `CLU_REMOTE`, from `imports/proxy_<serial>.lua`).

```lua
--- An OM script on the CLU does the work (e.g. a thermostat's holiday mode)
-- execute(_, script) sends the script text to the CLU and returns its reply (string) or nil, err.
local reply, err = CLU220000592:execute(0, "SetThermostat(21)")
if err then Logger:getShared():warn("thermostat: " .. err) end

-- Read a feature the same way; the reply is a string (check the id and index in OM)
local hyst = tonumber(CLU220000592:execute(0, "THE0855:get(5)"))

-- No reply needed: does not wait for the CLU
CLU220000592:executeNoReply(0, "SetThermostat(19)")
```

A user feature (a variable defined in OM on the CLU) has its own calls; they wait for the CLU like `execute`:

```lua
local target, err = CLU220000592:get("temp_zadana")   -- number, string or boolean; nil when not set
CLU220000592:set("temp_zadana", 21)                    -- true, or nil, err
```

- The first argument is ignored; the script is plain Lua run on the CLU. The CLU puts `return` before it, so send the expression alone (`"THE0855:get(5)"`, not `"return THE0855:get(5)"`, which gets no reply); wrap several statements as `"(function() ... return x end)()"`.
- A script goes in one UDP packet: at most about 1440 characters (a longer one is refused with `script too long for a CLU`), and the CLU answers at most 2047 characters (a longer answer comes back empty). Keep feature values short.
- `execute` blocks the vCLU event loop until the CLU replies, up to 5 s when the CLU is offline or the reply is lost (the CLU does drop UDP packets). Do not call it in a loop or from frequent timers; prefer `executeNoReply` for commands.
- Changes the script makes to proxied objects come back as CLU reports, so history records them with actor `device:<CLU>`, not your automation. Objects without a proxy do not appear in history at all.
- In `vclu_draft_test` the script is recorded in `clu_calls` instead of being sent; `execute` returns no reply there, `get` and `set` return `nil, "no answer"`.
- Check the script name and arguments in OM first; a typo only shows up as an error reply from the CLU.

## Dashboard (Lua-defined)

Public dashboard for a tablet/wall. Defined in Lua, available at `/d/:id`.
Widget types: button, toggle, slider, status, link, select, chart, image, group, cover, covers, dimmer, color, thermostat, gauge, colorTemp, calendar, player, forecast, table, bars, energy, gate, latency; in the header also chip.
`:calendar(id, label, cal, { view = 'month' | 'day', tags = {...}, schedules = { 'taryfa' } })` shows a calendar
built with `Calendar`: a month grid and the day of a tapped date (full width); `schedules` adds a 24 h bar per schedule (`schedules = true`: all of the calendar's)
to the day view; `holidays` (holiday names, default on), `namedays` (name days in the day view, default off) and
`sun` (sunrise and sunset in the day view, default on) set what the widget may show: what is off is not sent to the
browser (a public page would give away the house's location), and a viewer can hide the rest on the widget (kept per device). A schedule as a tile: `:status('taryfa', 'Taryfa', 'lightning', function() local n = dom:nextChange('taryfa')
return (dom:value('taryfa') or '--') .. (n and (' · do ' .. datetime.format(datetime.fromTimestamp(n.at), '15:04')) or '') end, nil,
{ color = function() return dom:color('taryfa') end })`.

An open page gets the values at once over a WebSocket after a state change or an action (every
widget function is read again); `:poll(n)` re-reads, every n seconds, what no state change shows
(the time, a plain Lua variable), so keep a value that should show at once in a `Virtual*` object.
`section:latency(id, label)` (or in the header) shows the page's round trip to vCLU, red over 300 ms.

**IMPORTANT**: After creating a dashboard file you MUST add a `require()` in `modules/init.lua`.
Without it the dashboard will not be loaded!

```lua
--- Dashboard: example
-- File: modules/dashboards/home.lua

local r = _registry

Dashboard.new('home')
  :name('Dom')
  :icon('house-door')
  :columns(3)
  :auth('public')   -- 'public' | 'session' | 'pin'
  :poll(2)          -- seconds; re-reads what no state change shows (time, a Lua variable)
  :theme({
    accent = '#27C2A8',
    background = '#1a1a2e',
    cardBg = 'rgba(22, 33, 62, 0.85)', -- transparency looks good with a wallpaper
    text = '#eee',
    wallpaper = 'media:tlo', -- optional: media:<name>, a /path of vclu or https:// (anything else is dropped)
  })
  -- Header bar — compact bar with values (before the sections!)
  :header()
    -- return the number; decimals rounds it on the page ("21,4 °C" in Polish, "21.4 °C" in English)
    :status('temp_out', 'Zewn', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4201") end, '°C', { decimals = 1 })
    :status('hum_out', 'Wilg', 'droplet',
      function() return r:value("CLU212345678.ANA4202") end, '%')
  -- Salon — 3 columns (default)
  :section('Salon', 'lamp')
    :toggle('salon_kanapa', 'Kanapa', 'lamp',
      function() return r:value("CLU220000592.DOU0789") end,
      function(v)
        local obj = r:get("CLU220000592.DOU0789")
        if v then obj:switchOn() else obj:switchOff() end
      end)
    :toggle('salon_sufit', 'Sufit', 'lightbulb',
      function() return r:value("CLU220000592.DOU0790") end,
      function(v)
        local obj = r:get("CLU220000592.DOU0790")
        if v then obj:switchOn() else obj:switchOff() end
      end)
    :button('movie', 'Movie', 'film', function()
      r:get("scene:salon_movie"):execute()
    end)
  -- Temperatures — 4 columns (compact statuses)
  :section('Temperatury', 'thermometer-half', { columns = 4 })
    :status('temp_salon', 'Salon', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4201") end, '°C')
    :status('temp_kuchnia', 'Kuchnia', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4203") end, '°C')
    :status('temp_sypialnia', 'Sypialnia', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4204") end, '°C')
    :status('temp_biuro', 'Biuro', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4205") end, '°C')
  -- Tools — 2 columns (wide links)
  :section('Narzedzia', 'tools', { columns = 2 })
    :link('grafana', 'Grafana', 'graph-up', 'http://192.168.1.50:3000')
    :link('cam1', 'Kamera front', 'camera-video', 'http://192.168.1.100/stream', { color = 'info' })
  :build()

-- Widget options (optional last argument):
-- { span = 2 }           -- widget takes 2 columns
-- { size = 'large' }     -- larger widget
-- { color = 'warning' }  -- color: accent/success/warning/danger or hex
-- { disabled = function() return true end }  -- conditionally disabled
-- { visible = function() return true end }   -- shown only while it returns true (see below)

-- Section options (3rd argument of :section()):
-- { columns = 4 }        -- override the column count for this section
-- { visible = function() return true end }   -- the whole section, header included
-- :section(...):part('third')  -- side by side on a wide screen (see "A wall tablet" below)
```

### In the app only at home (:remote({ lan = true }))

`:remote()` puts a dashboard in the vclu app both through vclu cloud and on the home network.
`{ lan = true }` keeps it to the home network: the cloud never gets its name, values or actions.
`remote({ pin = true })` needs the dashboard's `:pin(...)`: without it the module does not load.
`:pin(...)` alone asks for the PIN in the panel too; `:auth('public')` keeps the panel open and the
PIN only for the apps.

```lua
-- File: modules/dashboards/sejf.lua
local W = Wire
Dashboard.new('sejf'):name('Sejf'):remote({ lan = true, pin = true }):pin('4321')
    :section('Sejf', 'safe')
    :toggle('zamek', 'Zamek', 'lock', W.isOn(W.value('CLU212345678.DOU0001')),
        W.onOff(W.set('CLU212345678.DOU0001', 0, 1), W.set('CLU212345678.DOU0001', 0, 0)))
    :build()
```

- Only `{ lan = true }` is supported for now: `cloud = ...`, `lan = false` or another value is an
  error at the module's line.
- `pin`, `poll`, `:roles()` and widgets' `remote` apply as with `:remote()`.
- A LAN-only dashboard is left out of the cloud's list, a request for it through the cloud is a
  404, and `Cloud.notify{ open = 'sejf' }` goes without `open`. The app lists it from vclu on the
  home network.

### A wall tablet: sections side by side, the header in a side column

`section:part('half' | 'third' | 'quarter')` makes a section take that part of a wide screen, so
sections stand side by side and wrap to the next row when the row is full; `'full'` (default) is the
whole width. On a portrait tablet a third or a quarter takes half, on a phone every section takes the
whole width, as without it. A third or a quarter shows its tiles in at most 2 columns unless the
section sets `{ columns = n }`. `:width('full')` is the page's width, `:part()` a section's share of it.
After `dash:floor('Parter')`, `:part('third')` applies to each of the floor's sections. `dash:header():side()` puts the header's tiles and chips in a column on the left of
a wide screen from 901 px (`:side('right')` on the right) and keeps it above the sections on a phone and a portrait tablet.
Dashboards without them look as before. Layout only: the tiles are the same widgets.

```lua
-- File: modules/dashboards/tablet.lua
local r = _registry

Dashboard.new('tablet')
  :name('Dom')
  :icon('tablet-landscape')
  :width('full')
  :auth('pin'):pin('2580')
  :header():side()
    :status('czas', 'Godzina', 'clock', function() return os.date('%H:%M') end)
    :status('temp_out', 'Na zewnątrz', 'thermometer-half',
      function() return r:value("CLU212345678.ANA4201") end, '°C', { decimals = 1 })
    :chip('swiatla', 'lightbulb', function()
      local n = 0
      for _, p in ipairs({ "CLU212345678.DOU0001", "CLU212345678.DOU0002" }) do
        if r:value(p) == 1 then n = n + 1 end
      end
      return n > 0 and (n .. ' włączone') or nil
    end)
  :section('Salon', 'sofa'):area('Salon'):part('third')
  :section('Kuchnia', 'cup-hot'):area('Kuchnia'):part('third')
  :section('Sypialnia', 'moon'):area('Sypialnia'):part('third')
  :section('Skróty', 'lightning')
    :button('wyjscie', 'Wyjście', 'box-arrow-right', function() r:get("scene:wyjscie"):execute() end)
  :build()
```

### Grenton reads and commands with Wire (optional)

`Wire.*` builds a widget's read or action from a Grenton path (reference: `## Wire`). The pages the
Grenton page imports from myGrenton use it; you may use it on any dashboard, nothing requires it.
Each helper checks its arguments when the page loads (the error names the page's line), never
waits for the CLU, and logs a missing object once instead of failing on every refresh.

Use it when:
- the widget reads something the registry does not follow: another feature
  (`Wire.feature("CLU221000002.DIN0001", 3)`), a CLU user feature from Object Manager
  (`Wire.variable("CLU221000002", "setpoint")`). Never call a blocking
  read (`clu:get(...)`, `obj:get(n)`) in a widget function: every refresh would stop the Lua loop
  until the CLU answers. Wire asks in the background and shows the last answer (asked again
  every `Wire.refresh` = 5 s).
- the action is a raw feature or method number (`Wire.set(path, 0, Wire.INPUT)`,
  `Wire.execute(path, 1)`) or a CLU script (`Wire.script("CLU221000002", "evening", 2)`): the way
  for what a proxy has no named method for, and it still goes through the proxy's guards.
- the action sets a CLU user feature (`Wire.setVariable("CLU221000002", "setpoint", Wire.INPUT)`):
  sent without waiting, and the widget shows the new value until the CLU is asked again.
- a level of 0-1 shown in % (a dimmer, an LED's brightness): `Wire.percent(read)` and
  `Wire.fromPercent(Wire.set(path, 0, Wire.INPUT))` on a 0-100 slider.

Wire reads and commands only objects in the registry (and a CLU's own features): one with no
proxy shows "not imported". For a module vCLU has no proxy for, call a script on the CLU.
`Wire.value` comes from the registry only for an object on Grenton → Sync; off the list it is
asked in the background like any feature (at most `Wire.perCLU` = 4 reads waiting per CLU).
A command that cannot be sent raises an error, which the page shows.
- you edit an imported page (`modules/dashboards/imported/`): keep its style.
- a plain toggle or status of a Grenton output: `Wire.isOn(Wire.value(path))` with
  `Wire.onOff(Wire.set(path, 0, 1), Wire.set(path, 0, 0))` does what the hand-written
  `r:value` / `r:get(...):switchOn()` pair does, in two lines.

Keep `r:value` / `r:get(...)` when:
- the object has a proxy with named methods and you need them (`switchOn(ms)`, `setSetpoint`,
  `setPosition`), as the cover and thermostat widgets do;
- the value is not a Grenton path: `Virtual*` objects, `scene:`, exposed devices, plugins;
- the function computes something from several values. Wire's reads are functions: make them once
  when the page loads (`local t = Wire.value(p)`) and call `t()` inside the widget function.

```lua
local W = Wire
Dashboard.new('kotlownia')
  :section('Kotłownia', 'fire')
    :toggle('pompa', 'Pompa', 'droplet',
      W.isOn(W.value("CLU221000002.DOU0001")),
      W.onOff(W.set("CLU221000002.DOU0001", 0, 1), W.set("CLU221000002.DOU0001", 0, 0)))
    :status('zadana', 'Zadana', 'thermometer', W.variable("CLU221000002", "setpoint"), '°C')
    :status('podlewanie', 'Podlewanie', 'flower1',
      W.text(W.variable("CLU221000002", "wateringOn"), 'trwa', 'stop'))
    :button('wieczor', 'Wieczór', 'moon', W.script("CLU221000002", "setup", "evening"))
  :build()
```

### Shown by state (visible)

`opts.visible` is read on every poll: while it returns `false` or `nil` the widget is hidden and
takes no room. It works on every widget, a chip, a room tile (its room goes with it),
`section:group(label, icon, { visible = fn })` (the label and the widgets after it, up to the next
group), `dash:section` and `dash:floor`. A section or group whose widgets are all hidden goes too,
header included. A hidden widget is not read and its actions are refused. An error in the
function shows the widget and is logged once. `when()` is different: it knows only the time of
day and is decided once, when the dashboard is built.

`visible` tidies the page; it is not access control. Anyone who can open the dashboard can read its
definition, so keep secrets off a public dashboard and use `:auth('session')` or `:auth('pin')`.

```lua
local r = _registry
local rolety = { r:get("CLU220000592.ROL0001"), r:get("CLU220000592.ROL0002") }

local function otwarte(lista)
  local n = 0
  for i = 1, #lista do if (lista[i]:getPosition() or 0) > 0 then n = n + 1 end end
  return n
end

Dashboard.new('dom')
  :section('Rolety', 'window')
    -- the tile shows only while a cover is open
    :covers('rolety', 'Otwarte rolety', rolety, { visible = function() return otwarte(rolety) > 0 end })
  -- the section and its header show only while partition 1 is armed
  :section('Alarm', 'shield', { visible = function() return Satel.getPartition(1):isArmed() end })
    :link('kamery', 'Kamery', 'camera-video', 'http://192.168.1.100/')
  :build()
```

### Header chips

Small pills in the header bar: an icon and a short text from a function. `nil` hides the chip;
a table `{ text, icon, color }` changes the icon or colour with the state. An error in the
function shows a warning mark on the chip, the rest of the dashboard keeps working. Header only.

```lua
:header()
  :chip('budzik', 'alarm', function() return budzik:getValue() end, { link = 'sypialnia' }) -- opens /d/sypialnia
  :chip('pralka', 'water', function()
      local min = pralka:getValue()
      if min > 0 then return min .. ' min' end -- nil: the washing machine is off, no chip
    end, { color = 'info' })
  :chip('alarm', 'shield', function()
      if strefa:getValue() == 1 then return { text = 'Uzbrojony', icon = 'shield-lock-fill', color = 'danger' } end
      return { text = 'Rozbrojony', color = 'success' }
    end)
-- opts: color (string or function, as status), link (http(s) URL, /path or a dashboard id), disabled
```

### A room from the house model (section:area, dash:floor)

One line per room: the section gets a widget for every device `expose()` put in that area
(`expose(obj, type, { area = "Salon", floor = "Parter" })`), picked by kind. Filled each time the
dashboard is read, so devices a plugin exposes later show up without a rebuild.

```lua
Dashboard.new('parter')
  :section('Salon', 'lamp'):area('Salon')       -- lights, dimmers, covers, temperature, humidity
    :button('kino', 'Kino', 'film', function() scenaKino() end)  -- by hand: after the area's
  :section('Wiatrołap', 'door-open'):area('Wiatrołap', { kinds = { 'light', 'lock' }, skip = { 'vclu:kinkiet' } })
  :floor('Piętro', { order = { 'Sypialnia' }, titles = { ['Łazienka gór'] = 'Łazienka' } }) -- a section per area
  :build()

expose(domofon, 'switch', { area = 'Wiatrołap', dashboard = true })  -- on dashboards even outside kinds
expose(pompa, 'switch', { area = 'Kotłownia', dashboard = false })   -- never on a dashboard
```

- **Widgets:** light, switch, lock a toggle; dimmer a dimmer; RGB light the colour widget; cover a
  cover; temperature and humidity a status; a thermostat (`climate`) the thermostat widget, only
  through `kinds = { ..., 'climate' }` or `dashboard = true`, with `min`/`max` of the expose
  options (default 5-35). Labels are `name` from
  `expose()`; lights first, then covers, then the rest by name; a `readonly` device is disabled.
- **Ids** are `area:` + the path (`area:CLU220000592.DOU0789`, bytes other than letters, digits
  and `._:-` as `%XX`), the same after a reload; ids starting with `area:` cannot be given by hand.
- `dashboard = true` adds a device of a kind that has a widget (light, switch, dimmer, RGB light,
  cover, temperature, humidity, lock, thermostat) even when `kinds` leaves it out; other kinds (a
  sensor, a scene) get no widget and a warning in the log. It is separate from
  `panel = false/true`: a device can be on the wall tablet and not on the Smart Panel, or the
  other way.
- **Access:** whoever can open the dashboard controls everything exposed into the area later,
  and the access profiles of MQTT, HomeKit and MCP do not apply to dashboards (as for widgets
  added by hand). With the default `public` auth that is anyone with the link: use
  `:auth('session')` or `:auth('pin')` for a dashboard with rooms.
- After `:floor()` the current section ends: start a `:section()` before adding widgets.

### Room tiles (section:room, dash:floor rooms)

One tile per room: its name, what is on, its temperature and humidity
("Sypialnia · 2 włączone · 1 otwarta · 21,5 °C · 60 %"). A tap opens the room's widgets over the
page (full screen on a phone); the ‹ button, Escape, a tap outside or the system back button
closes it.

```lua
Dashboard.new('dom'):auth('session')
  :section('Pokoje', 'house')
    :room('sypialnia', 'Sypialnia', { icon = 'moon-stars' })
    :room('salon', { 'Salon', 'Jadalnia' }, { title = 'Salon', skip = { 'vclu:kinkiet' } })
    :room('lazienka', 'Łazienka', { humidity = 'CLU220000592.HUM0001' })  -- a path: exposed or in the registry
    :room('taras', 'Taras', { temperature = function() return pogoda:getTemperature() end })
    :room('garaz', 'Garaż', { link = 'garaz' })  -- opens /d/garaz instead of the room
  :floor('Piętro', { rooms = true, order = { 'Sypialnia' } })  -- one section, a tile per area
  :build()
```

- **What is on:** lights and switches that are on, dimmers above 0, covers open above 0 or moving
  ("2 włączone · 1 otwarta", else "wszystko wyłączone"). Only what the room shows is counted: a
  switch counts when `kinds` includes `'switch'`; locks never count.
- **Temperature and humidity:** by default the area's `temperature` / `humidity` devices (the
  average of several, nothing with none); `dashboard = false` and `skip` leave a sensor out. Give a
  path or a function for a sensor elsewhere; one that fails or returns nil leaves the value out.
- **The room** holds what `section:area` shows for the area (same `kinds`, `skip`, order and ids
  `area:` + path); the same device shown twice on one dashboard gets `#2`. Its widgets go through
  the dashboard's values and actions like any other, `disabled` on the tile disables them too.
- `link`: a dashboard id (`/d/<id>`), a path starting with `/` or an `http(s)://` URL; `//host`,
  `javascript:` and the like are refused.
- `dash:floor(floor, { rooms = true })` tiles get ids `area:@` + the area name.
- Filled again only when something is exposed, unexposed or its options change, as `section:area`.

### Cover widget (blind)

Buttons up / stop / down, a 0-100% position slider when `set` is given, and a 0-90° slat slider
when `setTilt` is given and `getTilt` returns a number.

```lua
local roleta = r:get("CLU220000592.ROL0001")

-- inside a Dashboard.new(...):section(...) chain
:cover('roleta_salon', 'Roleta salon', 'window', {
    getPosition = function() return roleta:getPosition() end, -- slider and "NN%" label
    getState    = function() return roleta:getState() end,    -- lights the moving button
    open  = function() roleta:open() end,
    close = function() roleta:close() end,
    stop  = function() roleta:stop() end,
    set   = function(p) roleta:setPosition(p) end,            -- without it: buttons only
    getTilt = function() return roleta:getTilt() end,          -- slats only: nil hides the slider
    setTilt = function(a) roleta:setTilt(a) end,
})

-- A fixed position on one tap: a plain button
:button('roleta_pol', 'Pół', 'window', function() roleta:setPosition(50) end)
```

- **Scale:** 0 = closed .. 100 = open, the same as `getPosition`/`setPosition`, the Grenton app,
  Home Assistant and HomeKit.
- **No position:** a Grenton roller without position (class 11, firmware fv01) returns nil from
  `getPosition()`; the slider then shows `--`. Leave out `getPosition` and `set` for such a roller
  and keep the buttons.
- **getState:** 0 = stopped, 1 = up, 2 = down. Without it the stop button stays lit.
- **Slats:** 0 = open .. 90 = closed, as `getTilt`/`setTilt` on a Grenton roller with slats
  (`_hasTilt`); the slider sends the angle clamped to 0-90. Tiles from `section:area` pass them
  on by themselves.

### Cover group (several blinds on one tile)

`:covers(id, label, list, opts)` moves every cover of the list: up, stop, down, a position slider
and, when a cover reports a slat angle (`getTilt`), a slat slider 0-90°. The tile shows the counts
("3 otwarte · 1 w ruchu", "wszystkie zamknięte") and the slider the average position.
`{ covers = true }` on a section puts the counts of its cover tiles and groups in its header.

```lua
:section('Rolety', 'window', { covers = true })   -- header: "2 otwarte · 1 w ruchu"
  :covers('parter', 'Parter', { 'CLU220000592.ROL0001', 'CLU220000592.ROL0002', roleta_taras })
  :covers('poludnie', 'Południe', function() return _:byTag('rolety-poludnie') end, { icon = 'sun' })
```

- **list:** covers (`RemoteCover`, `VirtualCover`), their paths, `_:byTag(...)`, or a function
  returning one of these, called on every read: covers tagged later show up. A path that is not in
  the registry is skipped (logged once).
- **Commands** go to the covers one after another, 50 ms apart (a CLU drops bursts); a new command
  for the group drops what is left of the previous one, so "up" then "stop" stops them all.
  Movement and slats are separate series (a slat change does not cut a position short); stop
  ends both. A group disabled meanwhile sends nothing more.
- **Counts:** a cover with no reading yet is counted as "brak odczytu", never as closed. The
  section header counts each cover once within groups; a `:cover` tile counts on its own, so a
  cover shown both as a tile and in a group counts twice.
- Widget ids starting with `_group_` or `_section_` are reserved.
- The position slider calls `setPosition` on the covers that have a position, the slat slider
  `setTilt` only on those that report a tilt.
- opts: `icon` (default `window`), `disabled`, `span`, `size`, `color`.

### Thermostat

`:thermostat(id, label, icon, fns, opts)` shows the current temperature large and the target
between `-` and `+`. `fns` is a table of functions, or a thermostat (`RemoteThermostat`, `VirtualThermostat`).

```lua
local th = _:get("CLU220000592.THE0855")

:section('Ogrzewanie', 'thermometer-half')
  :thermostat('salon', 'Salon', nil, th, { min = 16, max = 26 })       -- a Grenton thermostat
  :thermostat('lazienka', 'Łazienka', nil, th2, { readonly = true })   -- shows only
  -- anything else: getCurrent and getTarget required, the rest optional
  :thermostat('pietro', 'Piętro', 'fire', {
      getCurrent = function() return _:value("CLU220000592.ANA0001") end,
      getTarget = function() return piec:target() end,
      setTarget = function(v) piec:setTarget(v) end,          -- none: read-only
      getState = function() return piec:isHeating() end,      -- 1/true on, 0/false off
  }, { step = 1, max = 24 })
```

- **"--" until the first report:** a function returning nil (a thermostat not reported yet) shows
  "--", never 0; `+`/`-` wait for a reported target.
- **One set per series of taps:** each tap moves the target by `step` (default 0.5) within
  `min`..`max` (default 5-35); `setTarget` is called once, 1 s after the last tap. The chosen value
  stays on the tile until the thermostat reports another target, at most 90 s (a CLU confirms a
  set point late), as `lib/panel` does.
- **Read-only:** without `setTarget`, or with `readonly = true`, the tile has no buttons and the
  action endpoint refuses a set. It also refuses a value that is not a number or is outside
  `min`..`max`.
- **Lock that can be lifted:** `readonly` may be a function, read on every refresh and set. While it
  returns true the buttons go and the state line says "zablokowany"; when it returns false they
  come back. A toggle on the same dashboard can unlock the thermostat for a while:

  ```lua
  local unlocked = false
  :section('Ogrzewanie', 'thermometer-half')
    :toggle('odblokuj', 'Zmiana temperatury', 'unlock',
        function() return unlocked end,
        function(on) unlocked = on end)
    :thermostat('salon', 'Salon', nil, th, { min = 20, max = 22, step = 0.1,
        readonly = function() return not unlocked end })
  ```
- **Modes:** with `getMode` (0 manual, 1 holiday, 2 schedule, 3 heat-up) the target is written only
  in manual mode; on holiday or schedule the buttons go and the state line says the mode
  ("włączony · harmonogram"). A `RemoteThermostat` maps to `getCurrent = getValue`, `getTarget`,
  `setTarget = setSetpoint`, `getState`, `getMode`; the target shown is what the CLU reports.
- **Mode switch:** a row of buttons under the target. A `VirtualThermostat` brings its own: Ręczny
  (0), Urlop (1, the holiday target, no `+`/`-`) and Wył. (`stop()`; choosing another mode starts it
  again). `opts.modes` relabels or narrows them, `modes = false` hides the switch. A
  `RemoteThermostat` brings Ręczny (0), Urlop (1), Harmonogram (2, the CLU's AutoMode; no `+`/`-`)
  and Wył., each sent with the CLU's own methods. `readonly` locks the switch too, and the
  action endpoint refuses a mode that is not listed, read-only or disabled. A stopped
  `VirtualThermostat` reports the mode `"off"` in the dashboard values. In its holiday mode `+`/`-`
  are hidden even with `readonly = false` on that mode: the holiday target is not the set point.

  ```lua
  local th = VirtualThermostat:new("salon", { source = _:get("z2m.salon_temp"), output = _:get("CLU1.DOU0123"),
      setpoint = 21, holiday = 16, persist = true })

  :section('Ogrzewanie', 'thermometer-half')
    :thermostat('salon', 'Salon', nil, th)          -- Ręczny / Urlop / Wył.
    :thermostat('salon2', 'Salon', nil, th, { modes = {
        { value = 0, label = 'Komfort' },
        { value = 1, label = 'Wyjazd' },             -- no "off": the switch has two buttons
    } })
  ```
- **Modes of a module (a schedule):** a table of functions gets a switch with `getMode`,
  `setMode(value)` and `opts.modes`: a list `{ {value, label, icon?, readonly?}, ... }` in its
  order, or a map `{ manual = 'Ręczny', holiday = 'Urlop' }` (numbers first, then manual, schedule,
  holiday, off). `getMode` returns one of the values; `readonly = true` on a mode hides `+`/`-` in
  it (a map has none). A schedule is not the thermostat's: the module keeps a flag and the calendar
  sets the set point while it is on.

  ```lua
  -- File: modules/ogrzewanie/init.lua; the schedule 'ogrzewanie' (values komfort, eco) is in modules/kalendarz
  local dom = Calendar.get('dom')
  local th = VirtualThermostat:new("salon", { source = _:get("z2m.salon_temp"), output = _:get("CLU1.DOU0123"),
      setpoint = 21, holiday = 16, persist = true })
  local st = persist("ogrzewanie", { harmonogram = true })
  local TEMP = { komfort = 21.5, eco = 18 }

  -- in schedule mode the calendar's value sets the set point
  local function follow()
      local t = TEMP[dom:value('ogrzewanie')]
      if st.harmonogram and th:getMode() == 0 and t then th:setSetpoint(t) end
  end
  dom:on('change', 'ogrzewanie', follow)

  local function mode()
      if th:getState() == 0 then return 'off' end
      if th:getMode() == 1 then return 'holiday' end
      if st.harmonogram then return 'schedule' end
      return 'manual'
  end

  local function setMode(v)
      if v == 'off' then
          th:stop()
          return
      end
      if v == 'holiday' then th:setMode(1) else th:setMode(0) end
      st.harmonogram = v == 'schedule'
      th:start()
      follow()
  end

  Dashboard.new('ogrzewanie')
    :section('Ogrzewanie', 'thermometer-half')
      :thermostat('salon', 'Salon', nil, {
          getCurrent = function() return th:getValue() end,
          getTarget = function() return th:getTarget() end,
          setTarget = function(v) th:setSetpoint(v) end,
          getState = function() return th:getState() end,
          getMode = mode,
          setMode = setMode,
      }, { modes = {
          { value = 'manual', label = 'Ręczny', icon = 'hand-index' },
          { value = 'schedule', label = 'Harmonogram', icon = 'calendar-week', readonly = true },
          { value = 'holiday', label = 'Urlop', icon = 'airplane', readonly = true },
          { value = 'off', label = 'Wył.', icon = 'power' },
      } })
    :build()
  ```

  `build()` refuses unknown keys in a mode, a `modes` that is neither a list nor a map, a value
  twice, `modes` without `getMode`/`setMode` and `setMode` without `modes`.
- opts: `min`, `max`, `step`, `unit` (default `°C`), `readonly` (true or a function), `modes`, `disabled`, `visible`, `span`, `size`, `color`.
  Full width on a phone.

### Colour temperature (tunable white)

`:colorTemp(id, label, fns, opts)` is a slider from warm to cool white over a gradient; the tile
says "3000 K · ciepła". Two Grenton dimmers wired as warm and cold white become one light with
`lib/cct`:

```lua
local cct = require("lib/cct")
local biuro = cct.mix(_:get("CLU220000592.DIM0001"), _:get("CLU220000592.DIM0002"),
    { warm = 2700, cold = 6500 })                                  -- kelvin of each strip alone

:section('Światło', 'lightbulb')
  :colorTemp('biuro', 'Biuro', biuro, { min = 2700, max = 6500 })
  -- a lamp in mireds (Zigbee color_temp): the widget converts
  :colorTemp('salon', 'Salon', {
      getKelvin = function() return lampa.colorTemp end,
      setKelvin = function(v) lampa:send({ color_temp = v }) end,
  }, { unit = 'mired', min = 2200, max = 6500 })
```

- `fns`: `getKelvin` and `setKelvin` required; `switchOn`/`switchOff` add a switch,
  `getBrightness`/`setBrightness` (0-100) a brightness slider, `isOn` the on/off state. An object
  with `getColorTemp`/`setColorTemp` in kelvin works as it is, also in `section:area`, which
  always uses 2700-6500 K in kelvin; for another range or mireds use `section:colorTemp` directly.
- `cct.mix` keeps the brightness (the sum of both channels) when the colour temperature changes and
  the ratio when the brightness changes; a colour temperature set while off waits for `switchOn`,
  and switching on (also after a wall switch or brightness 0) brings back the last level and
  kelvin a poll saw. Commands go out at least 50 ms apart.
- A set outside `min`..`max` is clamped; a reading outside is shown as it is.
- opts: `min` (2700), `max` (6500), `step` (50), `unit` (`"kelvin"` or `"mired"`), `icon`,
  `disabled`, `span`, `size`, `color`.

### Media player (MusicCast or any player)

`:player(id, label, src, opts)` shows the cover art, title and artist, previous / play-pause / next,
mute, power and a volume slider. `src` is a MusicCast device, or a table of functions for any other player.

```lua
local mc = Plugin.getPlugin("@vclu/musiccast")
local salon = mc:create({ id = "salon", ip = "192.168.1.50", name = "Salon" })

:section('Muzyka', 'music-note-beamed')
  :player('salon', 'Salon', salon)
  -- any other player: getState is required, the rest optional (a missing one hides its button)
  :player('radio', 'Kuchnia', {
      getState = function()
        return { playing = radio:isPlaying(), title = radio:station(), volume = radio:volume(),
                 power = radio:isOn(), online = radio:isOnline() }
      end,
      play = function() radio:play() end,
      pause = function() radio:pause() end,
      setVolume = function(p) radio:setVolume(p) end,   -- 0..100
  }, { icon = 'broadcast' })
```

- **getState** returns `{ playing, title, artist, album, artwork, volume (0-100), muted, power, online }`;
  every field may be nil. `power = false` shows "wyłączony", `online = false` "offline".
- **Functions:** `play`, `pause`, `next`, `previous`, `setVolume(percent)`, `setMute(bool)`, `on`, `off`
  (power needs both). The volume is checked to be 0-100 before `setVolume` is called.
- **Artwork** must be an absolute `http://` or `https://` URL or `media:<name>`; anything else is dropped. The URL comes
  from the device (through the plugin) and each viewer's browser fetches it itself; vCLU does not proxy
  it, so it loads only inside the house (LAN). From outside (or on an https page with an http URL) the
  tile shows a note icon instead. MusicCast gives the artwork from plugin version 0.2.0.
- **MusicCast actions are asynchronous:** the action returns success at once and the tile follows on the
  next poll. The plugin updates its cached state right after the receiver accepts a command; a
  receiver that does not answer shows on the next poll (offline, or the state unchanged).
- The tile is two columns wide (full width on a phone); `span` changes it. opts: `icon`, `disabled`,
  `span`, `size`, `color`.

### Pictures from the media library (media:)

A picture is uploaded once (panel → Media, or `vclu_media_upload` with base64 up to 2 MB) and named,
e.g. `salon`. Wherever a picture's address goes, write `"media:salon"`: vclu puts its `/media/` address
in the definition. vclu drops the picture's metadata (a phone photo's GPS too), scales it to 2048 px
and keeps one file per content; it never downloads a picture from an address. The colour profile goes
too, so a wide-gamut photo may look slightly paler. A picture is at most 24 megapixels (a 16-bit PNG
about half that, a progressive JPEG about 11 for 4:2:0, as the decoder keeps its coefficients); the
panel scales a larger photo down before sending it, an agent sends at most 2048 px.

```lua
Dashboard.new('dom')
  :theme({ wallpaper = 'media:tlo' })                  -- media:, a /path or https:// only
  :section('Pokoje', 'house')
    :image('salon', 'Salon', 'media:salon', { height = 200 })
    :image('ogrod', 'Ogród', function()                -- a function may return media: too
        if os.date('*t').hour < 18 then
            return 'media:ogrod_dzien'
        end
        return 'media:ogrod_noc'
    end)
  :build()
```

- A name the library does not have leaves the tile empty and logs one line with the dashboard and
  widget (`no picture media:<name>`); upload it or fix the name. `vclu_media_list` shows each picture's
  `used_in`.
- Renaming a picture (panel, or `vclu_media_update`) keeps its address, but dashboards naming the old
  name must be changed; `vclu_media_update` lists them in `rename_in`.
- `/media/` answers the panel's session and anyone who may open a dashboard that names the picture.
- The phone apps get a picture through the cloud and on the LAN only when a `:remote()` dashboard
  they may open (its `:roles()`, its PIN) names it, and not from a widget with `remote = false`.
  They may ask for a narrower copy with `?w=320`, `640`, `1080` or `2048`; vclu makes the copies at
  upload and counts them in the 200 MB. An app gets at most 2.5 MB: a larger picture (a big PNG) goes
  as its largest copy within that. Per member 60 pictures and 30 MB an hour, per home 300,
  150 MB and 4 at once; above that the app gets 429 for the rest of the hour.

A theme that follows the home (day and night, a mode switch) is a function returning the table.
vclu calls it each time the page or its definition is served, so opening or refreshing the page
shows the new wallpaper, with no Lua reload; an open page keeps its look until it is refreshed.
An error or a value that is not a table opens the page without a theme (one log line).
Everyone who opens the dashboard sees what the theme shows, remote viewers too, so do not colour it
by a state they should not know. The home-screen manifest, read without login, takes the
function's background only for a public dashboard.

```lua
local DAY = { background = '#F2F5F8', wallpaper = 'media:dzien' }
local NIGHT = { background = '#10141A', wallpaper = 'media:noc' }

Dashboard.new('panel')
  :theme(function()
    return _:value("CLU212345678.DOU0001") == 1 and NIGHT or DAY
  end)
```

### Weather forecast

`:forecast(id, label, src, opts)` shows the next days (weekday, icon, max/min, rain in mm and its
chance when there is some) and under them the next hours as a temperature line over rain bars.
`src` is the Weather plugin, or a function returning the same table.

```lua
local weather = Plugin.getPlugin("@vclu/weather")

:section('Pogoda', 'cloud-sun')
  :forecast('fc', 'Prognoza', weather)                       -- 5 days, 24 h
  :forecast('weekend', 'Weekend', weather, { days = 3, hours = 0 })
  -- any other source: a function returning { days, hours } (or nil while there is none)
  :forecast('own', 'Działka', function()
      return {
        days = { { date = '2026-10-23', icon = 'cloud-rain', min = 4.5, max = 11, rain = 3.2, pop = 0.8 } },
        hours = { { at = 1792760400, temp = 7.1, rain = 0.4 } },   -- at: unix seconds
        updated = os.time(),                                         -- optional
      }
    end)
```

- **days:** `{ date = 'YYYY-MM-DD', iconName (or icon), min, max, rain (mm), pop }`; days before
  today in the house's time zone (`datetime.setTimezone`) are dropped, then `opts.days` are shown.
  `pop` (chance of rain) is a fraction 0-1, or a percent when above 1 (`0.7` and `70` both show 70 %).
- **hours:** `{ at, temp, rain }`; `opts.hours` is a count: the current hour and `hours - 1` after it
  (hourly data gives exactly that many points; 3-hour steps cover the same span).
- **updated:** optional unix time of the forecast, shown under the label as "odświeżono HH:MM".
- Temperatures and rain are rounded to one decimal, `pop` becomes a whole percent 0-100. The icon is a Bootstrap
  icon name (letters, digits and `-`); anything else shows a cloud.
- `nil` from the source (the Weather plugin before its first fetch; its first `getForecast()` starts
  fetching every 30 min) shows "brak prognozy"; an error shows the error mark.
- opts: `days` (1-7, default 5), `hours` (0-48, default 24, 0 hides the chart), `unit` (default `°C`),
  `icon` (default `cloud-sun`), `disabled`, `span`, `size`, `color` (the temperature line). Two columns
  wide by default, full width on a phone.

### Table

`:table(id, label, rows, opts)` shows rows from a function, read on every poll, in the columns of
`opts.columns`. A tap on a column header sorts the rows on the page (again: the other way); on a
phone each row is a card with the first column as its title.

```lua
local rooms = {
  { name = 'Salon',   temp = 'CLU220000592.ANA0001', window = 'CLU220000592.DIN0095' },
  { name = 'Kuchnia', temp = 'CLU220000592.ANA0002', window = 'CLU220000592.DIN0096' },
}

:section('Pokoje', 'house')
  :table('rooms', 'Pokoje', function()
      local rows = {}
      for i, r in ipairs(rooms) do
        -- nil (no reading yet) is an empty cell
        local open = _:value(r.window)
        if open ~= nil then open = open == 1 end
        rows[i] = { name = r.name, temp = _:value(r.temp), window = open }
      end
      return rows
    end, {
      columns = {
        { key = 'name', label = 'Pokój' },
        { key = 'temp', label = 'Temperatura', unit = '°C', decimals = 1, align = 'right' },
        { key = 'window', label = 'Okno otwarte' },
      },
      sort = 'temp',
      color = function(row, key)
        local t = tonumber(row.temp)
        if key == 'temp' and t and t < 18 then return 'info' end
      end,
    })
```

- **columns** (required): `{ key, label, unit, decimals (0-6), align = 'left' | 'right' }`; `label`
  defaults to the key. A key a row does not have is an empty cell; keys without a column are not sent.
- **Cells:** a number is rounded to the column's `decimals` with the viewer's decimal separator and
  gets the `unit`; decimal text in a column with `decimals` (a Remote object's value, `"21.5"`;
  not hex such as `"0x1F"` or an exponent) is read as a number;
  `true`/`false` show as ✓ and —; `nil` is empty. A table, a function or another type in a cell
  is the tile's error, as is an error in `rows`; the last rows stay on the tile.
- **sort:** a column key; ascending, empty cells last, equal cells in the order `rows` gave them;
  `desc = true` sorts descending (empty cells still last), and the header arrow starts that way.
  Without `sort` the rows keep their order. **limit** (1-200) keeps the first rows after the sort,
  so `sort = 'power', desc = true, limit = 5` shows the five highest: the server's sort decides
  which rows `limit` keeps, a header tap only reorders those. Text sorts without regard to case and
  with digit runs as numbers (`room 2` before `room 10`); letters outside ASCII in byte order.
  The first 1000 rows are read and sorted (more are cut, logged once), at most 200 are sent, and
  the state line says "10 z 34" when some were cut.
- **rows** must be a list (keys 1..n): a map such as `{ kuchnia = {...} }` or a list with holes is
  the tile's error, as is a row whose fields cannot be read.
- **color:** `function(row, key)` called for every cell shown with the row as `rows` gave it;
  a colour name (`success`, `warning`, `danger`, `info`, `primary`, `accent`), `#hex`, `rgb()`,
  `hsl()`, or nil.
- `nil` or `{}` from `rows` shows "brak danych". opts: `icon` (default `table`), `disabled`, `visible`, `span`,
  `size`. Two columns wide by default, full width on a phone.

### Text input and editable list

`:input(id, label, icon, onSubmit, opts)` is a text field with a send button; `:list(id, label,
getItems, opts)` an editable list. Together they make a small app such as a shopping list:

```lua
local st = persist('zakupy', { items = {}, next = 1 })

:section('Zakupy', 'cart')
  :list('zakupy', 'Lista zakupów', function() return st.items end, {
      onAdd = function(text)
        if #st.items >= 50 then return false, 'Lista jest pełna' end
        local items = st.items
        items[#items + 1] = { id = st.next, label = text }
        st.next = st.next + 1
        st.items = items
      end,
      onToggle = function(id, done)
        for _, it in ipairs(st.items) do if it.id == id then it.done = done end end
        st:save()
      end,
      onDelete = function(id)
        local items = st.items
        for i, it in ipairs(items) do if it.id == id then table.remove(items, i); break end end
        st.items = items
      end,
      onEdit = function(id, text)       -- a tap on the item's text edits it
        for _, it in ipairs(st.items) do if it.id == id then it.label = text end end
        st:save()
      end,
      placeholder = 'Dodaj produkt…', empty = 'Nic do kupienia',
  })
  :input('notatka', 'Notatka dla domowników', 'chat-text', function(text)
      Logger:getShared():info('[NOTATKA] %s', text)
      return 'Wysłano'                   -- a string is a toast
  end, { placeholder = 'Napisz…', maxLength = 140 })
```

- **Text** (onSubmit, onAdd, onEdit): trimmed, control characters as spaces; empty text is not sent, text
  longer than `maxLength` (default 200, at most 1000, counted in characters) is refused by vclu.
  Return `false, 'message'` (or `nil, 'message'`) to refuse: the message shows under the field and
  the text stays; otherwise the field clears. An error in the function shows the same way.
- **getItems** returns `{ { id = string|number, label = string, done = bool?, note = string? }, ... }`,
  read on every poll and after each change; ids must be unique. Done items are struck through,
  in the order given. A bad item or an error is the tile's error.
- **onToggle(id, done)** adds a checkbox, **onDelete(id)** a delete button, **onAdd(text)** a field
  below the items, **onEdit(id, text)** edits an item's text in place (a tap on it; Enter saves,
  Esc cancels; returns as onAdd); without them the list is read-only. The id the page sends must be one
  `getItems()` gives at that moment (compared as text); the function gets it as `getItems` gave it.
- opts: input `placeholder`, `button` (a text button; default a send icon), `maxLength`, `disabled`,
  `visible`, `span`; list `placeholder`, `empty` (default `—`), `icon` (default `list-check`),
  `maxItems` (shown, default 100, the state line counts all), `maxLength`, `disabled`, `visible`,
  `span`. Unknown options fail at the module's line. Not in the header.
- Like a toggle, they act for whoever opens the dashboard: use `:auth('pin')` or `'session'` for
  anything that matters; `remote = 'readonly'` shows them without controls through vclu cloud.

### A CLU's event scheduler (EventScheduler)

`:eventScheduler(id, label, scheduler, opts)` shows the rules of a CLU's event scheduler (Object
Manager's EventScheduler, imported as `RemoteEventScheduler`): each rule with its time and days, a
switch and a delete; adding a rule (time and days); a switch for the whole scheduler. The CLU keeps
the rules and fires its OnEvent at their times; vclu sends every change and reads the list back.

```lua
-- File: modules/dashboards/ogrod.lua
Dashboard.new('ogrod'):auth('session'):remote()
    :section('Ogród', 'flower1')
    :eventScheduler('podlewanie', 'Podlewanie ogrodu', _:get('CLU212345678.SCH0001'))
    :build()
```

- At most 16 rules; a rule has a time and days of the week, no date. A rule the scheduler refuses
  (a bad hour, no day) shows its reason and nothing is sent.
- The rule that has just fired is marked for a minute; a stopped scheduler keeps its rules.
- `remote = 'readonly'` shows the rules without controls through vclu cloud;
  `_:get('CLU212345678.SCH0001'):readonly()` does that for everyone, also for code.
- opts: `span`, `visible`, `disabled`, `remote`. Two columns wide by default, as tall as its rules.
  Unknown options and anything but an event scheduler fail at the module's line. Not in the header,
  not in a plugin's dashboard.
- The myGrenton import places this widget for an `EVENT_SCHEDULER` tile.

### A CLU's week scheduler (Scheduler)

A CLU's scheduler (Object Manager's Scheduler, imported as `RemoteScheduler`) keeps a week plan in
15-minute steps and sets its value from it. `:schedule(id, label, scheduler, opts)` shows and edits
that plan on the same week tile as a calendar's schedule; a switch in the head starts and stops it.

```lua
-- File: modules/dashboards/ogrzewanie.lua
local plan = _:get('CLU212345678.SCH0001'):label(0, 'wył.'):label(1, 'wł.')
Dashboard.new('ogrzewanie'):auth('session'):remote()
    :section('Ogrzewanie', 'thermometer-half')
    :schedule('tydzien', 'Pompa: tydzień', plan)
    :build()
```

- The tile's values are those in the plan with Min and Max; `label(value, name)` names them. Min or
  Max the plan's scale cannot write exactly (a negative Min, Max 100 on some scales) is not offered;
  the tile says so.
- A stretch cleared on the tile gets the scheduler's Min: on a heating plan with Min 0 that is 0 °C.
- A save sends all 7 days (`mo`..`su`, an empty list for a day of Min only); a week missing a day
  is refused, so a day left out is never cleared.
- An edit is written to the CLU only onto the plan it was made on (one changed in myGrenton
  meanwhile is not overwritten), then read back: what the CLU says is shown. The panel shows
  "Saving…" until then, and a warning when the edit was not written (the plan changed on the CLU,
  or the CLU did not answer).
- `remote = 'readonly'` shows the week without controls through vclu cloud;
  `_:get('CLU212345678.SCH0001'):readonly()` does that for everyone, also for code.
- opts: `span`, `visible`, `disabled`, `remote` (no `step`: always 15 minutes).
- The myGrenton import places this widget for a `SCHEDULER` tile, read-only: the plan's format is
  Object Manager's editor's (days from Sunday, 96 quarter-hours), not yet checked on a real CLU.
  Once the tile shows your CLU's plan right, remove `:readonly()` from its `s:schedule` line in
  the imported dashboard to edit it.

### Gauge (arc or bar)

`:gauge(id, label, getValue, opts)` shows a number between `min` and `max` on a 240° arc with the
value in the middle, or with `style = 'bar'` on a horizontal bar with the value at its right.
`thresholds` colour the fill (and the tile) from each value on; `target` draws a marker.

```lua

:section('Energia', 'lightning')
  -- house power against the contracted 11 kW
  :gauge('power', 'Moc domu', function() return _:value('energia/moc_domu') end, {
      min = 0, max = 14, unit = 'kW', decimals = 1,
      thresholds = { { 8, 'warning' }, { 11, 'danger' } },
      target = 11,                       -- or a function, re-read on every poll
  })
  :gauge('tank', 'Zbiornik', function() return _:value('ogrod/zbiornik') end, {
      style = 'bar', unit = '%', icon = 'droplet',
      thresholds = { { 0, 'danger' }, { 20, 'warning' }, { 40, 'success' } },
  })
```

- **getValue:** return a number (a decimal string from a CLU such as `"7.4"` counts); `nil` shows `—`, NaN, an error
  or anything else shows the error mark. A value outside `min..max` is drawn at the end of the
  scale and the number shows it as it is (`128 %`).
- **thresholds:** `{ value, color }` in ascending order; the last one at or below the value
  colours the fill and the tile's icon, `warning` and `danger` make the tile an alarm. Below the
  first threshold the fill is `color` (default the accent). Colours: `accent`, `success`,
  `warning`, `danger`, `info`, `primary`, `#hex`, `rgb()`, `hsl()`.
- **target:** a number or a function returning one (nil hides the marker); the tile's second line says
  "cel 11,0 kW".
- opts: `min` (default 0), `max` (default 100, above `min`), `unit`, `decimals` (0-6), `style`
  (`'arc'` default or `'bar'`), `thresholds`, `target`, `icon` (default `speedometer2`),
  `disabled`, `visible`, `span`, `size`, `color`. Unknown options fail at build.

### Energy flow

`:energy(id, label, opts)` draws PV, the grid, a battery and the home as nodes, with dots moving
along the lines between them: faster and thicker with more power, in the direction it flows.
Each function returns the power now in W (`unit = 'kW'` when it returns kW).

```lua
-- PV from an inverter, the grid from a bidirectional meter at the house's entry
local function watts(path)
  return function() return _:value(path) end
end

:section('Energia', 'lightning-charge')
  :energy('flow', 'Prąd teraz', {
      pv   = watts('solax.power'),          -- AC power of the inverter, 0 or more
      grid = watts('meter.power'),          -- + taken from the grid, - given to it
      today = {
        pv          = watts('solax.today'), -- kWh since midnight
        grid_import = watts('meter.today_import'),
        grid_export = watts('meter.today_export'),
      },
  })
```

- **Signs:** `pv` is 0 or more; `grid` is + taken from the grid and - given to it; `battery` is
  + charging and - discharging. A source counting the other way: `invert = { grid = true }`
  (or `battery = true`).
- **home:** without a function it is `pv + grid - battery`, at least 0. With one (a meter on
  the house's own circuits) the tile shows that, and the lines into the home are scaled to it.
- **Nodes:** a node without its function is left out with its lines (a house without a battery,
  one without PV). `batterySoc` (0-100 %) draws a ring around the battery.
- **today:** kWh numbers under the nodes (`pv`, `grid_import`, `grid_export`, `home`), rounded
  to 0.1.
- A function that fails, or returns something that is not a number (a decimal string counts,
  `"1,5"` too), shows "—" on its node; the rest of the tile stays. `nil` is no reading: "—" as
  well. PV without a reading (an inverter asleep at night) counts as 0 in the home's balance;
  grid or battery without one, or any source that fails, makes a home from the balance "—".
- A line under 10 W has no dots. With reduced motion in the system settings the dots stop and
  an arrow shows the direction.
- opts: `pv`, `grid`, `battery`, `batterySoc`, `home`, `unit` (`'W'` or `'kW'`), `invert`,
  `today`, `icon` (default `lightning-charge`), `disabled`, `span`. Two columns wide by default,
  full width on a phone.

### Scene (a drawing of your own)

`:scene(id, label, draw, opts)` adds a widget you draw yourself: shapes, symbols, theme colours,
animations and taps described as data (`docs/scene-contract.md`), which the panel and the apps draw
and animate on their own. `draw(s)` builds the scene once (at a reload, in a dynamic dashboard once
per period); `values()` is read on every poll and only its variables travel; `actions` run what a
tap or a drag asks for.

```lua
local th   = _:get('CLU212345678.THE0001')
local lamp = _:get('CLU212345678.DOU0012')

:section('Salon', 'house')
  :scene('salon', 'Salon', function(s)
      s:size(400, 220)
      s:i18n{ en = { ['Nastawa'] = 'Set point', ['W pokoju %.1f °C'] = 'Room %.1f °C',
                     ['Lampa, włączona'] = 'Lamp, on', ['Lampa, wyłączona'] = 'Lamp, off' } }

      -- a dial: drag around its centre from 16 to 26 °C in steps of 0.5
      s:group{ x = 110, y = 110, drag = { bind = 'setpoint', action = 'set_temp', axis = 'angle',
               angles = { -135, 135 }, range = { 16, 26 }, step = 0.5, area = { -100, -100, 200, 200 },
               label = 'Nastawa', value = '%.1f °C' } }
        :ellipse{ rx = 92, fill = '$surface2', stroke = '$border' }
        :ellipse{ rx = 74, sw = 9, cap = 'round', stroke = '$accent',
                  arc = { -135, Draw.bind('setpoint', { range = { 16, 26 }, to = { -135, 135 }, tween = 120 }) } }
        :text{ y = -2, size = 34, weight = 700, text = Draw.bind('setpoint', { format = '%.1f°' }) }
        :text{ y = 30, size = 11, fill = '$text2', text = Draw.bind('room', { format = 'W pokoju %.1f °C' }) }

      -- a round button that pulses while the lamp is on
      s:group{ x = 300, y = 110, press = 0.9, tap = { action = 'lamp', area = { -40, -40, 80, 80 },
               state = Draw.bind('lamp'),
               label = Draw.bind('lamp', { map = { [true] = 'Lampa, włączona', [false] = 'Lampa, wyłączona' } }) } }
        :ellipse{ rx = 38, fill = Draw.bind('lamp', { map = { [true] = '$accent', [false] = '$raised' }, tween = 250 }) }
        :icon{ name = 'bulb', size = 30, fill = Draw.bind('lamp', { map = { [true] = '$onAccent', [false] = '$text' } }) }
  end, {
      values = function()
        return { setpoint = th:getTarget(), room = th:getValue(), lamp = lamp:getValue() == 1 }
      end,
      actions = {
        set_temp = function(v) th:setSetpoint(v) end,   -- v is within 16..26: vclu refuses others
        lamp     = function() lamp:switch() end,
      },
  })
```

- **Nodes:** `s:rect{}`, `s:ellipse{}`, `s:path{ d = 'M0 0 L10 10' }`, `s:text{}`, `s:icon{}`,
  `s:image{ href = 'media:plan' }`, `s:use{ symbol = ... }`; `s:group{}` returns the group, whose
  same methods add its children (`local g = s:group{ x = 10 }; g:rect{ ... }`). The keys are the
  contract's (`x`, `y`, `w`, `h`, `fill`, `stroke`, `sw`, `opacity`, `show`, `z`, `clip`, `behave`, ...).
- **Colours:** `#rrggbb`, `#rrggbbaa` or a theme token (`$accent`, `$text`, `$surface/80`) that
  follows the app's light or dark theme; gradients as `{ linear = { x0, y0, x1, y1 }, stops = { { 0, c0 }, { 1, c1 } } }`.
- **Bindings:** `Draw.bind(variable, { map = ... | range = ..., to = ... | colors = ... | format = ..., tween = ms })`.
  Logic stays in `values()`: a binding only maps a value, it never computes.
- **Symbols:** `local mcb = s:symbol('mcb')` draws once, `s:use{ symbol = 'mcb', x = 20, params = { state = 'mcb5', name = 'Obwód 5' } }`
  places it; inside, `{ p = 'name' }` is a parameter and `Draw.bind('$state')` the variable `params.state` names.
- **Behaviours** (the client animates them): `behave = { type = 'sway' | 'wander' | 'school' | 'emit' | 'spin' | 'pulse', ... }`;
  `flow = { speed = ... }` moves dashes along a stroke.
- **Taps and drags** need a `label` (screen readers say it) and, on a group, an `area`. An action
  gets the value a region sends: a drag's within its `range`, a tap's own `arg`; vclu refuses
  others. `remote = 'readonly'` and `remote = { confirm = true }` work as on other widgets.
- **Strings** are Polish; `s:i18n{ en = { ... } }` gives the English the apps show.
- **Mistakes** (an unknown key, a region without a label, a colour that is not one, more than 2000
  nodes) do not stop the module: the tile shows the error with the line of the node, the log has
  it once, the rest of the dashboard works.
- opts: `values`, `actions`, `icon` (a client too old for scenes shows the label on a plain tile with it),
  `visible`, `span`, `size`, `remote`. Not in plugins' dashboards: a plugin defines a widget type instead and places it with `:widget` (below).

### A widget from a plugin or a module (section:widget)

A plugin defines a scene widget with `plugin:widget(name, spec)`; you place it on your own dashboard
with `:widget("<plugin>.<name>", id, label, options, opts)`. The widget checks `options` at your line
(an unknown, missing or wrong one stops the module with the line and the valid names).

```lua
local lamp = _:get('CLU212345678.DOU0012')

Dashboard.new('dom'):section('Salon', 'house')
  :widget('aquarium.aquarium', 'akwa', 'Akwarium', {
      temp  = _:get('CLU212345678.ONE0001'),  -- a "value" option: a function, an object with getValue, or a constant
      light = lamp,                           -- an "object" option: the plugin reads it, never writes it
      fish  = { { color = '#3fa9f5', count = 8 } },
  }, {
      -- the plugin marks toggle_light as yours ("user"): your function acts on the house
      actions = { toggle_light = function() lamp:switch() end },
      remote = { confirm = true },
  })
:build()
```

- The type is `<short id>.<name>`, the short id being the part of the plugin's id after the slash
  (`@vclu/aquarium` → `aquarium`); when two installed plugins share it, write the full one,
  `'@vclu/aquarium.aquarium'`.
- `opts.actions` is yours: a name there runs your function instead of the plugin's. An action the
  plugin marks `"user"` must be mapped, or the module stops at the line. A mapped function checks
  `value` itself: the plugin's scene decides what a tap or drag sends.
- A plugin that is not running (turned off, suspended, uninstalled) leaves the tile with an error; the
  module loads and the rest of the dashboard works. Started again, the tile draws again.
- A module defines a type of its own the same way: `Draw.widget('dom.kafel', spec)` and
  `:widget('dom.kafel', ...)`. A module's type goes before a plugin's of the same name.

The plugin's side:

```lua
plugin:widget('aquarium', {
    options = {
        temp  = { type = 'value' },
        light = { type = 'object' },
        water = { type = 'color', default = '#2f8f86' },
        fish  = { type = 'list' },
    },
    draw = function(s, o, given)              -- once per definition
        s:size(400, 240)
        s:rect{ w = 400, h = 240, fill = o.water }
        if given.temp then                    -- o.temp is nil until the CLU first reports
            s:text{ x = 20, y = 24, align = 'left', text = Draw.bind('temp', { format = '%.1f °C' }) }
        end
        s:group{ x = 374, y = 25, tap = { action = 'toggle_light', area = { -18, -18, 36, 36 },
                 label = Draw.bind('light', { map = { [true] = 'Światło, włączone', [false] = 'Światło, wyłączone' } }) } }
          :icon{ name = 'bulb', fill = '$text' }
    end,
    values = function(o)                      -- every poll
        return { temp = o.temp, light = o.light ~= nil and o.light:getValue() == 1 }
    end,
    actions = {
        feed = function(o, value) feeder:run() end,  -- the plugin's own device
        toggle_light = 'user',                       -- the user maps it to the house
    },
    strings = { en = { ['Światło, włączone'] = 'Light, on', ['Światło, wyłączone'] = 'Light, off' } },
})
```

- Option types: `number`, `numbers` (with `count`), `string`, `color`, `bool`, `list` (plain data),
  `value` (the plugin gets its value of the moment), `object` (the plugin gets it read-only); `required`, `default`.
- `draw(s, o, given)` runs once, often before the CLU's first report, so a `value` option may still
  be nil in `o`; `given.name` is true for every option the user gave. Draw by `given`, read by `o`.
- The plugin's draw, values and actions run on its own time budget; an error shows on the tile with
  the plugin's line and goes to its log once.

A plugin that is an app places its own widget on its own dashboard, so it works right after it is
installed, without a module (`plugin:has("dashboard:widget")` says whether this vclu can):

```lua
local jobs = {}
plugin:widget('lista', {
    options = { rows = { type = 'number', default = 5 } },
    draw = function(s, o) s:size(300, 40 * o.rows) --[[ ... ]] end,
    values = function(o) return { n = #jobs } end,
    actions = { done = function(o, i) table.remove(jobs, i) end },  -- the plugin's own data
})
plugin:dashboard('dzis'):icon('check2-square'):poll(2)
  :section('Dziś', 'check2-square')
    :input('nowe', 'Co trzeba zrobić?', 'plus-lg', function(text) jobs[#jobs + 1] = text end)
    :widget('lista', 'lista', 'Dziś', { rows = 6 })
  :build()
```

- Only the plugin's own types, by name (`'lista'`) or full name (`'@vclu/zadania.lista'`): another
  plugin's or a module's type stops the plugin at its line.
- Nothing that reaches the house: no `object` option, a `value` option is a constant or the
  plugin's function, no `opts.actions`, no type with a `"user"` action. `:scene` is not available.
- Who opens the dashboard stays yours (`Plugin.getPlugin(id):dashboard(id)`, the wizard);
  `readonly`, `confirm`, the PIN and roles apply to the widget's actions as on your dashboards.

### Select widget (dropdown)

Dropdown for choosing from a list of options. Two option formats: plain strings or {value, label}.

```lua
-- Plain strings (value = label)
:select('mode', 'Tryb', 'gear', {'Auto', 'Low', 'Medium', 'High'},
    function() return currentMode end,
    function(v) setMode(v); return "Ustawiono: " .. v end)

-- {value, label} objects
:select('fan', 'Wentylator', 'fan',
    {{value='off', label='Wylaczony'}, {value='low', label='Niski'}, {value='high', label='Wysoki'}},
    function() return 'low' end,
    function(v) setFanSpeed(v) end,
    {span = 2})
```

### Image widget

Displays an image from a URL. Optional auto-refresh (e.g. an IP camera).

```lua
:image('cam', 'Kamera front', 'http://192.168.1.100/snapshot.jpg',
    {refresh = 10, height = 200})  -- refresh every 10s, height 200px

-- The URL can also be a function (dynamic):
:image('weather', 'Mapa pogody', function() return getWeatherMapUrl() end)
```

### Framed page (a Grafana panel)

Shows another page in a tile: a Grafana panel, a device's own page. The viewer's browser
loads it from the address, vclu does not. It stays at home: vclu cloud never carries the tile
or its address, so remote viewers and the apps do not see it. The page
runs in a sandbox (scripts and forms, no navigation of the dashboard). A page that refuses to
be framed, or an `http://` page in a panel served over https, leaves the label and an "Open"
link. A page of vclu itself (another dashboard on the same address) runs without its
rights and does not load: give it a `:link` instead. A plugin's dashboard cannot have one.

```lua
:frame('grafana', 'Zużycie prądu',
    'http://192.168.0.20:3000/d-solo/energy?orgId=1&panelId=2&theme=dark',
    {aspect = '16:9', fullscreen = true, span = 2})
:frame('router', 'Router', 'https://router.lan/', {height = 400})
```

Grafana frames a panel only with `allow_embedding = true` in `grafana.ini` (and anonymous
access or a session in the same browser); the "Share → Embed" link of a panel is the address.

### Camera: snapshot, quick view and streams

`Camera.register` keeps a camera's credentials in vCLU: dashboards get its snapshot through
`/api/camera/<id>/snapshot` (cached 3 s for every viewer), also through vclu cloud for a
camera an image widget of a remote dashboard shows. A double click (double tap) on an image
widget showing a camera opens a quick view: fresh snapshots full screen, about 2 per second at
home and 1 per second through the cloud for 2 minutes at a time: then the view pauses, and vCLU
gives that person fresh snapshots again after 30 s without asking for them.

`streams` lists the camera's RTSP streams (name = URL without credentials). The apps play them
at home, from the camera itself: vCLU only hands their address to the apps' LAN listener, for a
camera on a dashboard the person sees (after its PIN). Video never goes through vCLU or the
cloud; away from home the apps show the quick view.

```lua
-- Hikvision: channel x01 is the main stream (full resolution), x02 the substream, x03 a third
Camera.register('brama', {
    url = 'http://192.168.0.203/ISAPI/Streaming/channels/102/picture', auth = 'digest',
    username = 'view', password = 'secret',
    streams = {
        main = 'rtsp://192.168.0.203:554/Streaming/channels/101',
        sub  = 'rtsp://192.168.0.203:554/Streaming/channels/102',
    },
})

-- Dahua: subtype=0 main, subtype=1 substream, subtype=2 third; separate credentials for the streams
Camera.register('ogrod', {
    url = 'http://192.168.0.204/cgi-bin/snapshot.cgi?channel=1', auth = 'digest',
    username = 'admin', password = 'secret',
    streamUsername = 'view', streamPassword = 'view-only',
    streams = {
        main  = 'rtsp://192.168.0.204:554/cam/realmonitor?channel=1&subtype=0',
        sub   = 'rtsp://192.168.0.204:554/cam/realmonitor?channel=1&subtype=1',
        third = 'rtsp://192.168.0.204:554/cam/realmonitor?channel=1&subtype=2',
    },
})

Dashboard.new('kamery'):name('Kamery'):icon('camera-video')
    :section('Wejście', 'camera-video')
    :image('brama', 'Brama', Camera.snapshotUrl('brama'), {refresh = 5})
    -- a URL that is not Camera.snapshotUrl but shows a registered camera names it with
    -- {camera = 'id'}; {camera = false} keeps a camera's widget a plain picture
    :image('ogrod', 'Ogród', Camera.snapshotUrl('ogrod'), {refresh = 10})
    :build()
```

- Give the streams a **view-only camera user**: their address with its password reaches every
  phone that plays them. `streamUsername`/`streamPassword` default to `username`/`password`.
- Stream names are `[a-z0-9_]`, up to 16 characters. The apps know `main` (full resolution),
  `sub` (substream: the better default on phones) and `third`; others show by their name.
- The image widget's definition carries `camera` and, with streams, `streams` (their names, in
  the order main, sub, third, then the rest by name).
- vCLU does not verify a camera's TLS certificate (cameras usually have self-signed ones):
  an `https://` snapshot URL is encrypted, but the camera is not authenticated.
- The camera's password is in the module's code, so whoever reads the modules (Dev Mode
  tools included) sees it. Give vCLU a camera user that only views.

### Group label (label/separator)

Visual separator in a section — spans the full width of the grid.

```lua
:section('Sterowanie', 'sliders')
    :group('Oswietlenie', 'lamp')
    :toggle('main', 'Glowne', 'lightbulb', ...)
    :toggle('led', 'LED', 'lamp', ...)
    :group('Niebezpieczne')
    :button('reset', 'Reset', 'power', fn, {confirm = "Czy na pewno?", color = 'danger'})
```

### Confirm na przycisku

The `confirm` option on a button shows a confirmation dialog before executing.

```lua
:button('reset', 'Resetuj system', 'power',
    function() doReset(); return "Zresetowano" end,
    {confirm = "Czy na pewno chcesz zresetowac?", color = 'danger'})
```

### Press and hold (hold)

`hold = true` (800 ms) or a time in ms (300-5000) on a `button` or a `toggle`: the action runs
only after the tile is pressed that long (mouse, touch, or Enter/Space held); a ring fills around
the icon, releasing early or sliding off cancels, a tap only shows "Przytrzymaj". Use it instead of
`confirm` where a stray tap must not do anything (a gate, a door lock, a boiler); `hold` and
`confirm` together fail the build. The page sends `held: true` with the action and the server
refuses the action without it. That stops a stray tap and a naive script calling the API, not
someone sending the flag on purpose: for that, use `:auth('session')` or `'pin'`.

```lua
:button('wicket', 'Furtka', 'door-open', function() furtka:switchOn(1000) end, { hold = true })
:toggle('lock', 'Zamek', 'lock', function() return zamek:getValue() == 1 end,
    function(v) if v then zamek:switchOn() else zamek:switchOff() end end, { hold = 1500 })
```

### Gate (section:gate)

A gate or a door lock: its state on the tile (open in yellow, closed in green, moving in cyan),
Open and Close pressed and held (`hold`, default 800 ms; `hold = false` for a tap), Stop a tap.
`open` is required; without `close` or `stop` their buttons are left out. `state` returns
`"open"`, `"closed"`, `"opening"`, `"closing"`, `"moving"` or nil (no reading). Options:
`open`, `close`, `stop`, `state`, `hold`, `icon` (default `door-closed`), `disabled`, `visible`,
`span`; any other fails the build. A callback may return a string for a toast.

```lua
-- a Grenton relay gives the gate's controller a 1 s pulse; a reed contact on a digital input says closed
local brama = _:get("CLU212345678.DOU0012")
local kontaktron = _:get("CLU212345678.DIN0004")

Dashboard.new('wjazd')
  :name('Wjazd')
  :auth('pin'):pin('2580')
  :section('Wjazd', 'house-door')
  :gate('brama', 'Brama', {
      open = function() brama:switchOn(1000) end,
      -- one button on the controller: the same pulse closes it
      close = function() brama:switchOn(1000) end,
      state = function()
          local v = kontaktron:getValue()
          if v == nil then return nil end
          if v == 1 then
              return 'closed'
          else
              return 'open'
          end
      end,
      hold = 1000,
  })
  :build()
```

### Car dashboard (:car())

A dashboard marked `:car()` is also shown on the car's screen by the vclu apps: a grid of up to
6 large buttons. It stays an ordinary dashboard (listed, opened and tried from the panel as any
other), and its actions go the same way, with the same `:roles()`, `remote = 'readonly'` and
`remote = { confirm = true }`. vclu checks it when the module loads, with the error at your line:

- at most 6 widgets, in one section (no header, floor or area);
- only `toggle`, `button`, `gate` and `cover` (a scene runs from a button); a cover needs `open`;
- no `hold` (a car only taps): a gate needs `hold = false`; no `visible` (the car's grid is fixed);
- no `remote = false` widget and no `:remote({ lan = true })` (a car is away from home); the
  dashboard must be `:remote()`.

A car dashboard may have a remote PIN, as any remote dashboard: `:remote({ pin = true })` with its
own `:pin('1234')` (without it the module does not load). The apps ask for the PIN once, on the phone, and keep it there behind Face ID,
Touch ID or the fingerprint; a tap in the car unlocks it with the phone's check and sends it with
the action. It is never typed in the car, and the dashboards list carries only `pin: true`.

A label over 12 characters is cut in the car: a warning in the log, not an error.

```lua
-- File: modules/dashboards/auto.lua
local brama = _:get("CLU212345678.DOU0012")
local garaz = _:get("CLU212345678.DOU0013")
local ganek = _:get("CLU212345678.DOU0001")

Dashboard.new('auto_tytus')
  :name('Auto Tytusa')
  :icon('car-front')
  :car()                 -- for the car screen; checked when the module loads
  :remote()
  :roles('owner')
  :section('Auto')
    :button('gate_in', 'Brama', 'door-open', function() brama:switchOn(1000) end,
        { remote = { confirm = true } })   -- the car asks first
    :gate('garage', 'Garaż', { open = function() garaz:switchOn(1000) end,
        close = function() garaz:switchOn(1000) end, hold = false })
    :toggle('porch', 'Światło', 'lightbulb',
        function() return ganek:getValue() == 1 end,
        function(on) if on then ganek:switchOn() else ganek:switchOff() end end)
    :button('leaving', 'Wychodzę', 'box-arrow-right', function() wychodze() end)   -- your scene's function
  :build()
```

The apps get the car dashboards in the list of dashboards (`car` and `items`: id, name, icon,
type, `confirm`, `close`, `stop`, `readonly`), through the cloud and on the LAN
(`GET /api/v1/dashboards`); states come from the dashboard's values as on any dashboard.

```lua
-- File: modules/dashboards/auto_brama.lua: the gate keeps its PIN in the car
local brama = _:get("CLU212345678.DOU0012")

Dashboard.new('auto_brama')
  :name('Brama')
  :icon('door-open')
  :car()
  :remote({ pin = true })   -- the apps send the PIN kept on the phone
  :pin('1234')
  :roles('owner')
  :section('Brama')
    :button('gate_in', 'Brama', 'door-open', function() brama:switchOn(1000) end)
  :build()
```

### Toast (notification)

Callbacks (onTap, onToggle, onSet, onSelect) can return a string.
It will be shown as a short notification (toast) on the dashboard.

```lua
:button('movie', 'Tryb Film', 'film', function()
    activateMovieMode()
    return "Movie mode enabled"   -- shows a toast
end)
```

### Chart widget

The `chart` widget displays a chart of data from the Metrics system. The data is fetched
directly by the browser from `/api/metrics/data`, NOT through Lua polling.

```lua
:chart('outside', 'Temp. zewnetrzna', 'salda:outsideAir',
    {unit = '°C', range = '2h', span = 2, color = 'info', fill = true})
-- range: "30m", "2h", "24h", "7d"
-- refresh: seconds (default auto by range: 2h->60s, 24h->300s)
-- fill: true = fill under the line
-- min, max: fixed Y axis limits
```

### Bars widget (per hour or per day)

`section:bars` draws one bar per hour or day of the house's zone (midnight to midnight; a DST day
is 23 or 25 hours). vCLU aggregates the `metric()` samples itself. An hour or day without samples
is a gap, not 0; the newest bar is still filling and is drawn lighter.

Samples are kept 7 days by default, so `range = '30d'` needs `"metrics": {"retentionDays": 31}`
in `.vclu.json` (1-366, read at start). Days before the retention show "brak danych" (no data
kept), not an outage. Disk: a metric sampled every 60 s takes about 25 KB a day, every 10 s
about 200 KB a day (31 days of 20 such metrics: about 125 MB). Backups include `metrics/`, so a
longer retention also makes backups larger.

Daily kWh from a meter that only counts up (SDM120, an inverter's total): `agg = 'delta'` is what
the counter added in each day. A single bad reading (a 0 from a Modbus timeout, a garbage value
far above the trend) adds nothing; a value that stays lower for 3 samples (or an hour) is a reset
or a replaced meter, and the count goes on from it. A rise between two samples in different bars
is split between them by time, so a meter read once an hour still fills every hourly bar; a rise
across a gap longer than one and a half bars (vCLU or the meter was off) is left out.

```lua
-- licznik: any object whose value is the meter's total energy in kWh
metric('energia:dom', function() return licznik:getValue() end, { unit = 'kWh', interval = 60 })

Dashboard.new('energia'):name('Energia'):section('Zużycie', 'lightning')
    :bars('dzien', 'Zużycie dziennie', 'energia:dom', { agg = 'delta', unit = 'kWh', decimals = 1 })
    :bars('godz', 'Ostatnie 24 h', 'energia:dom', { range = '24h', agg = 'delta', unit = 'kWh' })
    :build()
```

PV against consumption: `compare` draws a second bar beside each, with its own label.

```lua
metric('energia:pv', function() return falownik:getValue() end, { unit = 'kWh', interval = 60 })

d:section('Bilans', 'sun')
    :bars('pv', 'Zużycie', 'energia:dom', { range = '30d', agg = 'delta', unit = 'kWh',
        compare = 'energia:pv', compareLabel = 'PV', color = 'warning', span = 2 })
```

Other aggregations: `avg` (default) is the plain mean of the samples in the bar, `sum` their
total (it depends on the sampling interval: use it for counts, not for power), `max` and `min`,
e.g. the warmest hour of each day: `:bars('t', 'Temp. max', 'temp:zewn', { agg = 'max', unit = '°C' })`.
`refresh` is at least 30 s (default 60 s for hours, 300 s for days). The page reads only the
widget's own bars, never the raw metric, also on a public dashboard.

### Sparkline on a status widget

Small chart under the status value. Takes data from Metrics.

```lua
:status('salon', 'Salon', 'thermometer-half',
    function() return r["CLU212345678.ANA4201"]:getValue() end, '°C',
    {spark = 'temp:salon', sparkRange = '2h', color = '#FF6B6B'})
```

### Colour that follows the value (status)

`color` on a status widget (section or header) can be a function. It is called on every poll;
the tile's icon and value take the returned colour (in the header, the icon), and `nil` means
no colour. Other widget types take only a string colour. Keep the
threshold in your own Lua. An error in the function leaves the value and drops the colour
(logged once).

```lua
:status('sms', 'SMS', 'chat-dots', function() return smsLeft end, '',
    {color = function()
        if smsLeft < 20 then return 'danger' end  -- red below 20
    end})
```

### Dashboard dynamiczny (Dashboard.dynamic)

A dashboard that changes depending on the Lua runtime state — time of day,
scene state, global variable values. The builder function is called
on EVERY API request (every ~30s), so the dashboard reacts to changes
without reloading the module.

**Difference vs Dashboard.new()**: `Dashboard.new():build()` builds the dashboard once
when the module loads and is static. `Dashboard.dynamic()` rebuilds the
dashboard live.

```lua
--- Dynamic dashboard: changes by time of day
-- File: modules/dashboards/home.lua

local r = _registry

-- Themes by time of day
local themes = {
    morning   = { accent = '#FF9F43', background = 'linear-gradient(135deg, #1a1a2e, #2d1b3d, #1a1a2e)' },
    afternoon = { accent = '#4ECDC4', background = 'linear-gradient(135deg, #0f2027, #203a43, #2c5364)' },
    evening   = { accent = '#E17055', background = 'linear-gradient(135deg, #1a1a2e, #3d1b1b, #1a1a2e)' },
    night     = { accent = '#6C5CE7', background = 'linear-gradient(135deg, #0a0a1a, #151530, #0a0a1a)' },
}

Dashboard.dynamic('home', function(d)
    local period = Dashboard.timeOfDay()  -- "morning"/"afternoon"/"evening"/"night"

    d:name(period == 'evening' and 'Dobry wieczor' or 'Dzien dobry')
     :icon(period == 'night' and 'moon-stars' or 'sun')
     :columns(3)
     :auth('public')
     :theme(themes[period])

    -- Always visible: temperatures
    d:section('Temperatury', 'thermometer-half')
        :status('salon', 'Salon', 'thermometer-half',
            function() return r["CLU212345678.ANA4201"]:getValue() end, '°C',
            {spark = 'temp:salon', sparkRange = '2h'})

    -- Afternoon/evening: show the office lights
    if period == 'afternoon' or period == 'evening' then
        d:section('Biuro', 'lightbulb')
            :toggle('biuro_led', 'LED', 'lamp',
                function() return r["CLU212345678.DOU3328"]:getValue() == 1 end,
                function(v)
                    if v then r["CLU212345678.DOU3328"]:switchOn()
                    else r["CLU212345678.DOU3328"]:switchOff() end
                end)
    end

    -- Morning: show the overnight temperature chart
    if period == 'morning' then
        d:section('Temperatura w nocy', 'graph-up')
            :chart('night', 'Salon — 24h', 'temp:salon',
                {unit = '°C', range = '24h', span = 3, fill = true})
    end
end)
```

#### Helper functions

```lua
Dashboard.timeOfDay()
-- Returns: "morning" (6-12), "afternoon" (12-17), "evening" (17-22), "night" (22-6)

Dashboard.periodLabel("morning")
-- Returns: "Rano" (in Polish: Rano/Popoludnie/Wieczor/Noc)
```

#### Scene-reactive dashboard

A dashboard can react to any Lua state — e.g. a global variable
set by a scene:

```lua
-- In the scene (modules/scenes/movie.lua):
_G.scene_state = _G.scene_state or {}
_G.scene_state.movie = true

-- In the dashboard:
Dashboard.dynamic('salon', function(d)
    local isMovie = (_G.scene_state or {}).movie == true

    if isMovie then
        d:name('Kino domowe'):icon('film')
         :theme({ accent = '#E17055', background = '#0a0a1a' })
        d:section('Kino', 'film')
            :button('stop', 'Zakoncz film', 'stop-circle', function()
                _G.scene_state.movie = false
            end)
    else
        d:name('Salon'):icon('house')
        d:section('Sterowanie', 'lamp')
            :toggle('light', 'Swiatlo', 'lightbulb', ...)
            :button('movie', 'Film', 'film', function()
                _G.scene_state.movie = true
                -- ... run the scene ...
            end)
    end
end)
```

### Custom CSS (modules/custom.css)

The `modules/custom.css` file lets you override dashboard styles.
Editable through the Lua editor or the MCP draft pipeline.

```css
/* modules/custom.css */
:root {
    --dash-accent: #FF6B6B;
    --dash-bg: #0a0a2e;
}
.dash-widget { border-radius: 20px; }
```

```lua
-- modules/init.lua — ADD THE REQUIRE:
require("dashboards/home")
```

### Convenience methods (use instead of execute/get)

| Module | Methods |
|-------|--------|
| DOUT (switch) | `switchOn(time)`, `switchOff(time)`, `toggle(time)`, `getValue()`, `isOn()` |
| DIN (sensor) | `getValue()`, `isActive()` |
| ANALOG_OUT | `setValue(val)`, `getValue()`, `getPercent()` |
| ANALOG_IN | `getValue()`, `getPercent()` |
| Timer | `start()`, `stop()`, `pause()`, `isRunning()` |

### Theme options

| Key | Description | Example |
|-------|------|---------|
| `accent` | Accent color (buttons, sliders, active toggles) | `'#27C2A8'` |
| `background` | Background color | `'#1a1a2e'` |
| `cardBg` | Card/widget color (use rgba for transparency with a wallpaper) | `'rgba(22,33,62,0.85)'` |
| `text` | Text color | `'#eee'` |
| `wallpaper` | Background wallpaper URL (full screen, cover) | `'/static/img/bg.jpg'` |

### Available icons (Bootstrap Icons)

Dashboards use Bootstrap Icons. The icon name is what follows `bi-`.
Full list: https://icons.getbootstrap.com/

**Smart home — most commonly used:**

| Icon | Name | Use |
|-------|-------|--------|
| house | `house`, `house-door`, `house-fill` | Main dashboard |
| lamp | `lamp`, `lamp-fill`, `lightbulb`, `lightbulb-fill` | Lights |
| sun | `sun`, `sun-fill`, `brightness-high` | Outdoor lights |
| moon | `moon`, `moon-fill`, `moon-stars` | Bedroom, night mode |
| thermometer | `thermometer-half`, `thermometer-high`, `thermometer-low` | Temperature |
| water | `droplet`, `droplet-fill`, `moisture` | Watering, humidity |
| fan | `fan`, `wind` | Ventilation |
| heating | `fire`, `thermometer-sun` | Furnace, heating |
| switch | `toggle-on`, `toggle-off`, `power` | Switches |
| door | `door-open`, `door-closed` | Doors, entrance |
| gate | `box-arrow-up`, `box-arrow-down`, `arrow-up`, `arrow-down` | Blinds, gates |
| garage | `car-front`, `truck` | Garage |
| camera | `camera-video`, `eye`, `shield-check` | Security |
| alarm | `bell`, `bell-fill`, `exclamation-triangle` | Alarm |
| lock | `lock`, `unlock`, `key` | Locks |
| socket | `plug`, `outlet` | Sockets |
| kitchen | `cup-hot`, `cup-hot-fill` | Kitchen |
| music | `music-note`, `volume-up`, `speaker` | Audio |
| film | `film`, `tv`, `display` | Media, home cinema |
| office | `pc-display`, `laptop` | Office |
| garden | `tree`, `flower1`, `flower2` | Garden |
| floors | `layers`, `stack` | Floors, groups |
| clock | `clock`, `alarm`, `stopwatch` | Timers |
| wifi | `wifi`, `broadcast`, `router` | Network |
| robot | `robot`, `cpu` | Automation |
| chart | `graph-up`, `bar-chart`, `activity` | Charts, statistics |
| info | `info-circle`, `question-circle` | Information |
| grid | `grid`, `grid-3x3` | Dashboard |

## Dashboard — wall tablet (full width, home screen)

`:width('full')` lets the tiles fill the screen edge to edge with an 8 px gutter; the default
`'normal'` keeps wide screens centred at 1100 px. `:columns(n)` still sets the column count;
`modules/custom.css` still wins.

```lua
Dashboard.new('hall')
    :name('Przedpokój'):icon('tablet-landscape')
    :width('full')
    :columns(4)
    :theme({ background = '#101418' })  -- also the colour of the status bar and the app's splash
    :section('Światła', 'lightbulb')
    -- ...
    :build()
```

Every dashboard can be added to the home screen and then opens without browser bars (with
`width('full')` in full screen where the system allows it): on an iPad Safari → Share → Add to Home
Screen; on Android Chrome → menu → Add to Home screen (or Install app). The app's name is
`:name()` (a `session` dashboard shows its id until the user logs in). A PIN or session dashboard
asks for the PIN or login once more inside the app; tabs and links to other dashboards stay in the app.

## Dashboard — tab navigation (tabGroup)

Dashboards in the same group show a tab bar at the top.
`:tabGroup(name)` — adds a dashboard to a group. Can be called multiple times.
Groups with 1 dashboard are hidden. Do NOT confuse with `:group()` (a visual label in a section).

```lua
--- 3 dashboards in one group "dom"
Dashboard.new('home')
    :name('Dom'):icon('house'):tabGroup('dom'):build()

Dashboard.new('cameras')
    :name('Kamery'):icon('camera-video'):tabGroup('dom'):build()

Dashboard.new('temperatures')
    :name('Temperatury'):icon('thermometer-half'):tabGroup('dom'):build()

-- Result: each of these dashboards shows at the top:
--   [Dom]  [Kamery]  [Temperatury]
-- Clicking switches to the chosen dashboard.

-- Dashboard in multiple groups:
Dashboard.new('settings')
    :name('Ustawienia'):icon('gear')
    :tabGroup('dom')     -- visible in group "dom"
    :tabGroup('admin')   -- and in group "admin"
    :build()
```

## Grenton Smart Panel (screen drawn by vCLU)

A Smart Panel (on the TF-Bus of a CLU, or a Smart Panel WiFi, which is its own CLU) shows
what a module draws with `require("lib/panel")`. The panel sends its presses (and gestures, proximity,
wake) through its CLU: every button's OnClick is set in Object Manager to call the script `click`
on vCLU with `("<panel or button id>", "btn1")`, and OnLongPress with `"btn1:long"`. The OM import
creates the panel as `RemotePanel` (class 29) with its buttons attached.

```lua
-- modules/panel_biuro/init.lua — one panel = one module
local Panel = require("lib/panel")
local temperatury = require("temperatury")       -- read values from domain modules

Panel.lang("pl")                                 -- the library's own texts in Polish

local zadana = VirtualNumber:new("zadana_biuro", { initial = 21, persist = true })

if not Panel.find("PAN1085") then return nil end -- no OM import of the panel yet

-- a room from expose(..., { area = "Biuro" }) in the house model: lights, the dimmer
-- and the temperature, named as in HomeKit, each with its widget; refilled each time it
-- opens, rows added by hand come after the devices
local biuro = Panel.area("Biuro")
    :number("Zadana", function() return zadana:getValue() end,
        function(v) zadana:setValue(v) end, { step = 0.5, min = 19, max = 22, format = "%.1f" })

-- rows by hand: add() picks the widget by what the object is (switch, dimmer, cover,
-- sensor); a path missing from the registry adds no row, an empty menu is left out
local bramy = Panel.menu("Bramy")
    :gate("Brama", "CLU220000592.DIN0095", { open = 0 }) -- an input wired to "closed"
    :add("Roleta", "CLU220000592.ROL1234")              -- up opens, down closes, OK stops

-- a floor from expose(..., { area = "Salon", floor = "Parter" }): its areas, in this order
-- first; expose(..., { panel = false }) keeps an object off the panel, panel = true puts
-- on one that is left out by default (switches such as the intercom)
local parter = Panel.floor("Parter", { order = { "Wiatrołap", "Hol", "Salon" } })

-- the panel from the OM import by id; this also puts back click(), which the
-- user.lua from Object Manager hides with an empty one
Panel.new("PAN1085")
    :buttons{ tl = "btn1", tr = "btn2", bl = "btn3", br = "btn4" }
    :back("tr")                                   -- back top right, OK below it (the default)
    :home(Panel.menu("Dom", { biuro, bramy, parter })
        :action("Czyszczenie", Panel.cleaning(30)))
    :idle(Panel.idle{ { "Biuro", temperatury.all[1].read, "%.1f" } })
    :sleepAfter(30)                               -- idle screen after 30 s without input
```

The corners mean the same on every page: up and down on the left (`+` and `-` while editing
a value), back top right (`<`) and OK bottom right (`>`). Keep the default so every
panel in a house works alike; the LEDs light the corners that do something. A page type of your own: `Panel.register(name, factory)`, where
a page is `{ draw = function(screen, panel) ... end, keys = { up = { "+" } }, input = function(role, panel) ... end }`
and `screen` has `text(x, y, s, font)`, `textRight`, `textCenter`, `line`, `rule(y)`, `icon(x, y, "temp")`.

What the panel can do (measured on a Smart Panel WiFi): 128 × 64 monochrome; fonts 1-3 are
10, 14 and 28 px high, y is the top; 15 characters per text; Polish letters are replaced
(`ł` → `l`); boxes are not filled, so text never inverts; icons are the `.bmp` files on the
panel's card (`temp`, `fan`, `sun`, `lamp1on`... 64 × 32; `arrups`, `arrdowns` 16 × 16).
Draw only through `lib/panel`: it sends each frame in short spaced messages, one expression
each, which is what the panel's CLU accepts. Do not loop `PANEL:execute(...)` yourself.

Test a panel module in `vclu_draft_test` with `click` steps; the frames are in `clu_calls`:

```json
[{"advance": 1}, {"click": "PAN1085", "input": "btn3"}, {"advance": 1}]
```

## A callback has a time limit

Module code runs on one loop: timers, event handlers, dashboard actions, metric getters and a
module while it loads. One that runs longer than 60 s (an HTTP endpoint handler: 30 s) is
stopped and the rest of vCLU goes on:

```
[RUNTIME] Stopped timer 12 (/opt/vclu/clu/modules/pompa/init.lua:8): ran over the 60s callback time limit: ...
```

- The time includes blocking calls: a synchronous `HTTP:get`, a CLU's answer. Use the async
  HTTP calls and split long work into steps with `after()`.
- `pcall` does not catch the stop, and the rest of that work is lost: also the handlers after
  it in the same event.
- A stopped `every()` keeps its schedule, so a loop in it is stopped again on every tick.
- The Grenton subscription and Object Manager's code (`om.lua`, `user.lua`) have no limit.
- The limit is `lua.callbackTimeoutSeconds` in `.vclu.json`, read at start (negative: none).

## Tokens and passwords stay out of the registry

Keep a token in a local variable of the module. Fields of registry objects, exposed objects,
event payloads, dashboards and logs are read by plugins, by agents and by MQTT/Home Assistant.

```lua
local token = "..."   -- a local: only this module's code sees it

local status = VirtualText:new("BOT_STATUS", { initial = "OK" })
status:expose()       -- the object carries the state, never the token
```

## Directory convention

Put code in modules, not loose files in `modules/`. Read `modules/init.lua`
first and follow the layout that is already there.

```
modules/init.lua           -- entry point, requires everything below
modules/<domain>/init.lua  -- one domain (plugin, device, room): readings,
                           -- metrics, exports, automations; returns a table
modules/<domain>/*.lua     -- more files of the same domain: require("<domain>/file")
modules/dashboards/        -- dashboards (Lua-defined UI), one per domain
modules/scenes/            -- scenes (manual triggers)
modules/helpers/           -- helper functions shared by domains
```

A dashboard only draws. It reads from its domain module, not from the plugin
directly, so the dashboard and every export (InfluxDB, Home Assistant) show the
same values:

```lua
-- modules/pogoda/init.lua
local weather = Plugin.getPlugin("@vclu/weather")
if not weather then return nil end

local M = {}
function M.temp()
    local d = weather:getData()
    return d.ready and d.temp or nil
end
metric("pogoda:temp", M.temp, { unit = "°C", interval = 600 })
return M
```

```lua
-- modules/dashboards/pogoda.lua
local pogoda = optional("pogoda")
if not pogoda then return end   -- module skipped (no plugin): nothing to draw

Dashboard.new("pogoda"):name("Pogoda"):icon("cloud-sun")
    :header()
    :status("temp", "Temperatura", "thermometer-half", pogoda.temp, "°C")
-- ... sections, then build()
```

`optional(name)` is `require` for a module that may be missing: nil when the module is not
there or returns nothing (a plain `require` then gives `true`, and `pogoda.temp` fails on a
boolean); a module that is there and fails while loading is nil too, with its error in the log.
A dashboard that reads several domain modules takes each with `optional` and leaves out the
sections of the missing ones (`if pogoda then ... end`).

Each file = one module. Name = snake_case.
user.lua and om.lua are OM files — NEVER modify them, they will be overwritten.

**IMPORTANT**: Flat `modules/*.lua` files load by themselves, alphabetically after
`init.lua`; keep them for short standalone scripts. A `require()` of such a file in `init.lua`
loads it earlier, and it still runs once; what the file returns is what `require()` gets.
Everything in a subdirectory loads only through a `require()` in `modules/init.lua`, and
`require("<domain>")` loads `modules/<domain>/init.lua`. Never put `modules/<name>.lua` next to
`modules/<name>/`: `require("<name>")` finds the flat file first. Do not name a file like a
runtime module (`Timer`, `TypeMap`, `string`...): it runs, but `require()` of that name keeps
the runtime module.

```lua
-- modules/init.lua (example)
require("pogoda")              -- modules/pogoda/init.lua
require("scenes/salon_movie")
require("automations/motion_kitchen")
require("dashboards/pogoda")
require("dashboards/home")
```
