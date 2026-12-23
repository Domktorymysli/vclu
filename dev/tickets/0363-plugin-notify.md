# #363: One notification API, whatever the channel (push, Telegram, SMS)

- **Type:** feature
- **Area:** plugins
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** `.agents/skills/write-contract-test`
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
Modules, vclu itself and plugins send a notification through one API; whether it reaches a person by a push to the app, Telegram, SMS or another channel is the user's setting, not the sender's code.

## Context
Today each sender picks its channel: modules call `Cloud.notify` (`core/Cloud.lua`, push through vclu cloud), the calendar takes `:notify(fn or obj with :send)` (`core/Calendar.lua`), `:maxOn` calls `Cloud.notify` (`core/OutputGuard.lua`, #460), and a Telegram message needs the telegram plugin's `:send` in the module. The plugin sandbox has no `Cloud`, so a plugin cannot notify at all. Channel plugins exist (telegram in the store; SMS through a Satel module or a phone, #426).

## Design
- **Sending (one API).** `Notify.send(title, body)` and the chain `Notify.new(title):body(text):priority('high'):tag(t):open(dashboardId):actions{...}:send()` in modules; `plugin:notify{title, body, priority, tag, open}` in plugins with a `"notify"` permission. Returns the notification id, or nil and why. The sender never names channels; it may name people only in modules (`:to('admins')`, `:to{'cloud:12'}`), never in plugins.
- **Channels.** Push to the app is built in. A plugin offers a channel with a `"notifyChannel"` permission: `plugin:notifyChannel('telegram', { label = 'Telegram', send = function(msg, address) ... end, address = { label = 'Chat id', pattern = '^-?%d+$' } })`; `msg` is `{ id, title, body, priority, tag, link }` (a link to open the dashboard, no action buttons); `send` returns true or false and why.
- **Routes (the user's setting).** A panel page "Powiadomienia": for each person (members of vclu cloud, and contacts without the app, e.g. a phone number for SMS) which channels get normal and which get high priority, with the address for each channel (Telegram chat id, phone number). Default when nothing is set: push to the owner for every priority (today's behaviour). Plugin senders: which people their notifications go to (owner by default), as #363 asked.
- **Delivery.** A notification goes to each person's channels for its priority; a channel that fails is logged and retried once, others are not held up. Action buttons work in the app only; other channels get the text and a link. Limits as `Cloud.notify` today, per sender (a plugin over them gets an error, others are not affected).
- **Topics.** Every notification has a topic: a module's `:topic('dom')`, else `general`; each plugin's is its own (`plugin:<id>`, the plugin cannot pick one), a calendar's `calendar:<id>`, `:maxOn`'s `system:maxOn`. On the Powiadomienia page each person can turn topics off; high priority is never held by a topic. No groups of people: roles and topics are enough.
- **Counters.** Per topic on the page: sent in the last 24 h and 7 days, the last one, failed deliveries per channel, stopped by the limit or a mute. In memory, from vclu's start.
- **Mute a chatty sender.** A topic can be muted for 1 h, 8 h, 24 h or until unmuted; kept with the routes. A muted plugin is silent entirely; from a muted module or vclu high priority still comes.
- **Existing callers.** `Cloud.notify` stays and goes through the routes (same arguments; its `to` keeps working). `:maxOn` (#460) and the calendar's reminders go through `Notify` with their own sender name; the calendar's `:notify(channel)` keeps working for a module that wants one fixed channel.

## Files
- `pkg/lua/runtime/core/Notify.lua` (new), `Cloud.lua`, `Calendar.lua`, `OutputGuard.lua`
- `pkg/lua/runtime/core/PluginSandbox.lua`, `PluginAPI.lua`
- `pkg/plugins/manifest.go`, `permissions.go`, `grants.go`
- the routes' store and API, the panel page (`web/templates`, `web/static/js`, `web/locales/*.json`)
- the telegram plugin in vclu-plugins: offer its channel (separate PR there)
- docs: `plugins/api.md`, `plugins/permissions.md`, a notifications page

## Acceptance criteria
- [ ] `Notify.send` and the chain in modules; `plugin:notify` with `"notify"` and refused without it; an update adding `notify` or `notifyChannel` waits for the user's consent.
- [ ] A plugin channel registered with `"notifyChannel"` appears on the Powiadomienia page; a person routed to it gets notifications through it; its `send` errors do not stop other channels.
- [ ] Default routes reproduce today's behaviour (push to the owner); `Cloud.notify` callers keep working unchanged.
- [ ] `:maxOn` and calendar reminders go through `Notify`.
- [ ] Plugins cannot name recipients or channels; a channel plugin sees only messages routed to it and only the address set for that person.
- [ ] Without vclu cloud push returns false and logs the reason once; other channels still deliver.
- [ ] Topics turned off per person and mutes (1 h/8 h/24 h/until unmuted) hold normal notifications; high priority from modules and vclu passes; a plugin cannot pick its topic; the page shows counters per topic.
- [ ] Limits per sender; tests for routing, defaults, failures, permissions, limits.
- [ ] `go test ./...` and `go test -race ./...` pass.
- [ ] A changelog entry in `changelog.d/0363-notify.md`.

## Contract impact
Plugin API 2: two new permissions and methods (`notify`, `notifyChannel`); an older vclu refuses a plugin.json with them as written for a newer one. Lua: a new public `Notify`; `Cloud.notify` unchanged for callers. Needs a decision record (dev/decisions) for the channel contract.
