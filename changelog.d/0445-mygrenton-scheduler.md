### Grenton

- **Week schedulers from myGrenton** - a CLU's scheduler (Scheduler, class 16) is imported from Object Manager as `RemoteScheduler`: `week()` (the plan as the week tile has it), `setWeek(week, { version = n })`, `getValue()`, `getMin()`, `getMax()`, `isRunning()`, `start()`, `stop()`, and `label(0, "off")` to name values. The plan (feature 0, `Data`) is read in the format of Object Manager's editor: 7 days of 96 quarter-hours. An edit is written in one CLU packet, only onto the plan it was made on, and read back from the CLU. `readonly()` shows the plan and refuses changes. Not yet checked on a real CLU ([#445](https://github.com/Domktorymysli/vclu/issues/445)).

### Dashboards

- **The week tile on a CLU scheduler** - `section:schedule(id, label, _:get("CLU212345678.SCH0001"))` shows and edits the scheduler's week on the same tile as a calendar's schedule, in steps of 15 minutes. Its values are the plan's values with Min and Max (named with `label`). The tile gets `running` with `start` and `stop`: the panel shows a switch in the head and "Stopped" when it is off. vclu's own calendar schedules are unchanged ([#445](https://github.com/Domktorymysli/vclu/issues/445)).
- **myGrenton import**: a `SCHEDULER` tile is no longer left out; it becomes this tile on its scheduler ([#445](https://github.com/Domktorymysli/vclu/issues/445)).
