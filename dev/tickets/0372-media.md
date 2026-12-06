# #372: Media: pictures uploaded once, used in dashboards by name, added by agents

- **Type:** feature
- **Area:** web
- **Size:** L
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

> State (who, status) lives in the GitHub issue, not here. To take the ticket, ask in the issue;
> a maintainer assigns it. This file is the specification: change it by PR.

## Goal
A picture of a room, a floor plan or a wallpaper is uploaded once, named, and used in any dashboard as `media:<name>`; an agent can add one over MCP.

## Context
Dashboards took images only as URLs: nothing in vclu stored a picture, an agent could not add one, and the apps fetch every image again on each refresh. The wallpaper of `:theme` went into the page's CSS unchecked.

A picture is stored under the hash of its content in `<data>/clu/media/<sha256>.<ext>`; `media/index.json` names it (name, hash, type, dimensions, size, description, who and when). On upload vclu decodes it and writes it again: metadata (EXIF, with a phone photo's location) is dropped, the picture is turned upright as the camera noted, the long side is at most 2048 px; JPEG out, PNG when a pixel is not opaque (a PNG above 4 MB is scaled down). Limits: 10 MB per upload, 24 megapixels and 100 MB decoded (a Raspberry Pi has 512 MB-1 GB), about 1 MB stored, 200 MB in all. The colour profile (ICC) is dropped with the rest, so a wide-gamut photo may look slightly paler. A picture a dashboard built by a function showed once stays reachable by its viewers until the next Lua reload (`Dashboard._mediaSeen`): at most 100 different pictures from functions per dashboard for public and PIN viewers between reloads; a hidden widget counts as use. A picture a function just switched to is let through at once (a miss asks Lua again, at most once a second); a failed answer from Lua is not kept. Missing names are logged at most 200 times between reloads. `/media/` answers the people a dashboard does; it is not on the tunnel or the LAN app listener yet.

Stages: 1 core and panel, 2 MCP tools (this ticket); 3 phones (`/media/` through the tunnel, the LAN listener and the cloud, the apps keep pictures by hash, `?w=` widths, the apps draw the wallpaper; separate PRs in the apps and the cloud); 4 the floor plan's background (#357).

## Files
- `pkg/media/` (processing, store, index, "used in" parsing)
- `pkg/lua/media.go` (`__go_media_url`), `pkg/lua/runtime/core/Dashboard.lua` (`Dashboard._mediaUrl`, `_themeOut`, `DashboardAPI.media`)
- `pkg/web/handle_web_media.go`, `server.go` (routes, `/media/` own access), `handle_web_dashboard.go` (`themeCSS`), `handlers_backup.go` (index read again after restore)
- `web/templates/media.html`, `web/static/js/media.js`, `web/static/js/dashboard.js` (wallpaper), `_sidebar.html`, `web/locales/*.json`
- `pkg/storage/storage.go` (group `media`)
- `pkg/mcp/tool_media.go`, `server.go` (instructions), `tools_dev.go` (runtime schema)
- `cmd/vclu/main.go` (one store for Lua, the panel and MCP)
- docs: `docs/ai/examples.md`, `docs/ai/lua-api-reference.md`, `pkg/mcp/AGENTS.md`, `pkg/web/AGENTS.md`, CONTRIBUTING.md

## Acceptance criteria
- [ ] An upload drops EXIF and GPS (`TestProcess_DropsExifAndGPS`), is turned upright (`TestProcess_TurnsUprightByOrientation`), keeps transparency as PNG (`TestProcess_AlphaStaysPNG`), is at most 2048 px (`TestProcess_ScalesLongSide`).
- [ ] SVG and anything not JPEG, PNG or WebP by content is refused (`TestProcess_RefusesSVGAndOthers`); over 10 MB before decoding (`TestProcess_TooLargeRefusedBeforeDecoding`), over 24 megapixels or 100 MB decoded by the header (`TestProcess_RefusesDecodeBomb`, `TestProcess_PeakHeapWithinBudget`, `TestProcess_ProgressiveJPEGCountsItsCoefficients`); 200 MB in all (`TestStore_TotalLimit`).
- [ ] The largest picture allowed is processed in under 250 MB of heap, one upload at a time (`TestProcess_PeakHeapWithinBudget`, `TestMediaStore_ConcurrentPutDelete`); the panel scales a photo to 2048 px before sending it.
- [ ] A stored file the index does not name (a stop between the two writes) is removed on start and after a restore, a picture put during a restore is indexed or gone (`TestOpen_RemovesFilesTheIndexDoesNotName`, `TestMediaStore_ConcurrentPutReload`); the type served follows the extension (`TestLookup_TypeByExtension`).
- [ ] The same picture is one file; its last name removes it (`TestStore_SamePictureOneFile`); names are 1-64 of `a-z0-9_-` (`TestValidName`); the index is written whole and read back (`TestStore_IndexWrittenWholeAndReadBack`).
- [ ] `media:<name>` is resolved in `:image` (string and function), the wallpaper and artwork (`TestDashboardMedia_ImageResolved`, `TestDashboardMedia_Wallpaper`, `TestDashboardMedia_Artwork`).
- [ ] A missing name logs one line with the dashboard and widget and leaves the tile empty, at most 200 lines between reloads (`TestDashboardMedia_MissingLoggedOnceEmptyTile`, `TestDashboardMedia_LoggedNamesCapped`).
- [ ] The wallpaper is kept only as `media:`, a `/path` or `https://`, escaped in the page's CSS (`TestDashboardMedia_Wallpaper`, `TestThemeCSS_Wallpaper`).
- [ ] `/media/` is refused without a session, served to a public or PIN dashboard's viewer for its pictures only, `private, immutable`, `nosniff` (`TestMediaFile_AccessAndHeaders`); a picture a function just switched to is served at once, a failed Lua answer is not kept (`TestMediaFile_FunctionPictureAtOnce`, `TestMediaFile_FailedUsesNotKept`).
- [ ] Upload, list with "used in", rename and delete (asks when used) behind the panel's login and CSRF token (`TestMediaAPI_UploadListDelete`); a restored backup brings the library back (`TestMediaBackupRestore`).
- [ ] The disk monitor shows media as its own group (`TestMonitor_PartsMatchDu`).
- [ ] `vclu_media_list`, `vclu_media_upload` (base64 up to 2 MB, the same processing), `vclu_media_delete` (refuses a used one without `force`), gated by Dev Mode (`TestMediaTools_*`).
- [ ] `go test ./...` passes.
- [ ] A changelog entry in `changelog.d/0372-media.md`.

## Contract impact
New contract: Media (CONTRIBUTING.md). `:theme`'s `wallpaper` now drops a value that is not `media:`, a `/path` or `https://` (an `http://` wallpaper stops showing), logged once per dashboard.
A theme colour takes `/` (`rgb(0 0 0 / 0.5)`) and, in the page as in its CSS, no function that loads a file (`url(`, `image-set(` …). A multipart POST with a session needs the `X-CSRF-Token` header; the `_csrf` field is read from plain forms only (`TestCSRF_MultipartNeedsTheHeader`).
