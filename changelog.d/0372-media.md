### Dashboards

- **Pictures from the media library** - a picture of a room, a floor plan or a wallpaper is uploaded once on the new Media page (drop a file, or take it with the phone's camera) and named (a file the phone named `IMG_2041` or with a long code waits for a name you give); `"media:salon"` works wherever a picture's address goes: `:image`, the theme's `wallpaper` and a player's artwork. vclu drops the picture's metadata, the location of a phone photo too, and makes the long side at most 2048 px. A name the library does not have leaves the tile empty and logs one line. The page shows which dashboards use each picture and asks before deleting one in use. Up to 10 MB per upload and 200 MB in all; the disk card shows media on its own ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Contract change: **A multipart POST to the panel needs the `X-CSRF-Token` header** - a `_csrf` field in a multipart body is no longer read; plain forms keep it ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
- Contract change: **The wallpaper takes `media:`, a `/path` or `https://` only** - anything else, `http://` and `data:` too, is dropped with a line in the log ([#372](https://github.com/Domktorymysli/vclu/issues/372)).

### MCP

- **Agents add pictures** - `vclu_media_list`, `vclu_media_upload` (base64 up to 2 MB, the same processing as the panel), `vclu_media_update` (a new name or description; it lists the dashboards to change) and `vclu_media_delete`, with Dev Mode. vclu never downloads a picture from an address ([#372](https://github.com/Domktorymysli/vclu/issues/372)).
