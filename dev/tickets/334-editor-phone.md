# #334: Lua editor usable on a phone

- **Type:** bug
- **Area:** web
- **Size:** S
- **Epic:** —
- **Blocked by:** —
- **Skill:** —
- **Needs hardware:** —

## Goal
On a phone the Lua editor shows the file list above a full-width editor, every toolbar button can be reached, and tapping into the code does not zoom the page.

## Context
Report: editing files in the panel does not work on a phone. `lua-editor.css` had no media query: at 390 px the file list kept 250 px and left the editor 140 px, the toolbar squeezed Save into a 49x73 px column and cut off Reload, History and the draft buttons (`overflow: hidden` on the page). The layout used `100vh`, which on phones includes the browser bar, so the status line sat under it. Monaco's hidden textarea has `font-size: 14px`, and iOS Safari zooms into any input under 16 px on focus.

Typing, IME composition and saving worked in Chromium with iPhone 13 and Pixel 7 emulation; the failure is the layout. Real iOS Safari was not tested (Playwright WebKit crashes on macOS 26); Monaco 0.45 does not officially support mobile browsers.

## Files
- `web/static/css/lua-editor.css` (`@media (max-width: 768px)`, `100dvh`, 16 px textarea on touch screens)
- `web/templates/editor.html` (version query on `lua-editor.css`, so phones load the new file)

## Acceptance criteria
- [ ] Manual, Playwright with `devices['iPhone 13']` and `devices['Pixel 7']`: on `/editor` the file list is above the editor at full width, opening `modules/init.lua`, tapping the code, typing and tapping Save writes the file; no horizontal page scroll.
- [ ] With all toolbar buttons shown, the toolbar scrolls sideways and the last button can be reached.
- [ ] At 1280 px the layout is unchanged (file list 250 px on the left).
- [ ] `go test ./pkg/web/...` passes.
- [ ] A changelog entry in `changelog.d/editor-phone.md`.

## Contract impact
None.
