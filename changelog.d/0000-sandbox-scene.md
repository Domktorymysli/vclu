### AI and MCP

- **A dashboard with a drawing (`:scene()`) passes `vclu_draft_test`** - the sandbox lacked the functions that check a scene's drawing, so a draft with `:scene()` failed there with `__go_scene_check` missing although it works on the house; an agent took that for a missing feature.
- **`vclu_draft_test` has the same functions as the house** - a picture from Media (`media:<name>`) on a draft dashboard was reported missing, a module reading a meter over Modbus was told Modbus is not available, and the cloud's clock, the GATE Alarm disarm setting and state change ids were absent. Now pictures resolve, Modbus requests, cloud notifications and Satel commands show up in `blocked_calls`, and the cloud clock follows the test's clock.
