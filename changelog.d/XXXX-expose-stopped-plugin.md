### Plugins

- **A stopped plugin no longer empties HomeKit** - when a plugin whose object a module exposes was disabled or updated, the list of exposed objects failed as a whole: HomeKit lost every accessory and the panel's and MCP's lists failed until a reload. A field of a stopped plugin's object now reads as `nil` (its methods still refuse), so the other objects stay. ([#XXXX](https://github.com/Domktorymysli/vclu/issues/XXXX))
