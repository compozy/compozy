# Native Tools: Monitors

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Monitor Tools

Monitor tools, also in the `sessions` toolset: `compozy__monitor_create`, `compozy__monitor_list`,
`compozy__monitor_cancel`. A monitor is a daemon-owned watch that wakes the bound session with a new
turn when it fires, which is the only way background work can resume you after your turn ends. Use one
for every wait on external work, inside or outside your turn; `terminal.md` describes the shell-wait
guard that refuses `gh run watch`, long `sleep`, and polling loops, and points `gh pr checks --watch` here.
Claude provider-native subagents share the parent's MCP session identity and cannot receive their own
monitor wakes. A provider PreToolUse hook refuses their registrations when `agent_id` is present.
Return pending work and any terminal ID to the parent for monitoring and resumption, or use a separate
CompozyOS child session. Parent-session monitors are unchanged.
Provider-internal background shells, monitors, scheduled wakeups, and "I will report back" promises
cannot start a CompozyOS turn. `kind="terminal"` watches a `terminal_id` (from `terminal_exec` with
`still_running`, or `terminal_open`) until `until="exit"` (default) or `until="match"` with a Go
regular expression `pattern`; `timeout_seconds` defaults to 1,800, caps at 21,600, and the monitor
still wakes you on timeout. `kind="timer"` fires once after `delay_seconds` (5 to 86,400).
`kind="session"` watches 1 to 32 other sessions authorized by workspace access policy in `target_session_ids` until `until="all"`
(default) or `until="any"` of them reach `states`, then wakes you once with each target's state. `states`
defaults to `idle`, `waiting-for-input`, `waiting-for-auth`, `needs-attention`, `stopped`, and `failed`,
and also accepts `hung` and `next-idle`. `done` counts as `idle`.
Use `states: ["next-idle"]` to wait for a new settlement after registration. Do not combine it with `idle`.
Each target must finish a new turn and have no queued input or open work to count as idle.
Targets are read as they are now, not as a history: one
that passed through a state and moved on has not reached it. A target that is stopped, failed, archived, or
deleted (`gone`) always counts, so it cannot leave you waiting. A live target whose last turn ended with
an error reads `failed` and counts too. A target a daemon restart stopped without
resuming reads `interrupted`: it ends an `all` condition, and satisfies `any` only if `stopped` is selected.
A target with its own open work reads `waiting`, and one with queued input reads `running`; neither counts
as idle. `timeout_seconds` defaults to 7,200, caps at 21,600, and the
monitor still wakes you on timeout, up to 8 seconds late so it can read the targets once more, with the
targets that did not settle. A state that could not be read is reported as last known and never counts. A condition that already holds
fires at once.
Session target registration is a read: same-profile `approve-all` works across workspaces, and
cross-profile watches follow the read policy too. Self-targets remain refused. Access is checked again
before delivery and monitor results, including authenticated HTTP/UDS reads and retained or replayed wakes. If access was revoked,
the wake reports `access_denied`, replaces denied target data with `unknown`/`matched: false`, and omits
its name. Cross-scope names are secret-redacted. Re-register after the operator restores access.

For `kind=session` or `kind=terminal`, set `computer` to watch targets on one linked computer.
Create a separate monitor for each computer. The monitor stays on your computer.
Loss of the link gives `unknown`. This state never satisfies the condition. The timeout still applies.
See `references/agent-reach.md` for remote commands and replies.

## Pull-Request Monitors

`kind="pull_request"` is the wait for a pull request's checks and reviews. The daemon reads the forge about
once a minute, with the forge extension's own credential, and runs no command or URL of yours. `branch`
defaults to the session's branch. For GitHub forks, use `owner:branch` with the GitHub account name
alone. An unqualified branch selects the base repository. The daemon trims surrounding whitespace and
rejects whitespace within the resulting selector. A default branch or a session with no branch is
refused. A missing pull
request is a wait, so you can register before opening it, and so is one that had already merged or closed
when the monitor first read it: a reused branch's old pull request is history, and only a pull request this
monitor saw open can end it. `timeout_seconds` defaults to 21,600 and caps at
86,400. One monitor fires many times and stays armed until the pull request merges or closes, the timeout
expires, you cancel it, or it reaches 64 wakes. It wakes at once when checks are already failing on the
head or the PR already conflicts with its base (with rebase guidance), then within about a minute of a
check newly failing and once per observed round when all checks finish, including if they are
already finished on the first read. A late check or rerun on the same head can trigger another
completion wake after pending checks, an increase in completed checks, or a changed failure result
at the same total. A rerun entirely between reads with an identical summary is indistinguishable. A
conflict transition wakes once and can wake again after a known clearance; unknown mergeability never
clears a conflict, including across restarts or forge outages. A new
review or unresolved thread on the current head wakes after 2 minutes of quiet, held at most 5, and the first
read is the baseline for reviews and threads. A new head wakes nothing by itself and drops pending
check and review activity from the old head. A conflict collected while an earlier wake awaits admission
survives a push on the same PR until a known clearance. A late review or thread on an old head wakes
nothing, though open threads
stay in the count each wake reports. The wake carries the pull
request, head, check counts, failed names, and new reviews and threads, in an entity-encoded untrusted
block, and says what the forge could not observe. It carries no review text: read the reviews yourself,
including review bodies, because follow-ups can live only there. You, not the daemon, decide when delivery
is done. Failed forge lookups are never check results: after 15 minutes of failures one wake reports
the forge unavailable and the monitor stays armed, and rate-limit retry times are honored. A failed read of
reviews alone keeps checks flowing, never counts as a baseline, and is reported the same way. A session
holds at most 8 active monitors, a terminal at most 4, and the daemon at most 256; a `pull_request` monitor
holds its slot for its whole life, and agent instance rotation waits while one is active. There is no generic
remote polling kind: wait on other remote work, such as a deploy, by running its bounded watch command through
`terminal_exec`, monitoring that terminal, and setting `timeout_seconds` past the expected wait.
Registering the same terminal condition (`terminal_id`, `until`, `pattern`, normalized timeout, and description),
the same branch for `kind="pull_request"`, or the same
session condition (targets in any order, `until`, `states`, timeout, and description) again returns the existing
active monitor rather than adding a second wake. After
`monitor_create`, do not poll or sleep: keep working on steps that do not depend on the monitor, and
end your turn only when every remaining step waits on a registered monitor or subagent. The wake is a synthetic `monitor`
message headed `[COMPOZY MONITOR - NOT USER INPUT]` with the monitor id, status (exit code, match,
timeout, timer, or pull request change), and an entity-encoded, untrusted output tail. Wakes pending for one session
merge into one queued entry, in firing order, and never take operator queue capacity. A busy session gets it
after the current turn, or injected into a turn past `session.messaging.queue_promote_after` when the
provider supports injection. An entry holding 64 wakes retries further ones for up to 15 minutes
(`status: "delivering"`). A `pull_request` wake instead keeps its place and message id for the monitor's life plus
those 15 minutes while later changes collect for the next wake, so a fact that leaves the forge meanwhile is still
reported.
Stopping the session on purpose cancels its monitors and drops their history, and a session stopped on
purpose is never revived. `monitor_cancel` only stops the wake, not the watched process; if its
durable write fails the call returns an error and a repeat retries it. Finished monitors stay listable for one hour.
A refusal to resume the owner leaves an `interrupted` result through the next turn. The session shows the `owner_*` reason.
The daemon compares the owner settings at shutdown with the settings at recovery.
Timers keep their deadlines. A delay above one minute adds the planned time and delay to the wake.
The daemon delivers a pending wake once without terminal output.
A `pull_request` monitor reads the forge before it checks the deadline. A change takes priority over a timeout.
A restart that ends a local terminal or browser watch reports `daemon_restarted`.
The command ended without an exit code. The wake includes the redacted command and working directory when available.
The monitor covers only the run that ended. Check the current run with `compozy__terminal_list`.
A marked command can start again automatically. Check for side effects before you repeat a command.
Use `compozy__terminal_read` with the earlier run number to read any saved output.
You can reopen a dormant browser tab.
A session monitor checks its targets again after recovery and keeps its deadline.
A shutdown never fires a session monitor. While an owner check is retried after a restart the monitor stays
listed as active; deleting a non-running owner in that window cancels its monitors at the next check (within
about 30 seconds). A transient failure is retried for at least 15 minutes from its first persisted failure.
Prompted monitor reads honor the exact saved `monitor_create` read grant from **Always allow**.
**Allow once** covers the current call only; wakes and later results need current authorization.
Deny-all, a rejected session, or grant revocation still hides the target. Immutable target ownership
survives restart and deletion, so a readable deleted target continues to report `gone`.

## Monitor Summary

Operators see `monitor_summary.active` on full session payloads (`compozy__session_status` with `result_view: "full"`) and can cancel monitors (no wake).
