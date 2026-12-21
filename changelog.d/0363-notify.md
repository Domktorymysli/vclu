### Lua runtime

- **One notification API, whatever the channel** - `Notify.send(title, body)` and `Notify.new(title):body():priority('high'):tag():open():actions{}:to():send()` send a notification; who gets it and how (a push to the app, Telegram, an SMS) is set on the new Powiadomienia page, not in the code. With nothing set it is a push to the members, as before. `Cloud.notify` works unchanged and goes the same way, so do `:maxOn`'s notifications and the calendar's reminders; a calendar without `:notify(...)` now sends its reminders this way (`:notify(false)` keeps them silent). Each sender has its own limit: 5 a minute and 30 an hour for modules and vclu, 2 and 10 for each plugin, 3 and 20 for all plugins together ([#363](https://github.com/Domktorymysli/vclu/issues/363)).

### Plugins

- **Plugins can notify and deliver notifications** - `plugin:notify{ title, body, priority, tag, open }` with the `notify` permission sends to the people you pick for that plugin (the owner by default); the plugin never names people or channels. `plugin:notifyChannel(name, { label, send, address })` with the `notifyChannel` permission offers a channel: it gets only the notifications you route to it, with the address you set for that person (a chat id, a phone number). A failed delivery is tried once more and does not hold up other channels. Both permissions are allowed on install; an update asking for one waits for you. An older vclu refuses a plugin that asks for them ([#363](https://github.com/Domktorymysli/vclu/issues/363)).

### Web panel

- **Powiadomienia page** - the home's people from vclu cloud and contacts without the app, which channels each gets for normal and for important notifications, their addresses, and who gets each plugin's notifications. The routes are kept in the data directory and go into backups ([#363](https://github.com/Domktorymysli/vclu/issues/363)).
