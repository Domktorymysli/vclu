### Lua runtime

- **A calendar's `edit` event says who by name** - `e.by` is the person's name as the calendar widget and history show it (the cloud's members list, else `Cloud.presence()`), `'panel'` for the web panel, the dashboard's name for a PIN page and `nil` for a module's own change, so a module can push "Anna added: Dentist". `e.actor` and `e.origin` are unchanged. The name also goes into the state context (`StateContext.current().name`) ([#298](https://github.com/Domktorymysli/vclu/issues/298)).
