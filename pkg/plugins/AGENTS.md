# pkg/plugins: plugin system

## A plugin is a factory, not a configured singleton
The sandbox is keyed by plugin id, so one plugin is one instance. No `config` section in the
manifest: the plugin returns an object with `create(opts)`, and each call makes an independent
instance with its own poller and sensors. Configuration is Lua written by the user or an agent.

## The wizard fills data, the code stays a factory (#247, prototype)
`"form": "form.json"` in plugin.json declares the wizard: `settings` (step 1) and an optional
`devices` list (step 2). The plugin may register `plugin:discover(fn(cfg, done))` to fill the
list and `plugin:moduleCode(fn(cfg, devices))` to propose the `create()` calls (step 3); vclu
writes them to `modules/plugins/<ns>__<id>.lua` only after the user saw the diff. Values are
checked in Go (`form.go`) on save; secret fields go to `plugin_secrets.json`, never to the config,
and reach only their plugin as `plugin:secret(name)`. A plugin's older `config` map is step 1.
Uninstall keeps the module and comments out its require line with `-- off: plugin uninstalled`
(`TurnOffModule`); installing again or the wizard turns it on, a line the user commented stays off.

## Links from the wizard: the core writes, never the plugin (#362)
An `object` field with `bind` (`{"type": "object", "bind": "relay_{id}", "preset": "onoff",
"direction": "to-plugin", "objectTypes": [...]}`, `links.go`) names the plugin's own control or
sensor (`{field}` takes the device row's value); the value is a home path picked in the wizard
(`GET /api/plugins/:id/link-targets`), never filled by discover (`DiscoveredRows` drops it, `readonly`
with `bind` refuses the form). Presets are `onoff`, `percent` (plugin 0..100, home 0..1) and
`fraction` (plugin 0..1, home 0..100); an unknown preset or direction refuses the form as
`ErrNewerVclu`. Inverting a numeric scale is the user's choice per link (`invert` in the save).
The target is any home object of `objectTypes` (a Grenton DOUT, a module's virtual switch, a Modbus
relay), so a field's label says a home object, not a Grenton one; with nothing to pick the wizard
shows a note instead of an empty list, and the plugin works without the link.

Consent: only links the wizard's save confirmed apply. The save stores them on the installed
entry (`InstalledPlugin.Links`, `LinksToStore`: each step confirms its own); the loader's
`setLinks` passes `ConfirmedLinks` of them, those the current form and config still make the
same way (field, object id, preset, direction, target). A field that gets `bind` in an update,
or a changed id or preset, waits for the wizard ("unconfirmed" on the card and in the update
dialog, which reads the new version's form, `Preview.Form`). `PluginBindings:set` gets them after
onInit as the core; `PluginBindings:start()` (main, after `exposeRegistry`) applies them once the
house is loaded, a control made later when it appears (`objectAdded`, made by `plugin:control`
under its own `_id`). `unload.lua` and `PluginSandbox:cleanup` remove them before the plugin's
cleanup runs.

A sensor goes to the home, a control both ways (`initial` the device, `revert`), `to-plugin`
home to a control only. Revert waits `Bind.REVERT_SECONDS` (60 s) for a silent device and reverts
one that settles on another value, with one `[PLUGIN LINK]` line: **a control's setter should
update its getter (and `_notify`) when the device confirms**, else a minute later the home object
goes back. `PluginBindings.refusal` refuses a target that is a plugin's, hidden by expose, read-only
by expose (when written to), or named hidden/read-only on the Access page (its own entry or an
assigned profile's; a default such as `DEFAULT_MQTT` does not count); the save checks it
(`CheckLinkTargets`), each write checks it again and logs a skip. Writes to the home are numbers,
booleans and text, at most `RATE` (30) a minute per link (then "paused", one line, a minute), to
the object at the path now (a replaced registry entry is linked again). bind gets a wrapper of the
home object (`homeSide`), never the object; nothing of PluginBindings is in the sandbox. Tests:
`pkg/lua/plugin_links_test.go`, `pkg/plugins/links_test.go`, `pkg/web/plugin_links_test.go`.

## Category: where the store shows a plugin (#366)
`"category"` in plugin.json and in its entry of plugins.json is one of `devices`, `energy`, `security`,
`notifications`, `dashboards`, `apps`, `tools` (`Categories` in `category.go`), picked by the author;
vclu does not guess it from `tags`. Missing, unknown, differently cased (`"Energy"`) or not a string is
`other`: never a refusal, never logged. The available list takes it from the index; a repository with
only a plugin.json, from that file. The panel's card shows the plugin's namespace as its origin, never
the repository's configured name. The preview answers `writesModule` from the form's `"code": true`
(`null` when the form cannot be read or differs from the index's digest) and `seen.module`; the
install refuses a downloaded module unless `seen.module` is true (`changed_since_preview`).

## Secrets stay out of the registry
A plugin keeps a secret from `plugin:secret` in a local variable. Never in a sensor, an exposed
object, `createObject`, an event or a log line: other plugins, agents over MCP, dashboards and
MQTT/HA read those. The sandbox masks the plugin's secret values (4+ characters) as `***` in
`Logger`, `plugin:log`, `plugin:logSafe` and `print`; anything else it does not catch.

## Apps: a dashboard and actions of the plugin's own
`plugin:dashboard(id)` (id `[a-z0-9_]+`) returns a facade of `Dashboard.new("<shortId>_<id>")`
(`-` in the short id as `_`): the same chain API, auth `"session"` unless the plugin sets `"pin"`.
`build()` refuses an id held by a module's dashboard or another plugin's (`_plugin` on the
builder marks the owner; `Dashboard.API.list()` gives it as `plugin`). Functions the plugin passes
(also inside opts/fns tables) are wrapped: errors go to the plugin's log, once per message, and
back to the page. The raw builder and sections never reach the plugin; `area`, `floor`, `room`,
`covers`, `calendar`, `schedule`, `chart` and `bars` are refused, as they resolve house objects by name; a
camera image on it never reaches remote viewers.

A plugin declares its dashboards in plugin.json: `"dashboards": [{"id": "lista", "name": "Zakupy" | {"pl", "en"},
"description"?: text | {"pl", "en"}}]` (id `[a-z0-9_]{1,64}`, at most 8, unique; a malformed list refuses the
manifest at download and at load, `dashboards.go`). On API 2 `plugin:dashboard(id)` refuses an id not declared
there; API 1 keeps any id. The declared name (Polish first) is the default name.

Who may open a plugin's dashboard is the user's, not the plugin's (the plugin cannot widen its own access
or another plugin's): from plugin code `:auth()` takes only `"session"` or `"pin"`, and `:pin()`, `:remote()`
and `:roles()` (also on a section) are refused with a message naming the module's chain. A module grants it
with the chain of `Dashboard.new`: `Plugin.getPlugin("@vclu/zakupy"):dashboard("lista"):name(...):icon(...)
:auth("session"|"pin"|"public"|"off"):pin("1234"):remote({pin, poll}):roles(...)` (the facade's `dashboard`,
`moduleDashboard` in PluginSandbox.lua, gives `Dashboard._accessBuilder`; widget methods are refused). Each
call applies at once, a new chain replaces the last; a PIN asked for and not given keeps it closed (`"off"`)
and logs an error. `"off"` is not served (404) and not listed. Errors point at the module's line. The grant
lives in `_dashboardAccess[pluginId][declaredId]` (Dashboard.lua), out of a plugin's reach; the builder keeps
the plugin's own choice in `_pluginOwn` and `Dashboard._applyAccess` sets `_name`, `_icon`, `_auth`, `_pin`,
`_remote` and `_off` from both on build, on the plugin's later `:name`/`:auth` and on a grant. A plugin reload
keeps the grant; a Lua reload starts empty and the module grants it again. The builder keeps its state in a
closure (no fields to set or re-aim, `__newindex` refused): holding it is the grant, and a plugin never gets
one (its own `dashboard` is the widget builder, another plugin's facade has none, arguments reach it read-only).
Each call also refuses when any frame on the stack runs in a plugin's environment (`refuseFromPlugin`).

The wizard shows a Dashboards step for a plugin that declares any (also without a form) and then always a
Code step: the step is checked in Go (`CheckDashboardAccess`), kept in the config under `_dashboards` only to
fill the step again (the plugin does not get the key), and the Code step appends `DashboardAccessCode` (values
through `luastr.Quote`) to the plugin's own `moduleCode`, written after the user saw the diff.

`plugin:action(name, {description, params}, fn)` (name `[a-z][a-z0-9_]*`, at most 32): description
a text or `{pl, en}`, params `{p = {type = "string"|"number"|"boolean", description, required}}`.
`PluginSandbox:callAction` checks the params (unknown refused, types exact, strings up to 1000
characters) and answers JSON `{result}` or `{error, code}` with code `not_found`, `invalid` or
`failed`; fn returns a result (text, number, boolean, plain table) or `nil, err`. Secrets are
masked in both. Go reaches them through `actions.go` (`GET /api/plugins/actions`,
`POST /api/plugins/:id/actions/:name`, MCP `vclu_app_actions`/`vclu_app_action`, gated by the
bot's profiles on the plugin id). Cleanup removes the plugin's dashboards and actions.

On API 2 a param in plugin.json's `actions` may also say `"ask": true` (only on a param that is not required, at most 3 per action; vclu 1.15 or newer): it
goes to the cloud's list as `AppActionParam.ask`, and voice asks for it once when a command did not
say it. Voice asks with its description up to the first comma, so the part after the comma says
what happens without it (`"godzina początku, bez niej cały dzień"`).

`plugin:widget(name, spec)` (#228, decision 0003's addendum) defines a scene widget the user places on a
dashboard of theirs with `section:widget("<shortId>.<name>", id, label, options, opts)`; the type is
`<plugin id>.<name>` (`Draw._registerPlugin`, `api.widget` in PluginSandbox.lua), so a plugin never names a
core type or another plugin's, and a short id (the part after the slash) two plugins share makes the short
name an error naming both. A name is defined once while the plugin runs (a second call is refused).
The core checks the user's options against `spec.options` at the user's line. The plugin's `draw(s, o)`,
`values(o)` and `actions[name](o, value)` are wrapped like its dashboard's functions (dead check, errors
masked and logged once, string results masked) and run on its budget. In `o` a `value` option is its value
of the moment and an `object` option what `toPlugin` gives (a home object read-only, so a CLU request
needs `clu`; another plugin's object refused). The plugin writes to no home object through a widget: an
action it marks `"user"` is mapped by the user in `opts.actions`, which runs as the module's code in place
of the plugin's. Cleanup removes its types (`Draw._unregisterPlugin`); a placed tile then shows that the
type is not available. The sandbox gives `Draw.bind` only. Tests: `pkg/lua/plugin_widget_test.go`.

On its own dashboard a plugin places its own types (#481): `:widget(name, id, label, options, opts)` with
the short name (`"lista"`) or the full one (`"@ns/zadania.lista"`, `"zadania.lista"`). `Draw._placed` sees
`_plugin` on the builder and `ownType` resolves only `pluginTypes["<plugin id>.<name>"]` of that plugin,
defined before it is placed (a module's type of the same name never stands in, also for a plugin id
without a namespace). Refused at the plugin's line: another plugin's or a module's type, a type with a
`"user"` action (no module maps it), `opts.actions`, an `object` option and a `value` option that is not
a constant or a function (functions are wrapped as every callback of the dashboard). `:scene` stays
refused; `plugin:has("dashboard:widget")` says the vclu has this. Who opens the dashboard stays the
user's grant; `readonly`/`confirm` in `opts.remote` only narrow. Tests: `pkg/lua/plugin_own_widget_test.go`.

Which actions the cloud may call is the user's too: a module grants them with
`Plugin.getPlugin(id):action("*" | names...):remote()`, `:remote(false)`, `:roles(...)` and `:pin(p)` (a name wins
over `"*"`; `moduleAction` in PluginSandbox.lua, refused from a plugin; `"*"` only where plugin.json declares
actions, so one a new version adds waits for permission; a plugin on API 1 gives a module its instance, not
the facade, so none of its actions reaches the cloud). Calendars with `:remote()` join the same list as
`calendar/<id>` (`Calendar._remoteActions`, run by `Calendar._callRemote`; `cmd/vclu/cloud.go` dispatches on
`proto.CalendarActions`). The cloud gets one answer, `forbidden`, for an action
that is missing or not granted. The PIN is checked by `Cloud._checkPin`, the same check and lock as a device's, before the
confirmation; a named grant without `:pin` overrides a `"*"` grant with one (the name wins whole). The wizard shows an Actions step
for a plugin that declares any (one marked "waits" when its permission is not allowed yet): checked in Go
(`CheckActionAccess`, `action_access.go`), kept under `_actions` only to fill the step again (the plugin
does not get the key), and the Code step appends `ActionAccessCode` after the dashboards' block: `"*"`
first, then each action that differs from it (`"*"` is written even when every listed one stays home: it stands for later ones), nothing when none is reachable.

## Sensor ids are global
Ids of sensors and controls are flat across the whole of vCLU. Derive them from the instance's
options and refuse a duplicate with an error in the log instead of replacing another instance's.

## What the sandbox gives
`pkg/lua/runtime/core/PluginSandbox.lua` builds the environment from an allow-list: no
`setmetatable`, `require`, `io`, `debug`, `HTTP` or `MQTT`; `os` is a safe subset. Nothing a plugin
can reach is a shared mutable table: `string`, `table` and `math` are its own copies, `Logger`,
`JSON` and expose handles are facades bound to the real object, its own instance is a proxy
(identity fields read-only, sandbox hidden), and other plugins and registry objects are read-only
proxies whose only callable methods are reads (`get`, `getX`, `isX`, `hasX`), `pairs` included;
their `_` fields are hidden. A read that would ask a CLU (`RemoteObject:get(index)`, `CLU_REMOTE`)
needs `clu` on API 2 (`PluginSandbox.checkCluRequest`: the proxy's owner, else the plugin on
the stack). On API 2 a plugin's expose handles refuse `:remote`, `:roles`, `:pin` and `:confirm`: the
user's module sets them.
Functions a plugin puts on its instance (`create`, `init`, `get`) get its proxy as `self` also when
the core or a module calls them on the real instance. Arguments of those read methods are numbers,
strings and booleans only. Event payloads reach a plugin read-only. Timers, pollers, events, MQTT
subscriptions, exposed objects and the registry entry go through the plugin API and are cleaned up
on disable or reload; after cleanup the API refuses every call, so code still reachable (a sensor a
module kept) starts nothing. A plugin clears only its own timers and exposes only under its id. Methods of
facades (handles, pollers) and proxies refuse a self other than their own; `init`, `cleanup`,
`timers` are the core's. Events a plugin emits start with its prefix: an official plugin's short
id or the id's first word (`sun-position` → `sun:`), any other plugin's full id (`@jan/foo:`). `pkg/lua/plugin_sandbox_escape_test.go` holds the attempts to get out; a
change to the sandbox keeps them failing.

`plugin:mqttSubscribe` holds one subscription per topic on the shared client (the sandbox's
dispatcher) with any number of the plugin's callbacks behind it; it returns a function that
unsubscribes one callback, and the last one releases the topic. API 1's `MQTT:subscribe` still
replaces the topic's callbacks. `plugin:mqttConnected()` and `plugin:onMqttConnection(fn)` (one
callback, `true`/`false` on a change, no call for the state at registration) follow the shared
client: `true` comes with its internal `resubscribed` event, emitted after `connect` once the
stored subscriptions are sent again (modules' `onConnect` keeps its place), `false` with
`disconnect`; cleanup removes the hooks. Tests: `pkg/lua/plugin_mqtt_contract_test.go`.

An HTTP response (`plugin:httpRequest`, API 1's `HTTP:new()`, sync and async) has `status`, `body`,
`headers` (the first value of each) and `cookies`: every cookie it sets by name, parsed in Go, the
last of a repeated name; a cookie that is not valid by RFC 6265 (a non-ASCII value, a name with a space) is left out. Cookies set by a redirect the client followed are not included; a login that
needs them sets `followRedirects = false`: the redirect itself comes back without an error (`ok`
false) and the plugin opens the next address itself. Cookie values are never
logged. Tests: `pkg/lua/http_cookies_test.go`.

## What a module gets of a plugin (API 2)
`PluginSandbox.moduleFacade` (PluginSandbox.lua): `Plugin.getPlugin(id)` and `_:get("@ns/id")` give a
module the plugin's facade, never the instance: the plugin's own methods, the core's `get`, `on`,
`getExposed`, `dashboard` (the access chain), `listSensorsAndControls`, `stats`, and `id`, `name`, `version`;
no other field of the instance (config, sandbox, KV store, timers, its own state; tests read those
through `Plugin._lookup`), and `plugin:kvGet` and the like refuse. What crosses is
the contract one Lua state per plugin keeps (pluginy-2.0 §12): numbers, strings, booleans and plain
tables are copied both ways (depth 32, no cycles); a table with functions (or a metatable) the
plugin hands out is a handle — its methods, its plain fields as copies, never its `_` fields, the
same object always the same handle; a module function the plugin calls runs after it, in order
(`later`), returning nothing; a house object (registry, CLU) reaches the plugin read-only, so a
module gives a path to act on. What a module sets on a handle stays on the handle. A stopped
plugin's facade and handles refuse ("@ns/id: stopped"). An object a plugin exposed under its own
path, or another plugin's object it returns, is that plugin's handle too (`_:get`, `ownerOf`); a
function in an event payload crosses like a method; an error crossing is text by contract (a table
raised by `error()` still crosses as it is until the engine rewrite enforces it); a plugin with 10000 module calls pending
(`LATER_LIMIT`) gets an error. `plugin_boundary_test.go` and `plugin_boundary_fable_test.go` are
the contract.

## Plugin ids
A namespace and a short id are lower case, without `--` or a `-` at either end
(`validPluginID`): the directory and KV file name `ns--id` then belong to one id, also on a
case-insensitive file system. Exposed paths of plugins that would share an MQTT topic or HA
unique_id after its normalization are refused (`ExposedObjects:expose`).

## Time budget
Plugin code shares the one Lua state: `pkg/lua/plugin_budget.go` gives it 2 s of one callback
(10 s at load: the loader wraps init.lua and init in `__go_plugin_budget_loading`), told by the
sandbox's environment, which `PluginSandbox:create` registers and `cleanup` forgets. Three
overruns in 10 min suspend it: `Loader.Suspend` unloads it, `LoadPlugin` and `LoadAllEnabled`
skip it until `Resume` (POST `/api/plugins/:id/resume`); runtime only, a restart clears it.

## Permissions
`plugin.json` declares what a plugin reaches (`manifest.go`), each permission an object with its
parameters, `true` short for one without any where that does not mean "everything", `why` (a
`LocalText`) required for a wide one:
`"permissions": {"internet": {"hosts": ["api.example.com"]}, "lan": {"ports": [80]}, "udp": {"ports": [7000], "broadcast": [7000], "listen": [6667]}, "tcp": {"ports": [23]}, "mqtt": {"subscribe": ["z2m/#"], "publish": ["z2m/+/set"]}, "modbus": true, "clu": {"why": "..."}, "tftp": {"why": "..."}, "serial": {"why": "..."}}`.
Every object decodes with unknown fields refused (`decodeStrict`: a field spelled in another case
or written twice counts as unknown, in dashboards and the form file too); an unknown permission,
field, action field or form field type refuses the plugin as `ErrNewerVclu` (at download and at
load), so a plugin never runs with less than it was written for. `"permissions"` is required on API 2 (`{}` for none);
API 1's top-level `minVcluVersion` refuses it with where it went (`requires`). `requires.vclu` (`>=X.Y.Z`) is checked against `SetVcluVersion`.
Actions are declared in `"actions"` (`ManifestActions`); `plugin:action(name, fn)` takes only a
declared one and its `confirm` is enforced in `PluginSandbox:callAction` (`confirmed`). Names kept
for later: `ReservedPermissions`.
`lan` is HTTP and WebSocket to local addresses, on `lan.ports` (`HTTPManager.SetLAN`,
`dialPolicy.pluginLANPort`; without the list any port but those of another permission),
checked in Go after DNS resolution, including this machine's own networks (`pkg/lua/http_lan.go`),
but never the ports vclu listens on at this machine's addresses (`LuaEngine.SetOwnTCPPorts`, set in
`cmd/vclu` from `ownTCPPorts`, the app's LAN listener included; without it every port of this machine); `mqtt` and `modbus` give the plugin API
and the `Modbus` table. A plugin on API 1 (no `"api"`) asks for all three; on API 2 for what it
declares, nothing without the field (`permissions.go`).

`internet.hosts` (API 2; API 1 reaches any host, outside the grants) lists host names, `*.domain` for
the subdomains (not the domain itself), exact IP addresses, or `["*"]` (with `why`) for any host. A scheme, path, port, user or `*` elsewhere refuses the manifest at download and at load
(`internet.go`). The URL's host name is checked before the request and on every redirect
(`dialPolicy.checkURL`), and again in the dialer: an address that is local after DNS needs `lan`
(and its hosts), any other needs the name on the list. A plugin with `lan` reaches house names
without an internet list: one label or under `.local`, `.lan`, `.home`, `.home.arpa`, `.internal`,
`.localdomain`, `.localhost` (`localName`); any other name off the list is refused before DNS.
On API 2 a Modbus gateway is an IP address or a house name too (`__go_plugin_house_host`). The grant is `{"internet": {"hosts": [...]}}`, the hosts the user
allowed: a new host or `"*"` in an update waits (`pendingInternet`), the ones allowed before keep
working.

What it asks for is not what it gets: `grants` on the installed entry in `.vclu.json` is what the
user allowed, and the plugin gets the part of its request the grants allow. Installing allows
what the confirmation showed and the user accepted: `POST /api/plugins/install` needs `accept` and
`seen` (with `api`) from `GET /api/plugins/preview`, with a session as with an API key, and is
refused without them; an entry without grants (installed by hand, or before
grants existed) is given what its files on disk ask for on the next load, before an update; with
no files on disk it gets none of what the fetched files ask for. An entry absent from a
configuration that lists plugins does not load. A downloaded file is at most 4 MiB, a manifest
lists at most 64. An update that asks for more runs without it, logs it and lists it as `pendingPermissions` in
`GET /api/plugins/installed` until `POST /api/plugins/:id/permissions` allows it (the plugins
page: "Allow", or the shield button for the details).

A grant takes the shape of the permissions (`config.PluginGrants`), is set when its key is present
and can be narrowed, never past plugin.json (`WithinRequest`):
`{"lan": {"hosts": ["192.168.1.20"], "ports": [80]}, "mqtt": {"subscribe": ["shelly/#"], "publish": []}, "modbus": {"hosts": ["192.168.0.9"]}, "clu": {"hosts": [...], "discovery": true}, "actions": ["add"]}`.
No list allows any host or topic, an empty list none. Hosts are checked in the dialer after DNS
(`dialPolicy`), topics in the sandbox's `plugin:mqttSubscribe`/`mqttPublish` (a subscription
must lie inside an allowed filter: `shelly/#` covers `shelly/+/status`, `+` does not cover `#`).
`ValidateGrants` refuses a host that is not an IP or prefix and a malformed filter. On API 1 the
`HTTP`/`HttpClient`/`MQTT` globals pick their own instance, so grants cannot reach them: the
sandbox gives them only while `lan` (`mqtt`) is allowed in full, without lists. An update from
another repository resets grants to what installing gives; without the old files nothing is
allowed until the user does. `POST .../permissions` refuses unknown keys.

`clu`, `tftp` and `serial` (#240) reach a CLU's commands, files on devices and the device
on a port: `Grants()` leaves them out, so neither installing nor recording grants from the files
allows them, only the user in the panel. Their grants are `{"clu": {"hosts": [...], "discovery": false},
"tftp": {"hosts": [...]}, "serial": {"ports": ["/dev/ttyUSB0"]}}`; without `ports` the plugin
opens no port. The handles live in Go (`pkg/lua/plugin_io.go`, `PluginIO`), keyed by plugin id,
which checks the grant again: the plugin's socket and TFTP client refuse this machine's addresses
and anything outside the local network, the socket cannot bind ports vCLU reserved
(`ReserveUDPPorts`), a broadcast goes only to the CLU port (with `clu.hosts` only when `discovery`), where the server drops datagrams from
plugin sockets (`FromPlugin`). Data comes back through `__vclu_plugin_io` on the run loop, queued per
handle so a slow callback does not stop the reader. `PluginSandbox:cleanup` releases everything
the plugin opened; a reload closes all of it.

`udp` (API 2) is UDP to devices on the local network, for protocols such as a split air
conditioner's: granted on install like `lan`, narrowed like `clu` (`{"udp": {"hosts": [...]}}`,
limits `udpHosts`). `plugin:udpSocket` opens the same handle as `grentonSocket` but marked `udp`:
`SendUDP` refuses the CLU ports 1234 and 69 (those need `clu` or `tftp`) and the ports vclu
listens on, sends only to `udp.ports` and broadcasts only to `udp.broadcast` (at most 8, never 1234
or 69), and never with a host list. A port of `udp.listen` (#341, at most 8, also without `ports`)
may be bound with `plugin:udpSocket{port = n}`: that socket hears any host on the local network
within the udp hosts, never this machine (`answer`), and closes when a grant drops its port; a
grant from before listen ports (`HostsGrant.Listen` nil) allows none. A `clu` socket keeps its rules.

`tcp` (API 2) is a TCP client to devices on the local network (a local Tuya socket, telnet):
granted on install like `udp`, narrowed by hosts (limits `tcpHosts`). plugin.json lists the ports in
`"tcp": {"ports": [23]}` (required, at most 8, never a port of another permission). `plugin:tcpConnect` (`pkg/lua/plugin_tcp.go`) connects in the background and
answers through the handle's queue (`connect`, data, `close` with a reason); sends go through a
writer with a time limit. `SetGrant` closes connections a new grant does not allow; `SetTCPTaken`
keeps the MQTT broker vclu uses out of reach. `lib/telnet.lua` is pure Lua over such a connection,
given to plugins as the global `Telnet`.

The grant records the lists of `lan`, `udp`, `tcp`, `mqtt` and the actions (`LANGrant.Ports` or
`AnyPort`, `HostsGrant.Ports`/`.Broadcast`, `MQTTGrant`, `Actions`): `allowedBy` splits them like
internet hosts, what an update adds is pending (and the permission's name with it; actions in
`pendingActions`) and the sandbox gets only the allowed ones. A nil list is a grant from before the
lists were recorded: it allows what plugin.json asks for and `pinGrant` writes it at load. MQTT
filters a grant does not touch at all are new (`splitTopics`, `filterCovers`).

`plugin:websocket` (`pkg/lua/plugin_ws.go`) has no permission of its own: it dials through the
plugin's HTTP `dialPolicy` (internet list, `lan` and its hosts, vclu's own ports refused on this
machine by the same `allowsPort`, #338) and, for a local address, `wsLANPort`: only `lan.ports`
(any without the list, none on this machine's addresses), never a port of another permission or
the MQTT broker's host (on this machine: its port at every address), and gorilla/websocket does TLS after that dial. The handle lives in `PluginIO` like a
`tcp` connection (queue, writer, 16 handles); `HTTPManager.SetOnPolicy` lets a changed `lan` or
internet list close the connections it no longer allows.

`plugin:mqttClient` (`pkg/lua/plugin_mqtt.go`, #341) is a paho client of a broker on the
internet list, also without a permission of its own: TLS only (`mqtts://`, `ssl://`, system CAs,
`PluginIO.mqttRoots` in tests), dialed through the plugin's `dialPolicy` with `noLAN` forced, so
a local address or this machine is refused before and after DNS. `mqttLimitConn` ends a packet
announced over 1 MiB before paho allocates it. It does not reconnect; subscriptions are kept and
sent on connect. `onMessage` gets `(topic, payload, retain)`. `SetOnPolicy` closes it with the WebSockets (`recheckMQTT`).

`plugin:lanSubnets()` (`pkg/lua/lan_subnets.go`, #361) needs `lan` and returns this machine's
private IPv4 networks on interfaces that are up (`{address, prefix}`), without loopback and
containers and VPNs (`pkg/lanif`), so a plugin finds devices by id without guessing a /24.
A token a plugin refreshes itself goes to `kvSet(key, v, {secure = true})`; secrets are the user's.
Only files listed in plugin.json `files` are installed; a module template the user copies by
hand is documentation, not a plugin file.

## Notifications: notify and notifyChannel (#363, decision 0006)
Plain permissions allowed on install like `modbus`; an update adding one waits (`allowedBy`), and
`WithinRequest` drops a grant plugin.json does not ask for. A plugin's sender is always
`plugin:<id>` (`Notify._plugin`, from the sandbox's id) and it names no channel or person; its
channel's id is `<plugin id>:<name>` with a name without `:`, so it never takes another plugin's
routes, and a plugin named `push` offers none (`push:admins` is built in). Where a channel
delivers is the plugin's own config, never the routes. Routes live in Go (`pkg/notify/routes.go`)
and reach Lua only as the page's word per notification; nothing of them is in a plugin's
environment. A plugin using `notify` or `notifyChannel` declares `"requires": {"vclu": ">=1.17.0"}`:
an older vclu refuses the permission. Tests: `pkg/lua/notify_routes_test.go`, `pkg/plugins/notify_permission_test.go`.

## Store pictures (`pictures.go`, `pkg/web/plugin_pictures.go`)
`"screenshots"` of an entry of plugins.json, never of plugin.json: up to 2 of `{file, caption, sha256}`,
read at the index's commit, not at the plugin's tag, so a new picture is no new version. What does not
read (an SVG, a path out of the plugin, no `sha256`) is dropped, never a refusal. The browser asks vclu
(`/api/plugin-pictures/<sha256>`), which serves only pictures of the last available list and checks
size, digest and the first bytes. The panel shows them only on request: the card's Preview button, and
in the first document and each README, before the first `##`.
