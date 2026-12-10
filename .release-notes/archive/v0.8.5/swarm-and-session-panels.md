---
title: Swarm, extension session panels and session tool grants
type: feat
---

**Swarm** is a new bundled extension. In a session you started, send `/swarm` followed by an objective. That session becomes the lead. The lead plans assignment groups and adds member sessions, each with a brief. A member can work in its own working copy or in the lead's checkout. Members post numbered messages to a shared feed, wake each other with `@name`, and report when they finish. The lead lands the work, retires the members and finishes the swarm.

- Eighteen `ext__swarm__*` tools run the swarm from the transcript and the CLI: start, plan, add, post, read, done, status, list, pause, resume, stop, stop a member's turn, retire, finish, limits, change a member's model, settings and the panel read.
- Member sessions fold under their lead in the session list. The lead row shows how many members there are and how many need you.
- You can set a token spend limit. At the limit the swarm pauses until you raise or remove the limit and resume.
- Members can attach screenshots to their messages. Swarm keeps a copy and a thumbnail of each one.
- Swarm checks its sessions at startup and every 30 seconds. A daemon restart, or disabling and enabling the extension, keeps the roster, the feed and the read cursors.

**Session panels.** An extension can now add a panel to the right side of a session window. The Swarm panel opens once, on the first swarm of a lead session. Its tabs are **Overview**, **Messages**, **Members**, **Activity** and **Progress**. Answer member questions and approvals in Overview. Pause, resume, stop or finish the swarm from its header. Send messages, stop a member's turn and retire members from the panel.

- A panel shares the right side with **Changes**: one closes the other. Its size and tab are kept per session, in every window and after a reload.
- Press ⌘⌥P (Ctrl+Alt+P), or run **Toggle session panel** from the command palette.
- When an extension process stops, its panel shows the last content under an error band with **Retry**. The transcript still accepts prompts.
- Read panels as data with `compozy session panel list|read`, the `compozy__session_panel_list|read` tools, and the HTTP and UDS panel routes. The panel surfaces are experimental.

**Session tool grants.** When you send an extension skill command such as `/swarm`, the session gets that extension's own tools, also when the agent's tool list omits them. A grant passes only the agent tool list check. Approvals, deny rules and restrictions from a parent session still apply. List and revoke grants with `compozy session tool-grant list|revoke`, the `compozy__session_tool_grant_list|revoke` tools, or the HTTP and UDS routes. Session describe shows the grants.

**Extension SDK additions.**

- Manifest: `resources.session_panels` declares a panel, its activation by session annotation and its read-only source tool.
- Host API: `sessions/children/create`, `sessions/annotate`, `sessions/prompt/status`, `sessions/usage/summary`, `worktrees/get`, `worktrees/remove`, `panels/badge` and `assets/register`. `sessions/prompt` accepts `invocation_id`, `wait: "admission"`, `when_busy: "queue"` and `refuse_if_stopped_by`. The `session.subscriber` capability delivers `sessions/changed`.
- Extension tool requests carry a daemon-stamped `caller` and `subject_session_id`.
- The Go SDK adds `SessionPanel` handlers and panel builders. The TypeScript and React SDKs add panel types and builders. See the Session panels guide.
- Sessions carry an `annotation` and a `stopped_by` field in the API and SDK payloads.

**Upgrade.** The daemon applies three new database migrations at startup: 00240 adds the session annotation columns, 00241 adds the stop actor columns, and 00242 adds the `session_tool_grants` table. All three only add columns, indexes or a table. Existing sessions and data are unchanged. Swarm keeps its own state in its extension store in your CompozyOS user data.

QA: `docs/qa/scenarios/ET-swarm.md` and `docs/qa/scenarios/ET-session-panels.md` describe the walks. They are pending a live walk on this head. E2E-002 in `web/e2e/__tests__/session-panels.spec.ts` covers the browser journey of the Swarm panel.
