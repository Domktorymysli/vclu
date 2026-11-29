### Grenton

- **Remote sync no longer leaves orphan sessions on a CLU** - every `clientDestroy` now goes
  through one queue, sent without waiting for an answer and at least 50 ms after the previous one,
  because a CLU drops packets sent back-to-back. This covers the old sessions of a re-subscribe
  (start, "Sync now", a changed Sync list), a session whose renewal failed (before, it was only
  forgotten by vclu and stayed on the CLU until its TTL) and a `clientRegister` whose answer was
  lost. Renewals and reads of polled objects wait until the queue is sent. A CLU that never
  answers `clientDestroy` is not an error ([#276](https://github.com/Domktorymysli/vclu/issues/276)).
- **Default sync batch size raised from 4 to 8** - each `clientRegister` carries up to 8 entries,
  so a CLU holds fewer sessions for the same number of synced objects. Saved configurations keep
  their value; the range stays 2-28 ([#276](https://github.com/Domktorymysli/vclu/issues/276)).
