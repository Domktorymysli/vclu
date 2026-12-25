### Dashboards

- **Link tiles check their address** - a `link` tile (in a section or the header) opens only web (`http(s)://`), phone (`tel:`) and mail (`mailto:`) addresses and the panel's own pages (a path starting with `/` or a dashboard id), like a chip's or a room's `link`. Another address is an error at its line; a `url` function is read with the definition, and an answer that is not such an address leaves the tile without a link (disabled, one warning in the log). An address outside the panel opens in a new tab that has no access to the panel's page.
