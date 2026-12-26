---
title: Check the telemetry limit before you upgrade
type: breaking
---

`observability.max_global_bytes` now limits new activity summaries. The default remains 1 GiB.
If occupied telemetry pages already reach the limit, recording of these summaries stops immediately.
The daemon preserves existing records. It does not recreate skipped summaries.

Raise `max_global_bytes` in the user `config.toml` and restart the daemon to retain all history.
With `retention_days = 0`, automatic cleanup stays off. A positive value allows cleanup to delete older rows.
See the [migration guide](https://compozy.com/docs/migration/#activity-recording-after-the-upgrade).
