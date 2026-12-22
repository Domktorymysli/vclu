### Dashboards

- **A dashboard chooses how it reaches the app: at home, through the cloud, or both** - `:remote({ cloud = false })` puts a dashboard in the vclu app only on the home network: the cloud never gets its name, values or actions, a request for it through the cloud is "not found", and a notification that would open it goes without the link. `:remote({ lan = false })` keeps it off the home network: the app reaches it through the cloud also at home. `{ lan = true }` and `{ cloud = true }` say the same the other way round; `:remote()` stays both. PIN, `poll`, `:roles()` and widgets' `remote` work on every way; `{ lan = false, cloud = false }` is an error pointing to `:remote(false)`. A plugin's dashboard takes the same `lan` and `cloud` from the module that grants it. The panel's cloud page marks dashboards "home network only" or "cloud only" ([#473](https://github.com/Domktorymysli/vclu/issues/473)).

### vclu cloud

- **The app at home lists the dashboards itself** - `GET /api/local/dashboards` on the LAN listener gives a member the dashboards their roles reach there, with `lan: true` on those offered only at home (the ping lists `dashboards` in `caps`); `/api/v1/dashboards` for API clients marks them the same and leaves out those with `lan = false` ([#473](https://github.com/Domktorymysli/vclu/issues/473)).
