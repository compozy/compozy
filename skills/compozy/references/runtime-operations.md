# Runtime Operations

This file is the short index for sessions and for the daemon. It has the rules that apply to every operation.

1. Read this file in full.
2. Find your operation in [Families](#families).
3. Read only that family file before the operation.

## Operating Model

CompozyOS is a local-first daemon that starts ACP-compatible agents as managed subprocesses, records events, and exposes runtime control through CLI, HTTP/SSE, UDS, and agent tools. Treat the daemon as the source of truth for sessions, events, Loop runs and executions, skills, and extension resources.

Do not manage runtime state by editing SQLite databases, process internals, or generated projections. Use public CompozyOS surfaces with structured output.

Use structured output when agents need to inspect or route results.

If a CompozyOS-native session tool is visible, prefer the tool because it is policy-aware and easier for the daemon to audit. Use the CLI when the tool is denied, absent, or explicitly requested.

## Safety Rules

- **Stored state.** Never edit, move, copy or replace a database file while the daemon runs. Never edit an owner row, a schema version or the migration history. When a database is refused, stop the daemon and keep the complete `COMPOZY_HOME`, with each sidecar file. `compozy session repair` does not repair an owner or a schema failure.
- **Upgrades.** Read `references/runtime-operations-daemon.md` before you update. An older binary cannot open a newer schema.
- **Restart or stop.** `compozy daemon restart` keeps running work. `compozy daemon stop`, `compozy service stop` and a session stop cancel work, and that work does not continue automatically. A session that waits for provider quota continues also after `compozy daemon stop`.
- **Unknown effects.** After a restart or a lost stream, a tool call without a saved result can have an effect. Check the effect before you repeat the action. For an indeterminate dispatch, ask the operator before you send a new command.
- **Released runtimes.** An active session with `runtime.status: "unbound"` is not broken. Send a prompt to it. Do not stop, create again or "keep alive" an idle session.
- **Provider errors.** `provider_auth_required` and `provider_rate_limited` end the turn, not the session. Follow `next_action`. Do not stop or create the session again only for these codes.
- **Quota.** A session with `waiting_on: "provider_quota"` is not failed and continues by itself. Do not stop it or do its work again. Read `references/runtime-operations-supervision.md`.
- **Operator decisions.** An agent proposes a move to a different computer, and only the operator starts it. Only the operator acknowledges checkout recovery, takes over a governed child and gives keychain consent.
- **Destructive commands.** Read the preview first for rewind, history cleanup and side-chat deletion. Never delete `$COMPOZY_HOME/tools/acp` to repair an adapter.
- **Authority.** The session type, a UI view and a chat message do not prove authority or state. Read the structured record.

## Diagnostics Order

When a session behaves unexpectedly:

1. Run `compozy session status <id> -o json` to classify lifecycle and provider state. Read `stop_reason`, `stop_detail`, and `failure` for a stopped session, and `runtime` and `supervision` for one that runs.
2. Run `compozy session health <id> -o json` or `compozy session inspect <id> --include-wake-events -o json` when wake policy, stale health, or Heartbeat state is relevant.
3. Read `compozy session events <id>` for startup, prompt, tool, stop, and error events.
4. Read `compozy session history <id>` or `compozy session recap <id> -o json` for turn-grouped output and deterministic recent context.
5. Check workspace and agent resolution if the wrong prompt, tools, or skills appear.
6. Run `compozy doctor -o json` and only then check provider command availability or external auth state.
7. Use `compozy session repair <id> --dry-run -o json` before any repair write.

Do not treat stale UI state or chat messages as runtime authority.

On a network with a proxy, extensions, hooks, stdio MCP servers and isolated providers receive the proxy
and CA variables of the daemon. They do not receive a proxy address with a user name or a password: the
daemon log has one `network.proxy_variable_withheld` warning with the variable name. Set `secret_env` in the
definition of a program that needs that address. Remote MCP servers and extension downloads never use the
proxy. `compozy service status -o json` lists the names of these variables in the user service under
`environment`.

## Runtime Boundaries

CompozyOS must remain agent-manageable. Any runtime capability that affects state should have a deterministic CLI, HTTP/UDS, or tool path with machine-readable output. UI-only management is incomplete.

Management flows involving daemon lifecycle, raw secrets, OAuth, trust roots, provider bootstrap, destructive repair, and cross-session terminal-state mutation stay on control surfaces unless CompozyOS explicitly exposes a scoped tool for them.

## Families

| File                                                 | Read it before you                                                                                                          |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| `references/runtime-operations-daemon.md`            | update or drain the daemon, read CLI exit codes, route background roles, or capture a profile.                              |
| `references/runtime-operations-diagnostics.md`       | read status, doctor, logs or a support bundle, or configure the OpenTelemetry export.                                       |
| `references/runtime-operations-supervision.md`       | act on a restart, a quiet or released session, a provider error in a turn, or a session that waits for quota.               |
| `references/runtime-operations-session-lifecycle.md` | create, resume, clear or stop a session, or read its states and recovery.                                                   |
| `references/runtime-operations-session-cli.md`       | use `compozy session` commands, attachments, `@` mentions, a runtime selection or an in-place worktree change.              |
| `references/runtime-operations-session-prompts.md`   | prompt a busy session, wait for a state, manage queued input, retry a prompt, or answer pending requests.                   |
| `references/runtime-operations-session-history.md`   | find a past conversation, read retained history, or act on a refused session store.                                         |
| `references/runtime-operations-session-catalog.md`   | use labels, folders, the board, catalog pages, rename and reparent, pull request facts or session changes.                  |
| `references/runtime-operations-context-usage.md`     | read context, tokens or cost, or compact the context of a session.                                                          |
| `references/runtime-operations-rewind-fork-move.md`  | rewind, continue or fork a session, move it to a different computer, or use side chats.                                     |
| `references/runtime-operations-subagents.md`         | read session lineage, or manage subagents and governed children from the CLI or HTTP.                                       |
| `references/runtime-operations-always-on.md`         | operate always-on instances, their checks, limits, peers and standing context.                                              |
| `references/runtime-operations-providers.md`         | select model options, read provider usage or the provider proxy, manage ACP adapters, or sign in to Antigravity or Copilot. |
| `references/runtime-operations-projects.md`          | use the User scope, All projects, archived projects, project folders, HTML pages, `mcp serve` or onboarding.                |

The background processes of a session are in `references/native-tools-worktrees.md` (Session Processes).
