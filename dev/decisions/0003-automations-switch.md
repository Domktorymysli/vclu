# 0003: Automations start off, an upgrade keeps them

- **Status:** accepted
- **Date:** 2026-12-04

## Context

Sandboxed automations ran wherever vclu ran: every MCP bot with a key got the tools and every
home member could write them from the app. The owner had no single place to say "not in this
home", and no way to keep a bot to automations without also letting it control devices (#NNNN).

## Decision

- **The home's switch** (`automations.enabled`) is off on a new install. On the first start of
  a version that has it, a config that never said is decided once: on, together with the app,
  when `automations/` holds an automation, off otherwise. The decision is written, so an
  automation added later does not turn it on. `automations.disabled: true` stays off.
- **Sources.** The panel and the editor always may. A bot made before the setting keeps
  writing them (an empty `automations` is on); a bot made in the panel starts off; an unknown
  value is off. The app is one switch in vclu; which members, the cloud's roles decide.
- **Off means absent, not paused.** The engine keeps running empty, so the panel can turn it on
  without a restart; nothing is loaded, the tools are not listed, hello does not offer
  `CapAutomations`.
- **A source switched off** leaves its automations in `no_access`. They come back on their own
  when it is allowed again, like an automation whose device is opened again.

## Consequences

An upgrade stops nothing that runs. A home that set the location but wrote no automation yet
finds them off and turns them on once on the Automations page.
