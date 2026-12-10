---
title: Session tools explain a missing caller session
type: fix
---

- Session-scoped monitor, notification, and agent memory tools now explain a missing caller session in their operator cause and recovery. Discovery reports their availability for the current session scope.
- Compatibility transition: invocation keeps HTTP 400 and `tool_invalid_input` / `schema_invalid` in v0.8.6. In v0.8.7 these change to `tool_denied` / `session_required`; update clients to handle the replacement. Pass `--session` or invoke from a session.
