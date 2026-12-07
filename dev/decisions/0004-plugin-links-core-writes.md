# 0004: The core writes to the house on a plugin's behalf only through links the user made

- **Status:** accepted
- **Date:** 2026-12-06

## Context

Home objects are read-only to a plugin. To make a plugin's device follow a home object (a Grenton DOUT, a virtual switch), the
user needed a module with `bind`, written by hand or from `plugin:moduleCode`. Giving the plugin
a handle to the object picked in the wizard would make the plugin the one that writes to the
house, and a consent in a form is easy to click through (#362).

## Decision

- **The core keeps the link, not the plugin.** The wizard stores the user's choice (an `object`
  field with `bind`) in the plugin's config; the loader hands it to `PluginBindings`, which calls
  `bind` between the plugin's own control or sensor and a wrapper of the home object. The plugin
  gets no handle, no list and no API to add or change a link; it changes only its own objects.
- **Direction from the object:** a sensor goes to the home, a control both ways with `revert`,
  `to-plugin` only from the home, into a control. Values convert by named presets, since
  form.json has no code.
- **Only links the user confirmed.** The wizard's save stores the links it showed; the loader
  applies only those the current form and settings still make the same way. A plugin update that
  adds `bind` to a field, or changes a link's object, preset or direction, creates nothing until
  the user confirms it in the wizard; discover never fills a target. Inverting a scale is the
  user's choice per link, not the plugin's.
- **Only targets the user lets integrations control.** A target read-only or hidden from
  integrations (expose options, or the Access page naming the object for MQTT or HomeKit) is
  refused when saved; each write checks again and a skip is logged. A link writes at most 30
  times a minute.
- **Links live as long as the plugin runs.** Applied after onInit once the house is loaded,
  removed before its cleanup on stop, turn-off, suspension, uninstall and reload.
- Modules and `moduleCode` stay as they are; `revert` is a `bind` option modules can use too.

## Consequences

A plugin with a form needs no module to drive a home object, and the card shows what it controls.
The sandbox boundary does not move: what reaches the house is the plugin's own value, converted
by the preset, written by the core to an object the user chose. A form with `bind`, `preset` or
`direction` is refused by an older vclu (unknown fields), so it never runs without its links
checked.
