### Home Assistant

- **Home Assistant: discovery after a reconnect goes out in batches** - 25 objects every 100 ms
  instead of every object at once; a thousand configs in one burst could keep Home Assistant from
  answering its broker, so it reconnected and asked again, in a loop.
