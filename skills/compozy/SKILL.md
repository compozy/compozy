---
name: compozy
description: Operate CompozyOS. Use when working with CompozyOS sessions, agents, native tools, skills, Loops, Goals, Terminal, desktops and windows, automation, extensions, or configuration. Don't use for unrelated projects.
metadata:
  compozy:
    version: 1
    kind: runtime
    bundled: true
    instructional_only: true
---

# CompozyOS

Use native tools and structured results for CompozyOS operations. Canonical `compozy__*` IDs are registry identities: discover with `compozy__tool_search`, inspect the live descriptor, and invoke the reference returned by the active harness. Keep canonical IDs in policy and `tool_id` inputs.

Load references through resolved `compozy__skill_view` with `{"name":"compozy","file":"references/<file>.md"}`. Do not read skill files directly or invoke the operator-only `compozy skill view` CLI from a managed session. Missing guidance never grants access; never bypass withheld capabilities through CLI, filesystem, another identity, or direct state edits. Continue independent authorized repository work if a native operation is blocked.

## Required Reading Router

Before native operational calls or tool/skill mutations, read **references/tools-and-skills.md** and **references/native-tools.md** in full. Each is a short index with the common rules and one line for each family file. Then read only the family file of the planned operation. Discovery, descriptor inspection, skill/reference reads and retained-result continuation are bootstrap exceptions. Authorized provider-owned coding, research and review do not require CompozyOS manuals.

References in the `native-tools`, `tools-and-skills` and `runtime-operations` families start with the name of their index. For a long reference, call `compozy__skill_view` with `outline: true`, then with one `section`.

Also read the applicable references below before the operation. Paths are relative to this skill; retain the `references/` prefix in calls.

- Sessions and daemon lifecycle/debugging: references/runtime-operations.md (short index). It names the family file for each operation:
  - search of past conversations: references/runtime-operations-session-history.md
  - provider models, ACP options, reasoning, Fast, pricing and provider usage: references/runtime-operations-providers.md
  - context, tokens, cost and Compact now: references/runtime-operations-context-usage.md
  - User scope, All projects, MCP serve and HTML pages that the operator opens in Files: references/runtime-operations-projects.md
- Desktop app attachment, recovery and host/app updates: references/desktop.md.
- Agent definitions, provider defaults/authentication, permissions, workspace access, MCP sidecars: references/agent-definitions.md.
- Verify a source-backed always-on agent before its first automatic check: references/agent-definitions.md (First-Run Verification).
- Background roles, builtin identities and fallback routing: references/runtime-operations-daemon.md; references/agent-definitions.md.
- Virtual desktops, windows and layouts: references/window-management.md.
- Terminals, command execution, input and journal: references/terminal.md.
- Passwords and one-time codes from 1Password, `op://` references and approval requests: references/credentials.md.
- Browser tabs, page actions, login handoff, browser monitors and evidence: [references/browser.md](references/browser.md).
- Skill proposals, installation scope and operator review: references/skill-authoring.md.
- Held actions, decision history, uncertain delivery, follow-ups, scheduled actions and proposal pacing: references/native-tools-always-on.md.
- Operator controls and recovery for always-on agents: references/runtime-operations-always-on.md.
- Explicit notes, automatic memory and follow-up sources: references/agent-memory.md.
- Action review, background models and spending limits: references/configuration.md.
- Loop executions, quarantine recovery, scheduler controls, session orchestration, subagent delegation, safe spawn, and archived Task export: references/tasks-and-orchestration.md.
- Loops and Goals: author, run, approve, observe, stop and `/goal`: references/loops.md.
- Extension install, build, dev, publish, remove, kits, secrets and hooks: references/extensions.md.
- Start and inspect a Swarm, add member sessions, and configure defaults: references/swarm.md.
- What happened to an alert, case tracking, quiet heartbeats and `signal_keys` on delegation: references/native-tools-cases.md (Case Tracking Tools).
- Extension code, manifests, permissions, SDK declarations and palette contributions: references/extension-authoring.md; references/extensions.md.
- Discover, read and develop session panels: references/session-panels.md.
- Config keys/defaults/scopes/apply lifecycle, including `runtime_mcp` and `external_default`; Automations and suggestions: references/configuration.md.
- Provider config keys: adapters, usage, proxy, on/off and sign-in recovery: references/configuration-providers.md.
- To message a session or run a command elsewhere, read `references/agent-reach.md`.
- For Remote Computers cloud readiness, verification keys, sign-in policy, phones, and push notifications, read references/computers.md.
- For Auto, placement previews, slot limits and reservations, read references/computers-placement.md.
- Worktree creation/binding/exit/delivery/removal/recovery; isolated delegation and subagent Git/PR facts: references/worktrees.md.
- Files that new worktrees share, and the `worktree checkout ready` log event: references/worktrees-shared-files.md.
- Operator profile selection and lifecycle: references/profiles.md.
- External apps, TypeScript/Go clients and app tokens: references/app-sdk.md.

Command palette operations use `references/native-tools-desktop.md`. Tool/skill discovery uses `references/tools-and-skills.md`. Marketplace uses `references/tools-and-skills-marketplace.md`. Manual MCP management, MCP approvals, a session's missing MCP tools, runtime MCP inventory and Copy to CompozyOS use `references/tools-and-skills-mcp.md`. Authorized CLI fallbacks are indexed in `references/cli-fallback.md`; a denied native capability does not authorize a fallback.

Read **references/tasks-and-orchestration.md in full** before coordinating Loop executions, quarantined node recovery, or worker delegation. A delegated assignment or role label alone grants no Task claim or Loop execution lease authority; daemon Tasks were removed in v0.8.5 and Loop execution leases are daemon-owned.

## Delegation

When the operator asks to use subagents, delegate, spawn agents, or parallelize work, follow the
[native subagent workflow](references/native-tools-subagents.md#subagent-workflow). Pick a target with
`compozy__subagent_capabilities` and delegate with `compozy__subagent_delegate`. Use
`compozy__session_create` or `compozy__session_spawn` when workspace instructions require long-lived
child sessions. Use provider-native delegation only at the operator's explicit request for that
provider's tool or when CompozyOS subagent tools are withheld or unavailable.

## Waiting and authority

Treat `awaiting_approval` as pending. Continue independent work. Never repeat a hosted call while its decision or delivery is unknown.

Use `compozy__monitor_create` for external waits: `kind: "pull_request"` for PR checks/reviews (armed across wakes until the PR ends), `kind: "timer"` for delays. For other commands, call `compozy__terminal_exec` with executable in `command` and arguments in `args`; on `still_running`, register `kind: "terminal"` with the returned `terminal_id`. Never substitute shell polling or provider-internal background tasks/wakeups: they cannot start a CompozyOS turn. If policy withholds the terminal/monitor tools, shell waits remain allowed. Keep doing independent work; end the turn only after delivery or when every remaining step depends on a registered monitor, subagent or pending decision.

Use public surfaces for session lifecycle, Loop runs/executions, extension lifecycle, hooks and tools. Never edit SQLite, process internals or generated projections directly. Confirm mutations through structured reads.

## Incomplete references and errors

For a truncated result with an artifact, resolve `compozy__tool_artifact_read`. Pass its URI unchanged as `artifact_uri`, with `encoding: "text"` and `offset: 0`. Follow `next_offset` to `eof` and join the `text` of the pages. Use base64 and `data_base64` only for binary data. Read the retained envelope's full structured `content` in the current workspace scope. Preserve redactions. A preview is not a complete read; absent artifacts or denied continuation make the reference unavailable, not permission to bypass the reader.

Retry a failed required read once at the exact path. Correct `tool_not_found`/`tool_invalid_input` first; retry `tool_backend_failed` unchanged. After the second failure, only proceed if one native call's live descriptor fully defines the operation, risk and result handling. A visible `terminal_exec` qualifies for a one-command demonstration; multi-step terminal work still requires `references/terminal.md`. Otherwise stop the affected operation and report the path. Preserve structured errors and follow `references/runtime-operations.md`'s diagnostic order.

Startup includes this router when tools and skills are enabled, the two tool indexes when skills are disabled, and no tool router for input-only title generation.
