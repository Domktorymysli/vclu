### Dashboards

- **Cameras: a quick view, and their RTSP streams for the apps at home** - `Camera.register` takes `streams = { main = "rtsp://...", sub = "rtsp://..." }` (URLs without credentials; `streamUsername`/`streamPassword`, else `username`/`password`). An image widget showing a camera (`Camera.snapshotUrl(id)` or `opts.camera`) says so in its definition (`camera`, `streams`). A double click (double tap) on it opens fresh snapshots full screen: `/api/camera/:id/snapshot?fresh=1` is at most 0.5 s old at home and 1 s through vclu cloud, shared by every viewer, and through the cloud vCLU gives each person 2 minutes of it at a time. The apps' LAN listener hands out a stream's address (`/api/camera/:id/stream?name=sub`) for a camera on a dashboard the person sees, after its PIN; the app plays it from the camera. Video never goes through vCLU or the cloud. Give the streams a view-only camera user ([#310](https://github.com/Domktorymysli/vclu/issues/310)).

### Lua runtime

- **A camera removed from Lua is forgotten on reload** - until now its snapshot was still served until vCLU restarted; now a reload registers only what the scripts register again. A stream URL vCLU cannot parse fails `Camera.register` at its line, and a failed snapshot no longer shows the camera's address to the viewer, only in the log ([#310](https://github.com/Domktorymysli/vclu/issues/310)).
