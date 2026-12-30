### Logs and notifications

- **A CLU that does not answer is named in the log and the bell** - instead of `i/o timeout` with an address: `CLU212345678 (192.168.0.5) did not answer within 5 s; check its power and network, or the command sent`, one entry in the bell per CLU. A slow or failing event handler is logged with its event, a slow one also with its file and line (a plugin's with the plugin), and an error without a source no longer has a title that ends at a colon. What `CLU:execute` returns to a module does not change ([#523](https://github.com/Domktorymysli/vclu/issues/523)).
