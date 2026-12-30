---
id: RT-mcp-stdio-session-reuse
area: RT
title: Reuse one stdio MCP server process across discovery, status, and calls
persona: Dora
journey: J-offer-runnable-capabilities
expected: A slow-starting stdio MCP server launches once for repeated tool search, tool calls, and status probes; status reports ready; a crash backs off instead of relaunching per request and the status diagnostic carries the redacted stderr tail; daemon stop leaves no server process behind, and the home of the server stays for its next start.
entry_points: compozy tool search; compozy tool invoke mcp__<server>__<tool>; compozy__mcp_status; GET /api/settings/mcp-servers; compozy daemon stop
qa_status: pass
bug_ids:
fix_status: fixed
retest_status: pass
fix_commits:
evidence: docs/qa/reports/2026-10-31-issue-1068-stdio-mcp-reuse.md
last_report: docs/qa/reports/2026-10-31-issue-1068-stdio-mcp-reuse.md
overlaps: RT-mcp-dead-recovery
---

Configure a user-scope stdio MCP server that takes about 3 seconds to start and logs each launch.
Run five tool searches, ten tool calls, and one `compozy__mcp_status` probe. Confirm the launch log
has one entry, every call succeeds, and status reports `ready` with the tool count instead of
`call_timed_out`. Confirm the server's `HOME` sits under `$COMPOZY_HOME/mcp/homes/` and
`npm_config_cache` under `$COMPOZY_HOME/cache/mcp/npm`.

Make the server exit during a call. Immediately probe status and call again: no new launch occurs,
the call fails fast with `mcp_unreachable`, and the status diagnostic names the backoff wait and
includes the server's stderr tail with secrets redacted. After the backoff window, one call launches
the server again and succeeds.

Stop the daemon and confirm no server process remains and `$TMPDIR` gained no `compozy-mcp-*`
directories. The home of the server stays below `$COMPOZY_HOME/mcp/homes/`.

QA impact 2026-10-31 (#1068): new scenario. Walked on the branch build against base `37439a2c9`;
see the report for before/after launch counts and timings.

QA impact 2026-11-14 (MCP hot activation spec): A project-file stdio server waiting for approval is never launched by discovery, status probes or calls. Re-walk with an unapproved `.compozy/mcp.json` stdio server and confirm zero starts until **Allow** (ET-mcp-project-server-approval).

QA impact 2026-11-18 ([#1850](https://github.com/compozy/compozy/issues/1850))

Expire several caller budgets against a shared stdio child and verify it remains reusable. Repeat
with the child's own response timeout and confirm a cooldown, a named server and scope in logs,
and no restart before the cooldown ends. A tool call that reaches the executor's deadline counts
when at least half of its configured time budget was available after pool admission. Check a call
whose admission used most of the time budget and confirm it leaves the child reusable.

QA impact 2026-11-21 ([#1824](https://github.com/compozy/compozy/issues/1824))

With an isolated daemon and a local Unix socket fixture, configure a stdio server that defaults to
discovering the socket under `HOME`. Keep the listener under the fixture's operator home. Check
that discovery fails with the default arguments. Add the fixture's `--socket` argument and the
literal absolute path to that server, check that discovery succeeds, and invoke one of its tools.
Confirm a server without the override still uses an isolated home. The Go unit CI lane exercises
the socket failure and successful tool invocation in `TestStdioSessionPool`.

QA impact 2026-12-24 (MCP calls): new steps, not walked.

1. Declare a user-scope stdio server that writes a file into `$HOME` and prints its working directory. Call it,
   restart the daemon and call it again. The file is still there, and the working directory is the home of the
   server, not the folder in which the daemon started.
2. Declare the same server in a project with `"."` in `args` and no `cwd`, and allow it. It prints the project
   root, also from a session in a worktree. Set `cwd` to a folder of the project and check the new folder. Set
   `cwd` to `../other` and check that the save is refused.
3. Set `home_policy` to `operator` and check that the server sees the home of the lab operator.
4. Delete the server in Settings. Its folder below `$COMPOZY_HOME/mcp/homes/` is gone.
5. Set `tool_timeout = "5s"` on the server and call a tool that waits for 20 seconds without progress. The agent
   reads a message that names the server, the limit and `tool_timeout`. Call a tool that waits for 20 seconds and
   reports progress each second. It returns its result. The process stays the same in both cases.

QA impact 2026-12-24 (process group of a stdio server)

Configure a stdio server through `sh -c` that starts a second process, for example
`sleep 600 & exec <server>`. Run one tool call, and then stop the server in three ways: wait for
`idle_timeout`, change its definition, and stop the daemon. After each stop, confirm that the server and
the second process are gone. The unit cases "Should stop the child that a pooled server leaves behind"
and "Should stop the child that a server for one call leaves behind" in `TestStdioSessionPool` own the
invariant. Lab walk pending.

### Saved MCP lists after a restart

Use two tool descriptions for this check.

- `element_token: AX action path`
- `instead of carrying a token: role (button, textfield, link, checkbox)`

1. List a stdio server that records process starts and tool calls. Stop the daemon.
2. Start the daemon with the same home. Confirm that the list appears without a process start.
   Check both descriptions in the hosted MCP client. Each must retain its original text.
3. Call a tool. Confirm one process start and the expected result.
4. Repeat with a destructive replacement for the same tool. Confirm the new approval text before any call reaches the server.
5. Change the input schema. Confirm the daemon rejects old input. Remove the tool and confirm the unknown tool error.
6. Switch profiles. Confirm that the second profile cannot read the first list.
7. Change the account and restart. Confirm that the list excludes tools from the previous account.
8. Stop the daemon without a clean shutdown. Confirm that it discards the saved lists at startup.
9. Refresh an HTTP access token. Confirm the same MCP session uses the new header on concurrent calls.
10. Change accounts. Confirm a new HTTP session. Sign out during connection setup and confirm waiting calls fail.

The lab walk is pending.
