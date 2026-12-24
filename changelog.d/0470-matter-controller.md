### Integrations

- **Matter devices in vclu:** pair a Matter device of another brand, such as a Shelly plug, on the new *Matter devices* page with the code from its sticker, and it becomes a vclu object: switch it from Lua (`Matter.device("gniazdko_salon"):switchOn()`), show it on dashboards, give it to Home Assistant or HomeKit. A plug's power and energy come as their own readings. The device can stay in Apple Home or its maker's app at the same time. vclu checks that the device is certified, keeps the pairing code nowhere, and only someone logged in to the panel, the home's owner and admins in the app, or an app the owner allowed to pair Matter devices, can pair and remove devices. An app on the local network gets that permission when you turn on *Matter pairing* for its API client; it is off for every client until you do ([#470](https://github.com/Domktorymysli/vclu/pull/470)).

### MCP

- `vclu_matter` lists the Matter devices vclu paired, with their objects and whether they answer; pairing stays on the panel ([#470](https://github.com/Domktorymysli/vclu/pull/470)).
