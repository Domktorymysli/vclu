### AI and MCP

- **Agents are told which names vCLU reserves** - the MCP instructions list the globals a module must not reuse (above all `_`, the helper behind `_:value(...)`), with the rule to name a loop's counter `i`, not `_`, where the loop uses `_`. A dashboard whose tiles were made in `for _, t in ...` read the loop's number instead of the helper and every tile showed an error.
