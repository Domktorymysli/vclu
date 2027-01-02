# pkg/cloud: the vclu cloud client

- The protocol's types are in `pkg/cloud/proto`, a copy of the cloud's own package: change both
  together, the cloud keeps it in step.
- Test against the fake cloud in `client_test.go`, or end to end with the real cloud from
  `../vclu-cloud` (`VCLU_CLOUD_MAIL=log`) and `cloud.url` in `.vclu.json` pointing at it.
- Close codes arrive as `*websocket.CloseError` from the first failed read of `wsConn`; yamux
  sees only an error, so `ended` asks `wsConn.closeCode`, not the stream.
- Pairing and unpairing are refused to API keys (`cloudAdmin` in `pkg/web/handle_web_cloud.go`):
  whoever enters the code attaches the house to their account.
- Notifications: `Cloud.notify` in Lua (`pkg/lua/runtime/core/Cloud.lua`) encodes the protocol's
  `notify`; `Client.Notify` sends it or queues it while the connection is down (10 minutes, 20 at
  most). A pressed button comes back as `notify_action` and runs `Cloud._action` through
  `Options.NotifyAction` (`cmd/vclu/cloud.go`) as the person (`CallAs("remote", "cloud:<id>")`),
  at most once per request id.
- Remote dashboards: the cloud opens one yamux stream per HTTP request; `connect` serves them with
  `Options.Tunnel` (`web.Server.TunnelHandler`, `pkg/web/tunnel.go`), the only place that believes
  `X-Vclu-Actor` / `X-Vclu-Role`. It passes the role to `Dashboard.API.*` as the last argument;
  `:remote()` in `Dashboard.lua` decides what each role gets. Cached dashboard answers are keyed by
  role (`roleKey`). The `dashboards` message comes from `Dashboard.API.remoteList("cloud")` after
  welcome and after every Lua reload (`DashboardsChanged`): never a dashboard with
  `:remote({ lan = true })` (#473), which the tunnel 404s like an unknown one. Tests: `pkg/web/tunnel_test.go`.
  A car dashboard (`:car()`, #468) adds `car` and `items` only when welcome enables `CapCar`
  (`dashboardsMessage`), also on a PIN dashboard with `pin: true` and never the PIN (#510); its
  actions take the PIN as on any PIN dashboard. Lua keeps them inside the cloud's bounds
  (`cmd/vclu/cloud_car_test.go`). A car dashboard with `lan = true` is refused when it builds.
- Actions from phones on a weak signal: `actionId` in the action body makes a repeat return the
  first answer instead of running again, and `check` asks how it went without running anything
  (`pkg/web/action_replay.go`, keyed by `limitKey`, so per person through the cloud). The memory
  dies with the process: `issuedAt` (cap `issued_at`, in vclu's time from the `Date` header, not
  the phone's clock) refuses an action more than 60 s off either way or from before the start,
  also on `/api/v1/cmd` and plugin actions. Tests:
  `pkg/web/action_replay_test.go`, `pkg/web/action_issued_test.go`.
- The app on the LAN: `pkg/web/local.go`. The cloud asks for a token on `proto.PathLocalToken`
  through the tunnel (only `TunnelHandler` serves it); `LocalHandler` serves the remote routes on
  `cloud.localPort` (9443) over TLS with a self-signed certificate (`cloud-local.crt`/`.key` in
  the CLU directory) to `Authorization: Bearer vclu_local_…`. A token counts only while the last
  `members` list (`Options.Members`, kept in `cloud-local.json`) names its person and app, with
  the role from there. Tests: `pkg/web/local_test.go`.
- Remote devices (`objects.go`): `snapshot` comes from `ExposedObjects:remoteList()` through
  `Options.Objects`, on its own goroutine per connection; Lua's `changed()` only calls
  `ObjectsChanged`, which must never block or call Lua (it runs on the Lua loop). A reload holds
  the list (`ObjectsHold` in the pre-reset hook, `ObjectsRelease` after `exposeRegistry()`), so a
  half-loaded list never reaches the cloud. `cmd` runs `Cloud._command` (`Options.Command`) with a
  local deadline; Lua checks the deadline again with `__go_cloud_now_ms`, Go's wall clock, not
  `__go_time_ms`, which tests replace. `cmd` and `notify_action` are at most once per id through
  `replays` (`replay.go`): a repeat waits for the first answer. Tests: `objects_test.go`,
  `pkg/lua/cloud_command_test.go`, `pkg/lua/expose_remote_contract_test.go`.
- Statistics (`metrics.go`): `metric(path, fn, {cloud=true, kind=...})` marks a series in
  `metrics.Collector` (`SetCloud`); `Options.Metrics` is the collector. Only when welcome enables
  `metrics` (the home's flag in the cloud) a goroutine per connection sends complete one-minute
  `Buckets` every `MetricsEvery`, from the cursor in `cloud-metrics.json` (per home id), so the
  backlog follows an outage. The cursor moves only on the matching `metrics_ack`; a series over
  the limit stays put and is skipped for the connection; `rate_limited`/`busy` wait
  `retry_after_s`, `off` stops. Nothing is sent before the clock looks set. The cloud page shows
  `Client.Metrics()`. Tests: `metrics_test.go`, `pkg/metrics/collector_test.go`.
- Automations from the app (protocol section 7b):
  `pkg/web/tunnel_automations.go` serves `proto.PathAutomations` on the tunnel only, offered as
  `CapAutomations` while the home's switch is on (`Options.Automations`; switching it reconnects,
  so hello says it again). Everyone sees all of them; only the author (`X-Vclu-Actor`) changes
  theirs, checked here. With the app off on the Automations page (`automations.app`) the list
  carries `app_off`, put and patch answer `not_allowed` (turning one's own off still works) and
  `cloud:<id>` automations reach nothing (`no_access`); which members may write is the cloud's
  role setting. One by `cloud:<id>` gets the lower of
  the Automations column and what that person reaches from the app (`Cloud._memberLevel`, roles
  from the last members list the local tokens keep, `LocalAccess.MemberRoles`), so it keeps
  running without the cloud and stops when the person leaves; with the LAN listener off no list
  is kept and such automations reach nothing. Devices automations never
  control (gates, locks, alarms, heating, scenes, pulse switches) are `Automations.blocked` in Lua.
  `proto.PathAutomationPhrase` runs the automation waiting for what a member said
  (`pkg/automation/phrase.go`): whoever may not use all its devices gets the answer to an
  unknown phrase, and so does everyone in a home without a members list; keep them the same.
  Tests: `pkg/web/tunnel_automations_test.go`, `pkg/web/tunnel_phrase_test.go`,
  `cmd/vclu/automations_test.go`.
