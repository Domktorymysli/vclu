### Dashboards

- **A dashboard with a PIN asks for it in the panel too** - in a module, `:pin('1234')` without `:auth(...)` now also asks for the PIN on the home network (before, the panel opened it without one unless `:auth('pin')` was set). `:auth('public')` or `:auth('session')` in the chain stays as given, so a panel left open on purpose with a PIN only for the apps keeps working. A plugin's dashboard keeps its own rules ([#517](https://github.com/Domktorymysli/vclu/issues/517)).
- **`remote({ pin = true })` without `:pin()` is an error when the module loads** - before, such a dashboard silently never reached the apps or the car; now the module stops at that line, so add the PIN or drop `pin = true` before updating. A dynamic dashboard refused this way is logged and left out alone; the other dashboards are listed as before ([#517](https://github.com/Domktorymysli/vclu/issues/517)).

### Notifications

- **The admins' push has an id of its own** - a notification sent to a list of people (`Cloud.notify{ to = {...} }`) on a route with both `push` and `push:admins` goes out as two pushes; the admins' one now carries `<id>:admins`, so its buttons work for the admins as well ([#518](https://github.com/Domktorymysli/vclu/issues/518)).
