---
title: Session tools explain a missing caller session
type: fix
---

- **Session tools no longer look like malformed input.** `compozy__monitor_create`,
  `compozy__monitor_list`, `compozy__monitor_cancel`, `compozy__notify`, and
  `compozy__agent_memory_*` called without a session used to return
  `tool_invalid_input` / `schema_invalid` with no cause. They now return
  `tool_denied` / `session_required`, the message "tool requires a session", and
  `operator_cause: session_id is required`, so the failure names the missing scope
  instead of the input.
- **Discovery agrees with invocation.** `tool info` and `tool list` report those
  tools as `unavailable` with `callable: false` when the scope has no session, and
  as available again once a session is selected. Input schemas are unchanged: the
  session stays a dispatch scope selected with `--session`, not an input field.
