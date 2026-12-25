### MCP

- **Draft tests start about 3-4× faster** - `vclu_draft_test` no longer parses the whole Lua runtime on every test: the compiled runtime files are kept between tests (and compiled again when a file changes), while every test still gets its own fresh Lua state. In a house of 400 modules an empty draft test went from about 300 ms to 85 ms on a desktop, and allocates 33 MB instead of 118 MB. The compiled files take about 50 MB while an agent is testing and are dropped after 10 minutes without a test ([#431](https://github.com/Domktorymysli/vclu/issues/431)).
