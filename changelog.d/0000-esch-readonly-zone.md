### Dashboards

- **A read-only event scheduler tile shows "tylko do odczytu"** - the pill stayed hidden when the tile was opened before its first read.
- **Without a time zone set, vclu names UTC to the page** - a vclu with no `TZ` and no `/etc/localtime` (a bare Docker image) runs in UTC but told the page nothing, so the calendar and the event scheduler named days in the viewer's zone; near midnight a day could be off by one.
