---
id: ET-session-input-mcp-projection
area: ET
title: Operate pending session input through the workspace MCP relay
persona: Ada
journey: J-operate-compozy-from-mcp-client
expected: A standard MCP stdio client can start compozy mcp serve for one workspace, discover the exact sessions/inputs list, replace, cancel, and promote Host API tools with schemas, call the list tool through the workspace binding, and observe no new compozy__ native tool IDs.
entry_points: compozy mcp serve --workspace; official-SDK MCP stdio client; compozy tool list -o json
qa_status: untested
bug_ids:
fix_status: fixed
retest_status: pending
fix_commits: final loop-lifecycle remediation commit
evidence: /Users/pedronauck/dev/qa-labs/compozy-release-runtime-startup-20260809-192742-317027-lab/qa-artifacts/qa/release-runtime-startup-evidence.md
last_report: docs/qa/reports/2026-08-09-release-runtime-startup.md
overlaps: ET-workspace-host-api-mcp; RT-019
---

## Attributed pending inputs

List mixed queued inputs through the workspace MCP relay. Compare peer origin, extension
provenance and daemon wake kind with the HTTP list. A forbidden edit or promotion leaves the
entry and its attribution intact. Retain the supported cancellation path for lifecycle callers.

QA impact 2026-08-04: the durable session-input Host API methods became canonical in PR #304, but
the MCP projection decision table omitted all four methods and caused `compozy mcp serve` to fail
closed during startup. This scenario owns that cross-surface seam without replacing the broader
workspace-relay or busy-session journeys.

Passed 2026-08-04 in a fresh isolated lab. The official Go MCP SDK discovered all four tools with
object schemas, created a real workspace-bound session, and received `{"inputs":[]}` from the list
tool. An independent CLI read observed the same active session before cleanup. The native registry
reported 238 tools and zero `compozy_host__` IDs.

Walk the scenario through the built CLI and an unmodified official-SDK MCP client. Require all four
tool names, valid input schemas, a successful workspace-bound list call, a clean relay exit, and a
native registry read showing that no `compozy__*` IDs were added by the Host API projection.

QA 2026-08-09: the official Go MCP SDK initialized the current-source `compozy mcp serve`, discovered
all four session-input tools, created and independently read session `sess-535e26a44ff986b5`, and
confirmed 248 native tools with zero `compozy_host__` IDs in a fresh isolated lab.

QA impact 2026-11-17 (#1794, daemon CPU hot paths):
A hosted poll reuses its bind projection until the epoch changes or the existing three-second fallback expires. Fallback still rechecks native availability without a generation; shared publication retains the class/epoch fence and clones at ownership boundaries. The targeted runtime walk covers deny edits, approval and a narrowed child.
See [targeted runtime evidence](../reports/2026-11-17-daemon-cpu-hot-paths.md).

QA impact 2026-12-24 (hosted poll cadence):
The three-second fallback applies only during a turn. Between turns the fallback is 30 seconds, and the start of a turn reads the projection at once. Change a tool input that has no epoch while the session is idle, send a prompt, and confirm that the agent lists the current tools in that turn. This walk is not done yet.
