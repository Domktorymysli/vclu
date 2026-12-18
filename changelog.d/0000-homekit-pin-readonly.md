### HomeKit

- **A device with a PIN or a confirmation is read-only in Apple Home** - the Home app cannot ask for a PIN or a confirmation, so a device exposed with `:pin(...)`, `:confirm()` or `:remote({ pin = true })` / `:remote({ confirm = true })` (a gate, a door release) shows its state in HomeKit but cannot be switched from there, also when the PIN is added after the bridge started.
