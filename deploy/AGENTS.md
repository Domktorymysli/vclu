# deploy: install, update, packages

## Updating from the panel (#199)
- vclu (sandboxed by `ProtectSystem=strict`) only writes `<data dir>/update/request` with a
  version; `vclu-updater.sh` runs as root outside the sandbox. Everything the updater reads or
  writes in `update/` is in a directory vclu controls: write beside and rename (`write_status`),
  never follow a link there, and never take a path, URL or anything but `vX.Y.Z` from the request.
- The updater works in `update/` by relative paths after checking it is not a link, removes the
  request before every exit (a request it cannot read would start the path unit again), moves
  only paths without a link anywhere along them and unpacks a backup only when it has no absolute
  name, no `..` and no link out (`archive_safe`).
- A slow start does not trigger a roll back: past 120 s the updater waits up to 300 s while vclu
  is active and has not restarted. A roll back keeps the data directory of the failed start as
  `.<data>.failed-<date>` until the next good update.
- `checksums.txt` comes from the same release as the asset: it protects against a broken or cut
  download, it is not a signature.
- File names in `update/` are shared with `pkg/selfupdate` (`TestUnitsShipped` checks them; the updater uses them as `./<name>`).
- `pkg/selfupdate/scripts_test.go` runs `update.sh` and `vclu-updater.sh` on a fake system
  (curl, systemctl, apt-get... on PATH, `VCLU_TEST_ROOT`). It also runs on macOS bash 3.2: an empty
  array under `set -u` must be written `${a[@]+"${a[@]}"}`.
- An update changes the install with the *new* release's `install.sh`; `update.sh` and the .deb
  must keep updating installs made before the units existed.
