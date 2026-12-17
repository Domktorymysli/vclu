### AI and MCP

- **A dashboard with a drawing (`:scene()`) passes `vclu_draft_test`** - the sandbox lacked the functions that check a scene's drawing, so a draft with `:scene()` failed there with `__go_scene_check` missing although it works on the house; an agent took that for a missing feature.
