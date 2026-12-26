---
title: Update scripts that still use retired inputs
type: breaking
---

- Send `wait: true` for a verified stop or `wait: false` for immediate acceptance on HTTP, UDS, and `compozy__session_stop`.
  HTTP and UDS reject a missing body, an omitted `wait`, or `wait: null` with status 400.
- Use `--expected-turn` with `session prompt` and `session input steer`. The rewind command still uses `--expected-turn-id`.
- A tool that requires a caller session returns `tool_denied` with reason `session_required`. Pass `--session` when you invoke it.
- Use the current project name or ID after a reserved name migration. Old project names no longer resolve.
- In new extension manifests, replace each resource path string with a declaration such as `{ "path": "skills" }`.
  Existing installations keep their files and checksums. The daemon converts saved paths when it loads the extension.
- Request a new first page for subagents in urgency order. Cursors from the previous urgency order no longer work.
- Remove `/workspaces/{workspace_id}` from Browser profile, vault policy, and recent visit URLs. Keep the `/api` prefix.
- Omit `--workspace` for Browser profiles and vault policies. Omit `workspace_id` from `browser/profiles/list` in extensions.
- Browser stream clients must handle `page_info` for page metadata. A new document still sends `navigation`.
- Replace `window float`, `window zoom`, and `window group` with `window move --placement tab`. Add `--target` to choose the previous tab.
- Replace `compozy__window_float`, `compozy__window_zoom`, and `compozy__window_group` with `compozy__window_move` and `placement: "tab"`.
- Replace `window resize` and `layout frame-resize` with `layout resize`. Use `compozy__layout_resize` for `compozy__window_resize` and `compozy__layout_frame_resize`.
- Use `window.tab.reorder` and `window.tab.activate` for `window.stack.reorder` and `window.stack.set_active`. Replace `window.stack.group` with `window.move`.
- Update `window_manager.stack.grouped`, `window_manager.stack.ungrouped`, and `window_manager.stack.activated` hooks to `window_manager.tab.split`, `window_manager.tab.unsplit`, and `window_manager.tab.activated`.
- Use `automations` for `jobs` and `triggers`. Update palette IDs to `app.open.automations` and `palette.view.automations`.
- Change `/jobs/<id>` and `/triggers/<id>` links to `/automations/jobs/<id>` and `/automations/triggers/<id>`.
- Jobs and Triggers shortcuts now open Automations. Each command keeps one global shortcut.
  Additional shortcuts work inside the app if their keys are free. An explicit empty Automations binding stays empty.
  The daemon warns when a global shortcut has no free slot. The saved keys stay in the original settings file.
- Saved layouts and config files still load. The loader maps the old floating policy to `tab` and keeps retired shortcuts inactive.
