### Grenton

- **Event schedulers from myGrenton** - a CLU's event scheduler (EventScheduler, class 43) is imported from Object Manager as `RemoteEventScheduler`: `getRules()`, `getNextRule()`, `getCurrentRule()` (the rule that has just fired), `isRunning()`, and `addRule("30 6 * * 1,2,3,4,5")`, `deleteRule(id)`, `enableRule(id)`, `disableRule(id)`, `start()`, `stop()`. A rule is checked before it is sent and a bad one is refused with the reason; after every change vclu reads the list back from the CLU. `readonly()` keeps the rules visible and refuses changes ([#438](https://github.com/Domktorymysli/vclu/issues/438)).

### Dashboards

- **Event scheduler tile** - `section:eventScheduler(id, label, _:get("CLU212345678.SCH0001"))` shows the scheduler's rules with their time and days, a switch and a delete for each, adding a rule (time and days, with "workdays", "weekend" and "every day"), and a switch for the whole scheduler. The rule that has just fired is marked. Through vclu cloud `remote = 'readonly'` shows it without controls ([#438](https://github.com/Domktorymysli/vclu/issues/438)).
- **myGrenton import**: an `EVENT_SCHEDULER` tile is no longer "not supported"; it becomes this tile on its scheduler ([#438](https://github.com/Domktorymysli/vclu/issues/438)).
