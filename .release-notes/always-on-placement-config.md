---
title: Choose where always-on agents appear in the Session List
type: feature
---

Set `shell.sessions.always_on` to `inline` (default), `strip` or `drawer` to choose how windows show
always-on agents until a window picks its own placement. Manage it with
`compozy config get|set|unset shell.sessions.always_on`, `compozy__config_set` or
`PATCH /api/settings/shell`. Other values fail with
`shell.sessions.always_on: must be inline, strip or drawer`.

`GET /api/sessions` and the session facets read accept `instance_threads=include|exclude|only`.
`exclude` removes every always-on agent's thread (its main session and the sessions nested under it)
from the page, total and facets; `only` returns just those threads. Responses echo the applied value.
