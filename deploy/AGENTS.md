# deploy: install, update, packages

## Updating from the panel (#199)
- vclu (sandboxed by `ProtectSystem=strict`) only writes `<data dir>/update/request` with a
  version; `vclu-updater.sh` runs as root outside the sandbox. Everything the updater reads or
  writes in `update/` is in a directory vclu controls: write beside and rename (`write_status`),
  never follow a link there, and never take a path, URL or anything but `vX.Y.Z` from the request.
- File names in `update/` are shared with `pkg/selfupdate` (`TestUnitsShipped` checks them).
- `pkg/selfupdate/scripts_test.go` runs `update.sh` and `vclu-updater.sh` on a fake system
  (curl, systemctl, apt-get... on PATH, `VCLU_TEST_ROOT`). It also runs on macOS bash 3.2: an empty
  array under `set -u` must be written `${a[@]+"${a[@]}"}`.
- An update changes the install with the *new* release's `install.sh`; `update.sh` and the .deb
  must keep updating installs made before the units existed.
