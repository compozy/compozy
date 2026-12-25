---
title: Update scripts that still use retired inputs
type: breaking
---

- Send `wait: true` for a verified stop or `wait: false` for immediate acceptance on HTTP, UDS, and `compozy__session_stop`.
- Use `--expected-turn` with `session prompt` and `session input steer`. The rewind command still uses `--expected-turn-id`.
- A tool that requires a caller session returns `tool_denied` with reason `session_required`. Pass `--session` when you invoke it.
- Use the current project name or ID after a reserved name migration. Old project names no longer resolve.
- In extension manifests, replace each resource path string with a declaration such as `{ "path": "skills" }`.
- Request a new first page for subagents in urgency order. Cursors from the previous urgency order no longer work.
- Remove `/workspaces/{workspace_id}` from Browser profile, vault policy, and recent visit URLs. Keep the `/api` prefix.
- Omit `--workspace` for Browser profiles and vault policies. Omit `workspace_id` from `browser/profiles/list` in extensions.
- Browser stream clients must handle `page_info` for page metadata. A new document still sends `navigation`.
