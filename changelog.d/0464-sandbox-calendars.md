### MCP

- **A draft test knows the house's calendars** - `Calendar.get('dom')` in `vclu_draft_test` gives the calendar another module builds, as on the house: its events, schedules, weeks saved from a dashboard, events added from a page, skips, pauses, location and holidays, read on the test's virtual clock. It is a copy: what a draft changes on it (`add`, `skip`, `setWeek`...) stays in the test and is listed in `blocked_calls` as `calendar:dom:add`. A draft that builds the same calendar replaces the copy, as after a promote. Without a live runtime the test says the calendars are not available instead of failing on nil ([#464](https://github.com/Domktorymysli/vclu/issues/464)).

### vclu cloud

- **An event voice cannot add is reported, not an error** - when adding an event to a calendar from the cloud failed, the warning named the calendar with a missing field and raised instead; now the log says which calendar and the cloud gets the "failed" answer ([#464](https://github.com/Domktorymysli/vclu/issues/464)).
