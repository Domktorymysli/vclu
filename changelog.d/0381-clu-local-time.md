### Grenton

- **Object Manager no longer asks to set the time on the vclu CLU** - feature 13 (`FEATURE_UNIX_TIME`) is local time written as epoch, like on Grenton's CLU: UTC plus the offset of the house zone (`datetime.setTimezone`) at that moment, summer time included. It used to be plain UTC, so Object Manager saw the vclu CLU 1-2 h behind and asked on every project open ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
- **CLU date and time with leading zeros** - `FEATURE_DATE` (5) is `2026-12-08` and `FEATURE_TIME` (6) is `09:05:03`, as Grenton's CLU returns them, instead of `8-12-2026` and `9:5:3`. **Contract change:** a script that split the date as day-month-year now gets year-month-day ([#381](https://github.com/Domktorymysli/vclu/issues/381)).
