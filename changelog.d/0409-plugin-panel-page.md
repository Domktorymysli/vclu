### Plugins

- **A plugin can have its own page under Integracje** - plugin.json on API 2 may declare `"panel": {"name": {"pl", "en"}, "icon": "<Bootstrap icon>", "dashboard": "<one of its dashboards>"}`. While the plugin runs, the sidebar lists it under Integracje after the built-in entries (by name), and `/integrations/<plugin id>` shows a header drawn by the panel (name, icon, version, author, origin, running or stopped, the consents it has and those waiting, links to its wizard and README) and then that dashboard. The page needs the panel login; a stopped, disabled or failed plugin has no entry and its page says it is stopped. Only a dashboard the plugin built itself is drawn, nothing of the plugin's own markup. A key not listed, an icon outside the panel's set, the name or icon of a built-in integration, a name over 32 characters or a dashboard the plugin does not declare refuses the manifest. The Plugins page links to the page ([#409](https://github.com/Domktorymysli/vclu/issues/409)).

### Dashboards

- **Link tiles open links more safely** - a `link` tile or header link opens in a separate page, and some kinds of addresses are no longer opened. A dashboard's definition now names the plugin that built it (`plugin`), which the plugin's page in the panel checks on every reload ([#409](https://github.com/Domktorymysli/vclu/issues/409)).
