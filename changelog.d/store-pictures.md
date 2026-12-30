### Plugins

- **Screenshots in the plugin store** - the Preview button on a plugin's card shows what the plugin looks like, and its documentation shows the same pictures. Authors add up to 2 to the plugin's entry in `plugins.json`: `"screenshots": [{"file": "screenshots/main.png", "caption": {"pl": "Panel", "en": "Dashboard"}, "sha256": "…"}]`, a `.png`, `.jpg` or `.webp` of at most 300 KB in the plugin's directory. They are not part of the plugin: nothing more is installed, and a new picture needs no new version. Older vclu ignores them.
