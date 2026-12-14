### MCP

- **Draft tests on slow machines no longer time out before the draft runs** - the 5 s limit of `vclu_draft_test` now counts only the draft and the scenario steps. Starting the test environment (runtime, `om.lua`, proxies, the live object snapshot) has its own 15 s limit, shared by reload steps, and its own error saying the draft is not at fault. The result has `timing` (`start_ms`, `gc_ms`, `objects_ms`, `runtime_ms`, `om_ms`, `draft_ms`) showing where the time went ([#431](https://github.com/Domktorymysli/vclu/issues/431)).
