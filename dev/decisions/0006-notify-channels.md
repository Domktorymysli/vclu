# 0006: One notification API; channels come from plugins, routes are the user's

- **Status:** proposed
- **Date:** 2026-12-21

## Context

A module sends a push with `Cloud.notify`, the calendar takes a channel of its own, `:maxOn`
calls `Cloud.notify`, and a Telegram message needs the telegram plugin's `:send` in the module's
code. A plugin cannot notify at all (#363). Who gets a notification, and how (the app, Telegram,
an SMS), is decided in each sender's code, so changing it means changing every sender.

Plugins are untrusted. A plugin that sends must not pick who reads it; a plugin that delivers
(Telegram, SMS) holds the people's addresses and sees the text, so it must see only what the user
routed to it.

## Decision

- **Senders call `Notify`, never a channel.** Modules: `Notify.send(title, body)` and the chain
  `Notify.new(title):body():priority():tag():open():actions{}:to():send()`. Plugins:
  `plugin:notify{ title, body, priority, tag, open }` with the `notify` permission. vclu's own
  senders (`system:maxOn`, `calendar:<id>`) and `Cloud.notify` go through the same path. Only a
  module may name people (`:to('admins')`, `:to{'cloud:12', 'contact:mama'}`); a plugin's
  audience is the user's setting for that plugin, the owner by default. A plugin's `tag` is kept
  under `plugin:<id>:` and its `open` is one of its own dashboards, so it cannot replace or point
  at a notification of another sender.
- **A channel is a function a plugin registers.** `plugin:notifyChannel(name, { label, send,
  address = { label, pattern } })` with the `notifyChannel` permission. Its id is
  `<plugin id>:<name>`: another plugin, also one installed later under the same name, never gets
  routes meant for it. `send(msg, address)` gets a fresh `msg = { id, title, body, priority, tag,
  link }` (`link` is the dashboard's path, `/d/<id>`, no buttons) and the address the user set
  for that person on that channel, nothing else; it returns true, or false and why. Push to the
  app is the built-in channel `push`.
- **Routes live in Go, in the data directory** (`workspace/notify-routes.json`, in backups; plugins
  and the MCP draft sandbox never reach them; trusted code, production Lua and a backup, can): people (cloud members, by `cloud:<id>`, and contacts without
  the app, `contact:<id>`), per person the channels for normal and for high priority and an
  address per channel, and per plugin sender the people it reaches. Lua asks Go for a plan per
  notification (`__go_notify_plan`); plugins never reach it. The Powiadomienia page edits it.
- **Defaults keep today's behaviour.** A cloud member without a route gets a push for every
  priority; with no routes at all a notification is the same `notify` message as before (the
  cloud resolves `to`). A contact without channels gets nothing. When every person reached keeps
  push, the push still goes with the sender's `to`, so the cloud's own member list decides; only
  when someone turned push off is the push sent to a list of people.
- **Delivery.** Push is sent at once (so `Notify.send` still answers nil and why without the
  cloud, logged once). Each plugin channel runs in a timer of its own: an error, false, a stopped
  plugin or a time limit is logged and retried once after `RETRY_MS`, other channels go on. An
  address that does not match the channel's pattern is not sent. The core matches the pattern
  outside the plugin's time budget, in one call nothing interrupts, so a pattern starts with `^`
  and has at most 3 of `* + - ?`; a plugin offers at most 4 channels. `send` returns the id when
  at least one channel took it.
- **Topics.** Every notification has a topic: a module's `:topic('dom')` (text without `:`), else
  `general` (also `Cloud.notify`); each plugin's is `plugin:<id>`, whatever it asks (`plugin:notify`
  refuses a `topic` field: one topic per plugin, so a plugin cannot fill the page's bounded list or
  pass for another sender); a calendar's `calendar:<id>`, `:maxOn`'s `system:maxOn`. Go sets a
  plugin's topic again from the sandbox's id. A person may turn topics off (`topicsOff`, none: all);
  high priority is never held by a topic.
- **Mutes** are per topic, for 1, 8, 24 hours or until unmuted, kept with the routes; an ended one is
  ignored and dropped. A muted topic reaches nobody, except high priority from a module or vclu (a
  mute is about noise, and those may be a leak or a pump); a muted plugin is silent entirely, as
  its priority is its own word.
- **Counters** per topic (sent, the last, failed per channel, over the limit, muted; a day and
  7 days) are in Go's memory, in hourly buckets for at most 100 topics; a restart starts them again.
  Lua reports each outcome (`__go_notify_count`).
- **Limits per sender**, counted after the mute and before delivery: a module, each plugin and each vclu sender have
  their own window (modules and vclu: 5 a minute, 30 an hour, as the cloud allows a home;
  plugins: 2 a minute, 10 an hour each and 3 a minute, 20 an hour all together, so plugins cannot
  use up the home's pushes). Over the limit the call answers nil and why.
- **Permissions.** `notify` and `notifyChannel` are plain permissions with an optional `why`,
  allowed on install like `modbus`; an update that adds one waits for the user. An older vclu
  refuses a plugin.json with them as written for a newer one (an unknown permission). Uninstalling
  a plugin forgets its routes: one installed later under the same id starts with no addresses.

## Consequences

The user changes who gets what in one place, and a new channel is a plugin. A channel plugin is
trusted with the text routed to it and the addresses set for it; the panel says so next to the
permission. The cloud still limits pushes per home, so many senders together can hit it. Action
buttons work only in the app; other channels get the text and the link. `Calendar:notify(ch)`
keeps a fixed channel for a module that wants one; a calendar without it now sends its reminders
through `Notify` (`:notify(false)` keeps them silent).
