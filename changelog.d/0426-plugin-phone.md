### Plugins

- **The phone vclu runs on, for plugins** - in Termux with Termux:API, `plugin:phone()` reads the battery (`battery`: level, charging, temperature) and speaks (`speak`) under the new permission `phone`, and sends SMS (`sms`) under `sms`: one number, at most 480 characters, 10 an hour per plugin. Both are allowed only by the user in the panel, like `clu`. Go runs a fixed Termux:API command for each call with the text as an argument, never through a shell. Outside Termux every call answers "not available" ([#426](https://github.com/Domktorymysli/vclu/issues/426)).
