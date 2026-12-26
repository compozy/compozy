# Native Tools: Worktrees And Processes

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Worktree Tools

Worktree tools: `compozy__worktree_list`, `compozy__worktree_inspect`,
`compozy__worktree_create`, and `compozy__worktree_remove`. List and inspect are read tools; create is
mutating; remove is destructive and approval-gated, and its opt-in `delete_branch` input also deletes
the local branch with the safety rules in `references/worktrees.md`. Remove takes `path` instead of
`ref` for a discovered (not adopted) checkout, exactly as `worktree_list` reports it; that form keeps
the branch and rejects `ref` and `delete_branch`. List excludes `removed` records by default; pass `include_removed: true` to read them. HTTP/UDS
uses `include_removed=true`, including All projects; CLI uses `worktree list --include-removed`.
All carry an explicit or caller-resolved workspace boundary. Adopt, creation cancel, exit planning/actions, exit cancel, and dismiss are
CLI/HTTP/UDS-only; read `references/worktrees.md` before using either path.

## In-place session worktree tools

`compozy__session_worktree_bind` and `compozy__session_worktree_unbind` belong to the sessions
toolset and have mutating risk. They preserve the existing session rather than creating a fork.
Use the live descriptors for `session_id`, workspace scope, `worktree` (bind only), and optional
`expected_worktree_id`. App tokens cannot invoke these operations. Only idle ordinary project user
sessions qualify; busy calls return `session_busy`, and stale expected IDs return
`session_worktree_conflict`. Read `references/worktrees.md` before changing a binding, then confirm
through `GET /api/workspaces/{ws}/sessions/{id}` or the workspace session list. The Web detail's `worktree_binding` availability is advisory; mutation
rechecks eligibility. Existing fork tools and commands keep their new-session behavior.

## Session Processes

Use `compozy__session_processes_list` with `session_id` (omitted selects the caller) to inspect
session-owned background commands, active tools, and native terminals. Rows carry exact `pid` and
`started_at`, `kind`, `attribution` (`env` or `lineage`), command, CWD, age, and listening ports.
Raw environments are never exposed. `trees` groups the rows into logical process trees: each has
`id`, `kind`, `root`, `lead` (the process that names it, the leaf of a `sh -c`/`bun run`/`npm run`
wrapper chain), `wrappers`, `members`, and the union of `ports`; every row carries its `tree_id`. A
browser and its helpers, including detached crash handlers of the same app bundle, are one tree.
Read `compozy__session_status` with `result_view: "full"` for this summary.
The session's `process_summary.trees` counts Background and Terminal trees; `background` and
`terminals` still count processes, with ports from that same population; foreground tools remain in
the detailed list. Catalog changes invalidate it.

`compozy__session_processes_terminate` accepts either `all: true` or a nonempty `targets` array of
`{pid, started_at}` copied from the list. Never terminate by PID alone. Each target stops every
verified member of its tree, root first, and returns one result per member. One call closes its
Terminals first. Its other processes share one period of three seconds to exit before a forced stop.
`all: true` stops every Background and Terminal tree and leaves tool calls still running in the turn; add
`include_tools: true` to stop those too. Stop, archive, and delete cleanup include tools. It is a destructive tool,
subject to the current permission/approval policy and session workspace/profile boundaries. Agent
leaders and the daemon remain protected. Verified group members are signaled individually to
exclude later group joiners. Native terminals close through the terminal manager.
Inspect every result: only `terminated` and `already_exited` confirm completion;
`identity_mismatch`, `failed`, and `unproven` require inspection. Audit event:
`session.processes.terminated`. After session deletion, read this event in the original workspace and profile.
The event omits the deleted session ID and error text.

Stop and archive native tools accept `processes: keep|terminate`; omission means keep. HTTP/UDS stop
places it in the JSON body with `wait`; archive and DELETE place it in the query. CLI stop, archive,
and remove accept mutually exclusive `--keep-processes` / `--terminate-processes`. A failed
ownership refresh does not block keep. Explicit termination rejects unsupported inspection before
the lifecycle mutation, and accepted cleanup survives client disconnect with a bounded lifetime.
CLI process termination reports an error on unsupported hosts. Read through
`compozy session processes <id> -o json`; terminate with `processes stop <id> --all` (add
`--include-tools` for in-turn tool calls) or the paired `--pid` and `--started-at`. Canceling a turn and idle release do not request cleanup.

The operator's **Processes left running** palette view spans stopped/archived/deleted/unknown
sessions. Its operator-only API is `GET /api/processes?all_workspaces=true&all_profiles=true&orphaned=true`;
`POST /api/processes/terminate` accepts exact `targets`, never `all`, including deleted owners.
`compozy process list --orphaned --all-workspaces --all-profiles -o json` reads the same inventory.

Environment markers are primary; durable exact-identity ancestry observations survive reparenting
and daemon restart. Boot re-verifies saved identities and prunes dead rows. Shared scans normally
run every five seconds on demand, with 250 ms tree observations during active tool calls. Windows
returns `supported:false`. macOS protected binaries that detach and change PGID before their first
observation cannot be attributed because XNU restricts environment reads
(https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/kern_sysctl.c, `sysctl_procargsx`).
A bare legacy marker for a missing session cannot establish profile ownership without a retained
observation; unknown owners need this daemon's home and profile markers.

Shutdown keeps detached session descendants. The daemon still closes native terminals during
shutdown; PTY survival across restart is outside this feature. Keeping never prevents a process
from exiting or receiving its parent's or terminal lifecycle's signals.

## Session linked work

`compozy__session_link` and `compozy__session_unlink` mutate only the calling session.
Inputs are `branch` (required), optional `repository` (normalized repository identity,
defaulting to the session project) and optional positive `pr_number`. They never bind
or move the runtime and never delete worktrees, branches or pull requests. Link
provenance is `agent`; automatic `compozy__worktree_create` links use `created`.
PR numbers and URLs refer to the project origin. A fork and its parent can have different PRs with the same number.
To link a PR from the parent repository, use a session in that project.
After a GitHub rename, refresh the PR to confirm the new URL. The saved project key stays the same.
Numbered links refresh only from the origin. Branch status can still refer to the parent repository.
A failed refresh preserves the last verified URL and checks across restarts. Refresh again before you rely on those checks.
Repository mismatch returns `session_link_repository_mismatch`. A PR from another head
repository returns `session_link_fork_unsupported`; providers that omit head repository keep
existing behavior. Status follows the branch: selecting another PR on an already linked branch
replaces its stored number. Local repositories support branch links without a forge.
Candidate page 1 may include one extra exact PR match; that match is omitted from later pages. Session reads carry
an additive `linked_work` summary (request `result_view: "full"` on native session tools) (`total`, `pull_requests`, `needs_you`, `lead`). Use the session
resource's `links` endpoint for the full list; child items carry `source_session_id`
and `source_session_title` and are read-only on their parent.
