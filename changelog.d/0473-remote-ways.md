### Dashboards

- **A dashboard can stay in the app only at home** - `:remote({ lan = true })` puts a dashboard in the vclu app only on the home network: the cloud never gets its name, values or actions, a request for it through the cloud is "not found", and a notification that would open it goes without the link. PIN, `poll`, `:roles()` and widgets' `remote` work as with `:remote()`, which stays both at home and through the cloud. Only `{ lan = true }` is supported for now: `cloud = ...` or `lan = false` is an error at the module's line. A plugin's dashboard takes `lan = true` from the module that grants it. The panel's cloud page marks such dashboards "home network only" ([#473](https://github.com/Domktorymysli/vclu/issues/473)).

### vclu cloud

- **The app at home lists the dashboards itself** - `GET /api/local/dashboards` on the LAN listener gives a member the dashboards their roles reach there, with `lan: true` on those offered only at home (the ping lists `dashboards` in `caps`); `/api/v1/dashboards` for API clients marks them the same ([#473](https://github.com/Domktorymysli/vclu/issues/473)).
- **A notification's `open` takes the dashboard id however it is written** - `Cloud.notify{ open = ... }` trims spaces and reads `'sejf/'`, `'/d/sejf?x=1'` or `' sejf'` as `sejf`, so a home-network-only dashboard is left out whichever form names it; an id that is not a dashboard yet is sent as it is, with a warning in the log ([#473](https://github.com/Domktorymysli/vclu/issues/473)).
