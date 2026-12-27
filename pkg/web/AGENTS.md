# pkg/web: web UI and HTTP API

## Live dashboards (`dashboard_live.go`)
- `NotifyStateChanged` runs on the Lua loop for every state change: it only wakes feeds, never
  calls Lua or waits. A feed reads `getValues` from its own goroutine.
- `http.Server.Shutdown` does not wait for or close hijacked connections: `Stop` closes the
  sockets through `live.shutdown` (`TestDashboardLiveShutdown`).
- Entries are compared after a JSON round trip (sorted keys): Lua tables give their keys in any
  order, and a raw compare would send patches for nothing.
- `dashboardValues` is the one place that says how a request reads values and which requests share
  a feed; a viewer whose `getValues` answers differently needs its own key.
- The page's side is `web/static/js/dashboard-live.js`, kept apart from the renderer so
  `testdata/dashboard_live_client.js` can run it in node on a virtual clock with a fake socket
  (`TestDashboardLiveClient`; skipped without node). Put transport logic there, not in
  `dashboard.js`.

## Dashboard texts
- What `dashboard.js` writes comes from `T`, the `dashboard` section of `web/locales/*.json`
  that the page carries as `#dashTexts`; dates and numbers use `locale` from it. A literal or
  `navigator.language` fails `TestDashboardJSHasNoTexts`; a key in one language only fails
  `TestDashboardLocalesSameKeys`.

## Object Manager import (`handle_web_om.go`, `pkg/omproject`)
- A project becomes the om.lua declarations `pkg/omparser` reads (`Project.OMLua`), so a `.omp`
  and a diagnostic pack go through the same `processOMFile`. `TestProjectUploadMatchesDiagnosticPack`
  compares the two on `testdata/omproject/om-*/`: anonymised projects of OM 1.3.5 and 1.8.0 with
  the om.lua their CLUs got (`pack/`). Fixtures from a real house are anonymised first: names
  (rooms too), serials, IPs, keys (`FIXTURE-SECRET-*`), command arguments and script bodies.
- Every value of the project that reaches om.lua is checked against a pattern (`reCLUID`, `reObjID`,
  `reHex`, `reName` in `project.go`); what fails is left out with a warning, never escaped into it.
- The handlers only decide and answer. What an import keeps lives in the packages: the agent's
  files about the project in `omproject` (`WriteDocs`, `ForgetDocs`), the myGrenton interfaces in
  `dashspec` (`SaveInterfaces`, `LoadInterfaces`), the dashboard files made from them in
  `pkg/dashfiles` (whose a file is, writing pages and init.lua, the `require` in modules/init.lua).
- `/api/om/preview` stores nothing: `uploadHouse` builds what the upload would leave (taking
  files by `parseOMUpload`, as the upload does) and `pkg/omchange` compares it with the stored
  files (`Diff`) and finds the user's Lua that names an object (`Refs`, `Missing`). An upload or
  delete scans with the names from before it too, so a renamed CLU's old table is still
  recognised once.
- `c.Request.FormFile` parses with net/http's 32 MB and ignores `MaxMultipartMemory`; `c.FormFile`
  honours it, which is how `TestProjectUploadKeepsNothingElse` makes the upload spool to a
  temporary file and checks the handler removes it.

## Media (`handle_web_media.go`, `pkg/media`)
`/media/<hash>.<ext>` is a public path for the login middleware and checks access itself: the
panel's session or API key, or a dashboard naming the picture that the viewer may open
(`dashboardAccess`, so public and PIN dashboards work). `Dashboard.API.media()` is the one source of "used in"; `/media/`
without a session reads it through `cachedMediaUses` (one Lua call per `dashCache.Invalidate` or
10 s), never per request; a viewer the answer does not let in asks again at most once a second (a
function may have just switched pictures), and a failed answer is not kept. A picture a
function-built dashboard showed once stays reachable by its viewers until the next Lua reload
(`Dashboard._mediaSeen`), at most 100 different names per dashboard; a hidden widget counts as use.
`csrfMiddleware` never reads a multipart body: the panel's uploads send `X-CSRF-Token`.

Remote `/media/` (`media_remote.go`, #441) is in `remoteRoutes`: the tunnel and the LAN listener.
It asks `Dashboard.API.media("member")` (remote dashboards, no `remote = false` widgets) through
`cachedRemoteMediaUses`, and `mediaUsedFor` checks the viewer's roles with `viewerRecheck` before
`dashboardAccess`. Order: query (none or `w=` of `media.Widths`, else 400), name pattern (else 404,
nothing counted), `mediaLimiter.begin`, lookup and access (one 404 for both), bytes. The limits
are constants; tests replace `s.mediaLimits` for a fake clock. Copies at the widths are made in
`Store.Put` and by `ScaleMissing` in the background (start, restore); a request only reads a file.
A remote answer is at most 2.5 MB (`media.MaxServed`, `LookupRemote`): above it the largest copy
within it goes, nothing (404) while the copies are not made; a copy above it is not stored
(`Scaled.Over`). A request waits up to 2 s for a slot (4 a home, 2 a member) and has 30 s to be sent; a full moment
is not logged. The hourly windows are fixed, so a member may get up to twice a limit across a
boundary. Like the panel's, a picture a function showed once stays allowed until a Lua reload.

## Scene widgets (`web/static/js/scene.js`, #228)
- docs/scene-contract.md is the format and `pkg/scene` the reference of every rule; scene.js
  ports them and `TestSceneClient` runs `testdata/scene_client.js` in node against
  `pkg/scene/testdata` (vectors, the fixtures' regions in both languages, invalid.json). A change
  there is a contract change, not a fix in scene.js alone.
- dashboard.js loads scene.js only for a dashboard with a scene and hands it the action call,
  `holdPress`/`bindHold` and the texts; scene.js has no texts of its own (`TestDashboardJSHasNoTexts`).
- A tile draws frames only while it is on screen, the tab is visible and something moves; with
  reduced motion only tweens run. Regions are hit-tested on its own geometry, not the canvas.

## What each person sees (`sees.go`, #442)
- One report for the apps (`PathSees` on `TunnelHandler` and `LocalHandler`, GET only) and the
  panel (`/api/access/sees`, session only). Who it is for comes from `tunnelViewer`/`localViewer`;
  the handler never reads the query or the body. Module file and line only with `panel`.
- Lua gives the facts (`ExposedObjects:_seesFacts`, one JSON entry at a time: thousands in one
  `JSON.encode` overflow gopher-lua's registry); Go applies the person's roles with the rule of
  `remoteList()` and `rolesAllow`. A new way in is one line in `seesChannels`.
- Codes and hints live in `seesCodes`/`seesHints`; `testdata/sees/codes.json` and `example.json`
  are what the apps copy (`UPDATE_SEES=1 go test -run 'TestSeesCodesFixture|TestSeesExample' ./pkg/web`).
  Tests: `sees_test.go`.

## Powiadomienia (`notify_routes.go`, decision 0006)
Session only: an API key gets 403, as a route decides who reads what. The view is
`notify.RouteStore.Overview` plus counters; a save replaces the whole map of page routes, and "as
in code" is a sender left out of it. A channel's Test runs through Lua (`Notify._test`), once in
5 s a channel. Tests: `notify_routes_test.go`.

## Ways to the apps (`:remote({ lan = true })`, #473)
- Only `{ lan = true }` (LAN-only) for now; `cloud = ...` is an error in `Dashboard.lua`
  (`_remoteCloud`). `remoteDashboardsLocked` keeps each remote dashboard's roles and `LANOnly`;
  `mayView`, `remoteDashboardRoles` and `remoteDashboardsFor` take the way (`lan`: the LAN
  listener, else the tunnel), so a LAN-only dashboard is the unknown one's 404 through the tunnel,
  its camera and pictures too.
- The cloud's list never has a LAN-only dashboard: the LAN listener lists a member's dashboards
  itself (`PathLocalDashboards`, `lan: true` on those), as `/api/v1/dashboards` does for clients.
- A definition is cached per role, not per way: what it names of other dashboards (group tabs)
  must hold on every way it is served (`DashboardBuilder._tabFor`).
