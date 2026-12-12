# Goal report exposure — first-turn provider walk (2026-12-10)

Head: `99c4b120487b96b877b067ab684d1d3be64ce084` (`spec/goal-report-exposure`).

## Setup

- Fresh targeted QA lab with its own `COMPOZY_HOME`, Unix socket, HTTP port and provider home,
  allocated before boot by `eng-qa-bootstrap` (`goal-report-exposure-99c4b120-20261210-174409-864165-lab`).
- CLI built from the head (`go build ./cmd/compozy`, version `0.8.5`, commit `99c4b120`).
- Workspace agent `goalqa` declared `toolsets: ["compozy__loops"]`, `permissions: approve-all`.
- Goal node with `max_turns: 1`, objective ordering `compozy__goal_report` before any other tool,
  and a `command` judge (`true`) so the judge cannot mask report delivery.

## Provider availability

- Codex CLI was authenticated on the host but the workspace returned `usageLimitExceeded`
  ("Your workspace is out of credits") before the Goal turn could run.
- Claude Code was selected next and returned `account_on_hold` ("Your account is on hold").
- The walk therefore used the host-authenticated Google Antigravity CLI (`agy`, provider `agy`,
  model `claude-opus-5-5`), a real ACP provider, without copying credentials out of the lab.

Both first attempts are external account blockers; they are not code failures and their runs were
left in `needs-approval` without approval.

## Result

- Run `looprun-f4962b165c903ed9` (`goal-report-agy-qa`) reached `done` / `complete`.
- Daemon log recorded `session.mcp_reload` for `sess_fc9f0f37892e913699bf4ff37821cc84` with
  `reason: native_fingerprint` and `outcome: applied` before the Goal prompt.
- Goal turn 1 (`goal-prompt:5ce92729…`) emitted the first `tool_call` for
  `mcp__compozy-hosted-tools__compozy__goal_report` before any other tool.
- The first call was rejected by the tool input schema (unexpected `summary` field). The provider
  read the exposed `compozy__goal_report.json` schema and retried in the same turn; the retry
  completed and the result recorded the report with `evidence_ref: sha256:c529dd4c…`.
- The `done` status of the command judge is not used as evidence; the accepted tool call is.

## Files

- `run-proof.json` — run metadata, MCP reload fact, and the Goal-report tool events (trimmed from
  `compozy session events`).
- `qa-audit-report.md` — strict QA evidence audit for the lab (`PASS`, 0 blockers, 0 warnings).
