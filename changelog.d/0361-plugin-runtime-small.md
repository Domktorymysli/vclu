### Plugins

- **`plugin:lanSubnets()`** - with `lan`, a plugin gets vclu's own IPv4 networks in the house, so it finds devices by id without assuming `192.168.1.x` ([#361](https://github.com/Domktorymysli/vclu/issues/361)).
- **Every cookie of an HTTP response** - `response.cookies` has each cookie the response sets, by name, also when there are several `Set-Cookie` lines; `headers` stay as they were. With `followRedirects = false` the redirect itself comes back, without an error ([#370](https://github.com/Domktorymysli/vclu/issues/370)).
- **Timers of a plugin made with `Plugin:new` in a module** - `setTimeout` and `setInterval` call the global helpers with the callback first, as they take it ([#361](https://github.com/Domktorymysli/vclu/issues/361)).

### Lua runtime

- **Paths as Object Manager writes them** - `_:get("CLU1->DOU0012")` and `_:value` find the object as with `CLU1.DOU0012`, in modules and plugins ([#361](https://github.com/Domktorymysli/vclu/issues/361)).
