# 0006: One notification API: channels, senders and the routes between them

- **Status:** proposed
- **Date:** 2026-12-21, rewritten 2026-12-24

## Context

A module sends a push with `Cloud.notify`, the calendar takes a channel of its own, `:maxOn`
calls `Cloud.notify`, and a Telegram message needs the telegram plugin's `:send` in the module's
code. A plugin cannot notify at all (#363). Where a notification goes is decided in each sender's
code, so changing it means changing every sender.

The first version of this decision routed by people (cloud members and contacts, each with
channels per priority, an address per channel and topics turned off). That is a matrix a user
and an AI both have to understand before saying where one notification goes. People are dropped:
a recipient is part of a channel.

Lua in vclu is written mostly by AI: the API must be small, the same for every channel, and where
a notification goes must be visible in code and in `vclu_runtime_schema`.

## Decision

- **Three things: channels, senders, routes.** A channel delivers, a sender says something, a
  route connects a sender to channels. Senders never name a channel or a person.
- **A channel** is a name, a label and `send(msg)`. It knows where it delivers: "Telegram:
  rodzina" holds its chat id, "E-mail Tytusa" its address; one recipient more is one channel more.
  - Modules (trusted): `Notify.channel(name, { label, send })`, id `<name>`.
  - Plugins: `plugin:notifyChannel(name, { label, send })` with the `notifyChannel` permission,
    id `<plugin id>:<name>`, so another plugin, also one installed later under the same name,
    never gets routes meant for it; at most 4 a plugin. Where it delivers is the plugin's own
    config (its wizard), not the routes.
  - Built in: `push` (every member of the home in the app) and `push:admins`.
  - `send(msg)` gets a fresh `msg = { id, title, body, priority, tag, link, from }` (`link` is the
    dashboard's path, `/d/<id>`; `from` the sender's id) and returns true, or false and why;
    only `true` counts as delivered (nil is a failure, "send returned no true").
    Action buttons go only with push.
- **A sender** is who speaks:
  - a module: `Notify.send(title, body)` (sender `general`) and the chain
    `Notify.new(title):body():priority():tag():open():actions{}:from(id):send()`; `from` is text
    without `:`;
  - a plugin: `plugin:notify{ title, body, priority, tag, open }` with the `notify` permission; its
    sender is the plugin (`plugin:<id>`), set again from the sandbox's id, whatever it asks; its
    `tag` is kept under `plugin:<id>:` and its `open` is one of its own dashboards;
  - title at most 200 bytes, body 2000: a plugin's longer one is an error; a module's (and
    `Cloud.notify`'s, which took any length before) is cut, with a warning once per sender, so a
    module never fails over a long text;
  - vclu: `system:maxOn`, `calendar:<id>`; `Cloud.notify` is the sender `general`.
- **A route** is a sender's list of channels.
  - In code: `Notify.route(sender, { 'push', 'telegram:rodzina' })`, a module's default.
  - On the Powiadomienia page: one table, senders as rows, channels as columns. A route set
    there wins over the code's; "as in code" puts it back.
  - A route may take a channel for high priority only (`{ 'push', { 'email_tytus', high = true } }`;
    a switch in the table's cell).
  - Routes set on the page live in Go (`workspace/notify-routes.json`, in backups; plugins and the
    MCP draft sandbox never reach it). Lua asks Go for a sender's channels (`__go_notify_plan`).
- **Defaults keep today's behaviour.** A sender with no route sends a push to every member, as
  `Cloud.notify` did; a plugin with no route sends a push to the admins. A route to a channel that
  is not running (its plugin stopped) is kept, counted as failed and logged once.
- **Delivery.** Push is sent at once (so `send` still answers nil and why without the cloud,
  logged once). Each other channel runs in a timer of its own: an error, false, a stopped plugin
  or a time limit is logged and retried once after `RETRY_MS`, other channels go on. `send`
  returns the id when at least one channel took it.
- **Mutes** are per sender, for 1, 8, 24 hours or until unmuted, kept with the routes; an ended one
  is ignored and dropped. A muted sender reaches nobody, high priority included: the user who mutes
  `system:maxOn` asked for silence.
- **Counters** per sender (sent, the last, failed per channel, over the limit, muted, dropped by the route; a day and
  7 days) are in Go's memory, in hourly buckets for at most 100 senders; a restart starts them
  again. Lua reports each outcome (`__go_notify_count`). Each channel shows its last error.
- **Limits per sender**, counted after the mute and before delivery: modules and vclu senders
  5 a minute and 30 an hour each, as the cloud allows a home; plugins 2 a minute and 10 an hour
  each, 3 a minute and 20 an hour all together. Over the limit `send` answers nil and why.
- **What AI sees.** `vclu_runtime_schema` lists channels (id, label, owner), senders seen or
  routed, and the routes in effect (code's and the page's); a draft test reports for each
  notification the channels it would go to, nothing sent.
- **Permissions.** `notify` and `notifyChannel` are plain permissions with an optional `why`,
  allowed on install like `modbus`; an update that adds one waits for the user. An older vclu
  refuses a plugin.json with them as written for a newer one (an unknown permission). Uninstalling
  a plugin drops it from the routes.

## Consequences

The user changes who gets what in one table, and a new channel is a few lines of a module or a
plugin. A channel plugin sees the text routed to it; the panel says so next to the permission.
Sending to one person is a channel for that person, not a feature of notifications. The cloud
still limits pushes per home, so many senders together can hit it. `Calendar:notify(ch)` keeps
a fixed channel for a module that wants one; `:notify(true)` sends its reminders through
`Notify` (sender `calendar:<id>`); a calendar without `:notify` stays silent, as before.

Dropped from the first version: people and contacts, addresses on the page, topics a person turns
off, `:to()` and `:topic()` (now `:from()`).
