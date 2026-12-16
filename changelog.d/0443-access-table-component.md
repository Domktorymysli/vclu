### Web

- **Access levels on the integration pages** - /homekit and /mqtt list their objects with an access level per object, the same table as /access, which now shows compact F/R/H badges instead of a select per cell. HomeKit access changes reach the bridge at once; the old note on /access saying they need a bridge restart is gone. `/api/access` also returns `columns` (key, icon, label, hint, lua), the one list the pages are built from ([#443](https://github.com/Domktorymysli/vclu/issues/443)).
