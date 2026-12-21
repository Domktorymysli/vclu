### New

- **Matter devices in vclu:** pair a Matter device of another brand, such as a Shelly plug, on the new *Matter devices* page with the code from its sticker, and it becomes a vclu object: switch it from Lua (`Matter.device("gniazdko_salon"):switchOn()`), show it on dashboards, give it to Home Assistant or HomeKit. A plug's power and energy come as their own readings. The device can stay in Apple Home or its maker's app at the same time. vclu checks that the device is certified, keeps the pairing code nowhere, and only someone logged in to the panel (or the home's owner and admins through the client API) can pair and remove devices.

### For agents (MCP)

- `vclu_matter` lists the Matter devices vclu paired, with their objects and whether they answer; pairing stays on the panel.
