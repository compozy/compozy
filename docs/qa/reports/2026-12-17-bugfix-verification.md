# Session and runtime verification — 2026-12-17

The original selection contained 29 Bug issues. The scope also includes the account report [#2339].
Each row identifies the affected operation. Prior fixes keep their own PRs.
The [impact audit](../../_memory/change-impact.md) lists the affected contracts.

## Operator journeys

| Report | Result |
| --- | --- |
| [#2339] Account after sleep | The daemon records a refresh operation before it sends the request. The same device can recover the current successor after a lost reply. |
| [#2333] Retained history at boot | [PR #2334] owns the projection repair deadline. This branch avoids a second implementation. |
| [#2332] Windows process reconciliation | The daemon checks whether the recorded process exited. A live process that denies access still returns an error. |
| [#2329] Remote palette | A peer that loses session scope disappears from the results and cache. Other peers retain their rows. |
| [#2327] New label group | A new first page shows loading after recovery. A 503 offers one Retry action. Only a new denial shows the access note. |
| [#2326] Offline label counts | A continuation cannot make a first page from before a denial eligible for offline counts. |
| [#2325] Purged label reads | Cancellation leaves queries idle. A repeated denial preserves later recovery requests. Unobserved entries can expire. |
| [#2319] Loop worktrees | [PR #519] covered Loop dispatch. This branch also resolves the session directory and hosted extension calls. Missing design inputs stop without transport retries. |
| [#2298] Claude hosted tools | Windows uses the loopback bridge by default. Direct Node package commands also require a bind. Explicit transports remain effective. |
| [#2297] Claude package install | A launch timeout no longer interrupts the shared npm install. Installation has its own deadline. Explicit cancellation still stops the work. |
| [#2294] Windows 10 startup | The file opener resolves a local drive to its volume device before the protected open. It still rejects reparse points. |
| [#2293] Check-in triage | Non-text updates no longer truncate the reply. Actual tool boundaries still separate messages. |
| [#2260] Transcript images | The local renderer can display a public HTTPS image whose host omits CORS headers. The daemon limits requests, formats, redirects and bytes. |
| [#2253] MCP diagnostics | Settings and session panels distinguish authentication, transport, timeout, command, schema and response size failures. |
| [#2232] Asynchronous answers | The prompt owner checks both handoff points. Accepted answers can resume across teardown without a second delivery to a live turn. |
| [#2230] Extension bindings | A new binding restarts the affected subprocess, including a development link. The live test no longer requests a reload. |
| [#2229] Hidden tooltips | The charts expose a status region only for the active point. Keyboard and pointer activation still work. |
| [#2226] Source replacement | The store guards a pending switch, clears stranded chains and follows plain continuations when it checks for an active replacement. |
| [#2213] Failed tool glyph | [PR #2282] positioned the glyph before the controls. The existing browser test checks pointer and focus behavior. |
| [#2212] Inline code | Both text densities use less horizontal padding. The transcript story includes adjacent punctuation. |
| [#2207] Unsaved edits | Stay preserves the editor and permits a later update. Leave installs the update. Waiting for a decision does not consume the restart deadline. |
| [#2186] Codex package install | The same bounded preparation protects Codex. A cold npm installation completed and ACP initialization succeeded after the first caller stopped waiting. |
| [#2177] Antigravity login | [PR #1913] already uses the official CLI. Settings and CLI now identify a missing standalone override. Intentional commands keep their account. |
| [#2172] Model selection | A timeout in `set_config_option` retains its cause. An unsupported model still reports the available choices. |
| [#2171] Worker lifetime | [PR #2182] removed the Tasks starvation worker. Loop workers renew action leases. The former 15-minute reaper no longer owns these sessions. |
| [#2142] Daemon CPU | [PR #2143], [PR #2149], [PR #2255] and [PR #2299] covered workspace registration reads and hosted index reuse. The branch keeps these paths. |
| [#2012] Always-on roots | The existing filter excludes the instance main session by ID. A new browser test checks another root in List and Kanban. |
| [#1813] CI retry ledger | Observers now receive the released turn state. Move and provider tests wait for the correct response and model. The timed hosted route runs in a separate process on its assigned shard. A pending read cannot delay the terminal close at lease expiry. |
| [#1790] Performance census | [PR #2304] deferred secondary views. This branch also avoids mounting an empty desktop before the first layout. The original restore and median limits apply. |
| [#1433] SQLite controls | The experiment upgrades only an isolated copy. Session writers stagger periodic and idle checkpoints. The historical core COMMIT still lacks a trace. |

## Checks on the changed paths

Counts are passed / failed / skipped. Go counts include named subtests.
Focused runs overlap. Repeated runs measure stability and do not increase the number of unique scenarios.

| Journey and evidence | Counts |
| --- | ---: |
| Théo, returning session user. [Sign-in](../scenarios/RT-sign-in-existing-install.md) with PostgreSQL and a simulated 18-hour interruption | 27 / 0 / 0 |
| Cloud and daemon, lost response after commit, 18-hour pause, three repetitions with the race detector | 6 / 0 / 0 |
| Cloud device sessions, daemon account and required sign-in suites | 23 / 0 / 0 |
| Bruno, delivery builder. ACP model, negotiation, streaming and session tests | 120 / 0 / 0 |
| Adapter installation with a cold npm cache | 50 / 0 / 1 |
| Claude with an expired caller, then with a missing SDK in a separate npm cache | 4 / 0 / 0 |
| Hosted bridges and provider startup | 67 / 0 / 2 |
| Bridge deadline, Node entry point and MCP transport cases selected for Windows, on macOS | 23 / 0 / 0 |
| Source lineage and worker projection | 9 / 0 / 0 |
| Fork after a computer move with real Git worktree capture, three repetitions | 18 / 0 / 0 |
| [Live extension](../scenarios/ET-transcript-components.md) and manager binding tests | 53 / 0 / 0 |
| [Worktree calls](../scenarios/ET-open-design.md) and extension execution | 48 / 0 / 0 |
| Bundled Open Design subprocess with a managed worktree and a workspace subdirectory | 2 / 0 / 0 |
| [Clarification](../scenarios/RT-session-clarification-roundtrip.md) handoff at both race points, 12 repetitions | 156 / 0 / 0 |
| Handoff with separate or combined chunks on one, four and 16 processors, 100 repetitions each | 1,800 / 0 / 0 |
| Antigravity CLI and daemon with an ACP fixture | 124 / 0 / 0 |
| Public image route and access controls | 151 / 0 / 0 |
| MCP read models and discovery | 115 / 0 / 0 |
| MCP discovery with an oversized HTTP response | 4 / 0 / 0 |
| MCP panels | 108 / 0 / 0 |
| Iris, remote operator. [Palette](../scenarios/ET-palette-sessions-view-switch.md) access changes | 25 / 0 / 0 |
| [Label reads](../scenarios/ET-session-labels.md), cache and grouping | 123 / 0 / 0 |
| List, sidebar, modal and head recovery after the duplicate action fix | 309 / 0 / 0 |
| Kanban, pending and failed reads with earlier denials | 10 / 0 / 0 |
| Sol, keyboard user. Charts and inline code | 42 / 0 / 0 |
| Browser sessions, roots, palette, labels, clarification, update and subagent journeys with retries disabled | 11 / 0 / 0 |
| Packaged macOS [restart and quit](../scenarios/APP-desktop-unsaved-unload-prompt.md) | 3 / 0 / 0 |
| Web unit suite | 11,301 / 0 / 0 |
| UI package | 1,270 / 0 / 0 |
| TypeScript client | 55 / 0 / 0 |
| Documentation site | 407 / 0 / 0 |
| Desktop unit suite | 448 / 0 / 1 |
| Session end notifications, handoff and extension lifecycle | 99 / 0 / 0 |

The Go skips are subprocess entry points. The desktop skip is platform-specific.
The Windows packages cross-compiled for amd64. The local machine did not run the original Windows 10 build or a live Windows provider account.
The account test used a real daemon, a local cloud replica and PostgreSQL. The proxy lost the first response after commit.
The settings route returned 200 during the interruption and after recovery. The device list retained the original device.
The cloud recorded one rotation across both requests. The clock advanced by 18 hours. It does not simulate the Mac power controller or change a production sign-in.
Three other integration cases returned HTTP 401 before the fix. They passed after the change.
They cover an epoch change from a different device, a sign-out with the immediate predecessor and mixed refresh clients.
The cloud now stores the operation digest and the rotation epoch with the successor digest. The credential format stays the same.
In a PostgreSQL upgrade check, migration 14 preserved the existing session and created no synthetic operations.
Deleting the session also deleted its recovery record. The account and daemon checks passed 49 / 0 / 0.
Apply Cloud migration 14 before the server rollout. Long interruptions require the new server on all replicas.

A separate test on `2398806cd` closed the HTTP connection after the server committed the refresh.
The client recovered after 18 hours with and without a daemon restart. It also recovered after 48 hours with a restart.
All three cases retained the device and verified the next refresh. The test overlay passed 4 / 0 / 0 including its parent.

### Upgrade and rollback

A Cloud test used the previous server at `557d2dabf` and the current server with the same PostgreSQL database.
The client lost the first response. Each retry used a fresh proof from the same device.
The simulated clock covered both sides of the two-minute boundary. The four checks passed 4 / 0 / 0, including the parent test.

| Retry delay | Replica handling the retry | Retry status | Subsequent status on the current replica |
| --- | --- | ---: | ---: |
| One minute | Previous | 200 | 200 |
| 18 hours | Previous | 401 | 401 |
| 18 hours | Current | 200 | 200 |

The legacy replica revoked the session after a delayed retry. The upgraded replicas returned the same replacement.
Verify every replica before clients send rotation IDs. See the [Cloud rollback procedure](../../runbooks/cloud/rollback.md).

Two local upgrade runs each passed 1 / 0 / 0. Both used isolated homes, real daemon binaries and the same workspace across restarts.
The database passed the integrity check before and after migration 256. This path created no automatic backup.
The older daemon refused the upgraded database. The compatible binary retained the workspace.
The older binary served the same workspace from the complete cold copy at schema 255.

The complete backup example also passed twice on macOS with paths that contained spaces.
It preserved hidden files, configuration, profiles, agents, skills, extension data, session files and symbolic links.
Each run started a schema 255 daemon on a separate copy and verified the workspace ID.
Three Linux file checks covered the private destination, sidecars and refusal of a destination under the source.

### Antigravity command selection

The original configuration was unavailable. A scripted ACP provider advertised the four reported methods and the server name `agy_acp_server.par`.
Both version 0.8.4 and the current CLI used `agy acp` with the built-in settings.
Each sent one `authenticate` request with `oauth-personal`. Both went from `needs_login` to `authenticated`.
Only explicit command or login overrides reproduced the standalone lookup in these tests.
Those cases also reported a missing executable during inspection, unlike the original report.

The baseline and current daemon tests each passed 4 / 0 / 0. They did not use a live Google account.
The CLI and Settings API returned `inspect` for both obsolete commands. A missing built-in CLI still returned `install_cli`.
Focused provider tests passed 193 / 0 / 0. Browser state and component tests passed 43 / 0 / 0.
Chromium showed the setting name and the recovery command at 320 and 1680 pixels in both themes.
Resetting the provider restored `agy acp` and the built-in source. This journey passed 1 / 0 / 0.

### Review checks

These runs include the changes from [PR #2348](https://github.com/compozy/compozy/pull/2348) where they affect the session list.
The suite counts overlap the earlier checks.

| Test | Passed / failed / skipped |
| --- | ---: |
| Refresh replay after a second device changed the account epoch, sign-out and rotation storage | 18 / 0 / 0 |
| Worktree replay in the session manager | 51 / 0 / 0 |
| Clarification delivery during handoff, saturation and overlapping answers | 150 / 0 / 0 |
| Prompt setup and resume after the return type changed | 63 / 0 / 0 |
| Installer deadline renewal after the operator decision, CLI | 7 / 0 / 0 |
| Packaged macOS restart and quit | 3 / 0 / 0 |
| npm preparation, shared installation and process shutdown | 54 / 0 / 0 |
| Cold Codex installation and Claude repair with a missing SDK | 6 / 0 / 0 |
| Image response limits, including a reader that stops accepting data | 39 / 0 / 0 |
| MCP authentication and transport classification on the current exchange | 112 / 0 / 0 |
| MCP failure codes, SQLite upgrade, catalog and daemon | 192 / 0 / 0 |
| Label groups, denial, eviction and recovery | 176 / 0 / 0 |
| Image, avatar and chart components | 65 / 0 / 0 |
| Existing List, Kanban, label editing and two-window browser journeys, retries disabled | 4 / 0 / 0 |
| Chart accessibility checks in Chromium | 4 / 0 / 0 |
| Browser profile recovery and browser plus Electron media checks | 2 / 0 / 0 |

SQLite migration 256 adds a reason code to the saved MCP failures. The upgrade preserved the existing diagnostic and timestamp.
For an old record without a code, the UI does not infer a key problem from text.
A replacement HTTP client records the current connection error. A previous authorization rejection cannot replace that result.

An accepted clarification keeps its prompt slot while the provider sends buffered output.
The regression tests force the first oversized event and a full queue. Both paths report a delivery failure.
A second answer cannot replace an answer that is in transit.

### Follow-up checks

The following runs overlap. Go totals include each test and its subtests.

| Check | Passed / failed / skipped |
| --- | ---: |
| Account storage, including a simulated Secret Service outage | 55 / 0 / 0 |
| npm bridge detection, package flags and local binaries | 15 / 0 / 0 |
| Claude installation with `-p`, interrupted caller and incomplete SDK | 2 / 0 / 0 |
| MCP restart diagnostics, transport retries and Loop worktrees | 117 / 0 / 0 |
| Local image route, app tokens and browser admission | 81 / 0 / 0 |
| Public image and three avatar types in Chromium and Electron | 1 / 0 / 0 |
| ACP package with integration tags and the race detector | 1,195 / 0 / 2 |
| Separate Codex cold installation with the registry enabled | 2 / 0 / 0 |
| ACP and session admission, commands, fatal errors and compaction | 274 / 0 / 0 |
| Clarification replay, 25 repetitions with the race detector | 350 / 0 / 0 |
| Session ownership and rollback, five repetitions | 35 / 0 / 0 |
| Daemon clarification and compaction journeys, including a wait over 60 seconds | 18 / 0 / 0 |
| Browser clarification journeys with retries disabled | 4 / 0 / 0 |
| Observer package with integration tags and the race detector | 166 / 0 / 0 |
| SQLite workload tests in Go and Python | 23 / 0 / 0 |

The ACP package skipped the opt-in registry test and a subprocess helper. The separate registry run used a clean npm cache.
The first account test simulated backend loss on macOS. The Linux test below used a separate session.
The image route refused app tokens without Origin, with the daemon origin and with an allowed app origin.
The operator loaded a 512-pixel PNG from a public host without CORS headers.

A delayed answer can claim the slot only if its predecessor still owns it or was the last turn to release it.
The tests replace the sink during replay. The new prompt receives none of the earlier tools, text or errors.
A failed original turn keeps the advertised commands. A failed attachment publishes the released catalog state.
Two new cases initially blocked during cleanup. The test now limits its admission hook to the resume attempt.
The four browser journeys passed. Teardown logged hosted MCP release warnings after the binding had expired.

### Session state and hosted tools

The original code lost queued commands in two cases. Arrival of a new prompt and detachment during replay each left an outdated command list.
A third test exposed a mode change that canceled only the previous triage prompt. All three tests failed before the fix.
The corrected router chooses one destination while it holds the prompt lock. It applies remaining session state after it releases the lock.
The process-wide triage check stops the prompt that owns the process when the check fails.

The daemon test used an isolated home, the real CLI, a scripted ACP provider and the real hosted MCP server.
The operator answered through the CLI. The adapter continued the live turn or sent a new turn before or after the original reply.
The test checked persisted text, tool ownership, completion events and an independent follow-up message.

A first run reproduced `hosted_mcp_run_required` during the transfer. A temporary Go overlay then delayed the original turn's cleanup by 400 ms.
With this delay, three of seven terminal calls on the old binary failed in the paired run.
The implementation now waits only after the adapter indicates a new turn. It verifies the run and generation before dispatch.
The race tests also cover a revoked bind, request cancellation, failed attachment and a different successor.
The production code has no added delay or retry.

The first corrected pair used commit `24eca1254`. Six journeys ran on the normal build and six ran with the same delay.
All 60 terminal calls during resumption and all 24 ordinary calls succeeded. The server rejected all 12 probes before the first prompt.
The two runs each passed 8 / 0 / 0, including parent tests.
Repeated race checks passed 370 / 0 / 0. Focused daemon and session tests passed 236 / 0 / 0.
The ACP, MCP and observer suites passed 1,816 / 0 / 2. They skipped the registry check and a subprocess helper.
A separate registry run passed 2 / 0 / 0.

A second set of tests paused the consumer during retirement and sent a newer mode and command list.
The previous implementation restored stale values. It also lost commands on overflow, reused a canceled successor and forwarded retired text on exit.
One consumer now applies session state in order across detachment. A full queue still fails the turn.
The repeated race checks passed 420 / 0 / 0. The session and daemon checks passed 154 / 0 / 0.
The broader ACP, MCP and provider checks passed 1,819 / 0 / 2.
The skipped checks were the registry check and a subprocess helper. The separate registry run passed 2 / 0 / 0.
The final normal and delayed builds each passed 8 / 0 / 0. The 12 journeys repeated all 96 expected terminal outcomes.

Configuration and mode changes now apply on receipt. Replaying a notification cannot replace a later control response.
A hosted approval retains the announced tool identity even if the handoff aborts.
Tests paused replay after the idle signal. Accepted output and any saturation failure reached the consumer before normal completion.
Process exit still closed the sink during the pause.
Ten race runs passed 300 / 0 / 0. The ACP suite passed 1,212 / 0 / 2.
The two skips were a subprocess helper and an optional registry check. The isolated registry run passed 2 / 0 / 0.

A late tool announcement reached a replacement turn if the original prompt closed during decoding.
The router now captures the prompt or handoff before it reads approval metadata.
A completed handoff can deliver to its live successor. A retired queue cannot send text during process exit.
A separate regression test changes the prompt before an invalid mode reaches the triage check. The check stops the current prompt.

A blocked replay outlasted its attachment budget even after an idle signal. It now reports a timeout after two minutes.
The clock starts after the start hook. Ordinary turns that complete replay retain their existing activity limits.
With 1,500 user echoes before the original reply, the daemon at `41967412a` logged 478 capacity errors.
Recovery repeated the original message on the resumed turn.
User echoes no longer occupy the queue. A full queue of actual updates still reports saturation.
The same script passed 8 / 0 / 0 with the daemon source from `8ddc0b703`.
A second build with the 400 ms delay passed 8 / 0 / 0. These counts include two parent tests per build.
The twelve journeys covered live steering, buffered output and late output. None persisted an echo.

Fifty race runs passed 2,050 / 0 / 0. Cross-package integration passed 329 / 0 / 0.
The ACP package passed 1,217 / 0 / 2. One helper runs only as a subprocess. The opt-in registry test passed separately, 2 / 0 / 0.
The four existing Chromium clarification journeys passed 4 / 0 / 0 without retries.
Each teardown stopped the session before proxy release. The proxy reported `hosted_mcp_bind_not_found` during cleanup.

### Linux credential storage

A disposable Debian container used a D-Bus session and the GNOME Secret Service. The cloud exchange and the clock were test fixtures.
The five stages passed 5 / 0 / 0. The client retained its login during the service outage and created no second credential file.
After 18 simulated hours, the restored service returned the original rotation ID. A separate headless login retained its selected storage after restart.

### Adapter installation

Two additional macOS checks used the ACP integration launcher with Node 26.14.0 and npm 11.21.3.
Each used a temporary home and cache. Neither required provider sign-in.

- The first Claude caller timed out after two seconds. The npm lock remained in place.
  The next launch completed in 11.18 seconds. ACP initialization completed in 2.73 seconds.
- The second check moved the installed Claude SDK into a temporary npm staging directory to model an incomplete install.
  npm restored the SDK. Launch took 5.31 seconds. ACP initialization took 4.98 seconds.

The process shutdown test stopped an active installer and waited for its child to exit.
A caller deadline alone left the shared install available to the next launch.

### Open Design execution paths

[PR #2331] covers generic JSON-RPC failures. The Open Design extension now returns a typed error, including when the design directory is missing.
A separate run of the Git integration fixture used the bundled Open Design subprocess and Node.
The two directories contained different versions of `docs/design/example/index.html`. The registered checkout had no copy at that path.
The Loop action returned each directory's expected digest. The hosted session call returned the worktree digest.
Missing files and missing design directories returned `tool_invalid_input` in both locations. All four cases had `retry=false`.
This check exercised the lint node and direct dispatch. It did not start a paid designer or critic session.

A separate replay test recorded three hosted launches for a session bound to a worktree.
Before the fix, the initial launch and the failed native load retained the worktree ID. The replay lost it.
All three now use the same launch identity. The worktree, idle release and native fork suites passed 51 / 0 / 0.
The daemon tests for worktrees, extension tools and Loop roots passed 23 / 0 / 0.

An isolated daemon test used the Open Design profile, a managed Git worktree and the ACP fixture with a missing native session.
Each checkout had different HTML at the same path. After idle release, the next prompt called the bundled lint tool.
The previous binary (eed7c3a0d) returned the registered file digest (d23ccf78). The corrected binary returned only the worktree digest (4eeaa39c).
Both files passed lint. Only the digest distinguished the two reads.

### Browser and desktop observations

- Chrome used an isolated daemon with two real label groups. The browser intercepted the denial, delayed read and 503.
  A fresh read recovered the first group. The new group showed loading, one Retry action and then the second group's rows.
  The button fit at widths of 320, 900 and 1680 pixels in both themes.
- When two profiles returned no rows, a third pending profile caused a false empty result.
  The separate and Together views now wait for that profile. The browser showed the loading state and no empty message.
- Chromium and Electron displayed a 512-pixel public image from a host without CORS permission.
  The browser used the local session route. It did not send a direct request to that host.
  The owner, table and timeline avatars also loaded through the local route.
- Four chart stories kept one polite live region. Active points exposed one status. Escape removed the status.
  The checks used the Chromium accessibility tree. They did not measure screen reader speech.
- In the packaged app, Stay kept the editor open. A later restart with Leave installed the staged update.
  A clean update and ordinary Quit also passed.
- In the always-on agent journey, the ordinary root appeared in List and Kanban.
  The instance main session stayed outside the ordinary session rows.

## Prior performance measurements

For [#2142], [the paired profile](https://github.com/compozy/compozy/actions/runs/47034118832) used 2,000 historical sessions and 20 live sessions.
[PR #2143] records 0.0213 cores during lookups and 0.0255 at idle, down from 0.199 and 0.0395.
The lookup samples spent no CPU time in workspace history. The test used a smaller MCP tool set than the incident.

## CI retry census

The seven-day [ledger][#1813] contained 89 entries. Of these, 34 Go tests and four browser tests had more than one recovery.
A recovered retry remains evidence of an earlier failure. The ledger stays open for the next census.

[PR #2307] addressed catalog polling and hosted tool list invalidation. Its consent test had 54 recoveries in the ledger.
[PR #2318] addressed Swarm wake ordering and other integration fixtures. The current runs include these changes.

The 76 Go entries include 64 exact names and nine tests that moved to another parent. All 73 passed.
The current Swarm and prompt-origin tests also passed. They cover the two earlier names for queued input and the ninth hop.
The Swarm test appears in the ledger under both names.
The [Windows runtime job](https://github.com/compozy/compozy/actions/runs/50180455088/job/154754696291) covered the remaining ConPTY entry.
Its nine Go runs passed 194 / 0 / 0 on eed7c3a0d. No Windows test required a retry.
The 13 Playwright entries include 12 browser journeys and one desktop journey. All 13 passed locally without retries.
The remote fixtures used a local PostgreSQL server and the test process's in-memory keyring.
The first local runs also exposed macOS path differences and a cleanup race. The results below include the corrected runs.

- An extension saw `running` in the last session change. The test reproduced that sequence before the fix.
  The daemon now publishes the released state only if the same prompt still owns the slot.
  The lifecycle test passed 36 / 0 / 0 across 12 repetitions.
- The provider picker listed the same model under Recent and its provider.
  Searching for the exact model ID resolves that ambiguity. The test still checks the provider and reasoning setting.
  The four recurring browser journeys passed 12 / 0 / 0 across three runs without retries.
- A cancelled computer move released the monitor input before its turn started.
  An immediate prompt could enter the queue with HTTP 202. The test now waits for the assistant reply and an idle turn.
  It still requires HTTP 200 and a new assistant reply. Both daemons stop before project cleanup. The move suites passed 18 / 0 / 0.
- A temporary directory alias on macOS changed the expected location of a retained skill.
  The fixture now resolves its root before each test. A separate window manager fixture uses a short socket name.
  The socket tests passed 30 / 0 / 0 under the canonical path. The four affected suites passed 66 / 0 / 1 under the alias.
- The update test started the observation deadline before it wrote the daemon records.
  Eight observations had no time left after the writes. The test now starts its one-second budget after setup.
  With a 1.05-second setup delay, all three cases and both parents failed before the change. All five passed after it.
  Forty repetitions without the delay passed 520 / 0 / 0. The production deadline did not change.
- A Loop supervisor published the command status before it started its idle child.
  A group signal during that fork left a live child in three of 100 trials. Each child belonged to the original process group.
  The supervisor now starts that child before it publishes the status.
  The same 100 repetitions passed 300 / 0 / 0. Four runs of the adapter and process probe suites passed 84 / 0 / 0.
  On Linux, immediate group cleanup left no live member in 80 trials with Dash and 80 with Bash.
  The [command cleanup scenario](../scenarios/LP-forced-cancel-owned-sessions.md#command-completion-and-process-cleanup) retains the exit code check.
- The group priority test could change priority before the shell finished its launch.
  Six of 350 repetitions failed on macOS. The fixture now waits for the group leader before it checks both priority changes.
  The same 350 repetitions passed 1,750 / 0 / 350. Only the Linux inheritance case skipped.
- On macOS, the system sleep process exposed none of the four session markers to the group scan.
  The test child now reports its PID after it starts. The scanner saw all four markers before and after the launcher exited.
  Reconciliation waited for the child to exit. The test passed 20 / 0 / 0 over ten runs. The Observe package passed 162 / 0 / 0.
- A move test read the journal between the abort and the provider resume. Its fixed wait could end before the writer deadline.
  The test now waits for the freeze task and checks that recovery finished. The production deadlines did not change.
  A separate check with a writer that waited the full seven seconds failed before the fix and passed afterward (2 / 0 / 0).
  The move and fork tests passed 51 / 0 / 0. The source suite passed 48 / 0 / 0 over eight further runs.
- A restored tab can replace the initial document after the first upgrade notice.
  The browser test now records each toast in tab storage. Three fresh starts and reloads passed without retries.
  The background role test uses a local ACP fixture without authentication and checks the saved model after reload.
- A live catalog read started provider discovery during a restart test, even with the periodic sweep disabled.
  The fixture now disables automatic discovery on reads too. Explicit refresh still works.
  The remote move fixture declares its model sources before launch. These controls avoid installing adapters during teardown. The catalog and restart run passed 52 / 0 / 0.
- The hosted webhook wait failed on a [CI worker](https://github.com/compozy/compozy/actions/runs/49976378828/job/154046708981).
  Repeated macOS runs passed 12 / 0 / 0 alone and 50 / 0 / 0 with sibling journeys.
  Linux runs with two and four Go processors passed 120 / 0 / 0.
  Those runs did not establish the cause of the earlier timeout. The deadline remains unchanged.

### Integration concurrency on this branch

Two tests passed on their second attempt in the [first full run](https://github.com/compozy/compozy/actions/runs/50180455088).
The [webhook request](https://github.com/compozy/compozy/actions/runs/50180455088/job/154752115215) exceeded its ten-second limit.
The [computer isolation test](https://github.com/compozy/compozy/actions/runs/50180455088/job/154752115407) exceeded the database shutdown budget.
Both test intervals overlapped multi-daemon moves in the respective Go event logs.

The local comparison ran three times per version with two Go processors, four parallel test slots, PostgreSQL and race detection.
Each run included computer isolation, hosted routes and checkout release. The timing probes used a temporary Go overlay.
A stack sample 355 ms into the slowest first webhook showed contention on the SQLite allocator mutex during loop insertion.
The original move slot now also covers these two fixtures until their daemons stop. Other tests can still run in parallel.

| Observation | Separate slots | Shared slot |
| --- | ---: | ---: |
| Passed / failed / skipped | 30 / 0 / 0 | 30 / 0 / 0 |
| First response byte for the first webhook, three samples, median | 115.752 ms | 31.135 ms |
| Global database close, nine samples, median | 714.969 ms | 277.420 ms |
| Slowest database close in the isolation test | 1,232.616 ms | 311.028 ms |

Neither local run reached a CI timeout. These samples show local contention. They cannot establish the full delay on either CI runner.
The change keeps the original assertions, server budgets, request timeouts and retry limits.

The [next full run](https://github.com/compozy/compozy/actions/runs/50195504097/job/154803530975) recovered one observer test on retry.
A zombie kept its process group visible. A Linux scan cannot confirm exit if another PID vanishes before it can identify that process.
With four concurrent process creators, the original check failed 11 of 16 times in an isolated Linux container.
The test now owns and reaps both group members. The first reconciliation after exit must still settle the session.
The same check passed 50 of 50 times under Linux load and 10 of 10 times on macOS. No retry or timeout changed.

The [third full run](https://github.com/compozy/compozy/actions/runs/50203252809/job/154829601066) needed a retry for the webhook.
The first request overlapped two other hosted route tests and the live placement test. Each started daemons outside the shared slot.
A local comparison used both suites with two Go processors, four test slots, race detection and a temporary timing probe.
The table shows the median time to the first byte of the first webhook response.

| Platform | Previous limit | All hosted routes | All hosted routes and placement | Passed / failed / skipped per configuration |
| --- | ---: | ---: | ---: | ---: |
| macOS, four runs | 69.519 ms | 34.194 ms | 26.902 ms | 24 / 0 / 0 |
| Linux, three runs | 107.083 ms | 37.142 ms | 26.245 ms | 18 / 0 / 0 |

The slot now covers all hosted routes and the live placement fixture. This reduces concurrency between tests that start multiple daemons.
On macOS, the four runs took 213 seconds with the new limit and 118 seconds with the previous limit.
No local request reached ten seconds. The comparison does not explain the full CI delay.
Both suites then passed 6 / 0 / 0 without the timing probe, with race detection and PostgreSQL.

The [next run](https://github.com/compozy/compozy/actions/runs/50209609235/job/154850730562) still needed one webhook retry.
The first delivery overlapped the signed approval test. That test starts three daemons and restarts the host.
A paired Linux run isolated the approval test with the same slot. Both configurations passed 12 / 0 / 0 across three trials.
The median time to the first webhook byte fell from 60.089 ms to 32.438 ms.
The comparison keeps the ten-second deadline. It does not reproduce the full delay on GitHub.
A local Linux container lacked Docker and a JavaScript package manager for two unrelated journeys.
The Linux shard recorded 74 / 3 / 0, including the parent failure for the missing package manager.
The macOS shard included both dependencies and passed 76 / 0 / 0 with timing probes.
After the approval change, the same shard passed 76 / 0 / 0 without probes or retries.
The two macOS runs took 379 and 404 seconds respectively. The shared slot can delay other database tests.

The [next retry report](https://github.com/compozy/compozy/actions/runs/50216916834/job/154874969600) still recorded one hosted webhook recovery.
Four affected Linux runs started other daemon labs during the signed request. The delay did not reproduce locally.
The integration runner now starts the hosted route in its own process on the same shard.
The subtests still run in parallel with the ten-second client deadline. The retry policy stays unchanged.

The scheduling suite passed 297 / 0 / 0. On macOS, the separate invocations passed 4 / 0 / 0 and 72 / 0 / 0.
Their test names matched the previous 76 exactly. No test ran twice. The invocations took 42 and 373 seconds.
The Linux-only SSH suite requires the Linux runner in both layouts.

On `41967412a`, the [Linux integration job](https://github.com/compozy/compozy/actions/runs/50223926460/job/154897964945) ran the hosted route separately.
The route passed 4 / 0 / 0 in 49.750 seconds. The remaining Cloud invocation passed 84 / 0 / 0 in 773.437 seconds.
The [retry census](https://github.com/compozy/compozy/actions/runs/50223926460/job/154910614828) collected zero recovery reports.

### Migration checks under load

The [migration shard](https://github.com/compozy/compozy/actions/runs/50228429581/job/154912591656) on `2398806cd` recorded one retry for the schema 256 test.
The first attempt failed on the read after 401.64 seconds. The retry took 2.54 seconds.
The test started a five-minute context before setup. The wait for an upgrade slot could consume that context before the read.

A local comparison held the only slot for 302 seconds. Both builds finished the upgrade.
The previous test failed on the read with `context deadline exceeded`. The corrected test passed 2 / 0 / 0 including its parent.
The test now starts the telemetry context when it binds the fixture. It starts a normal read context after the database opens.
The comparison used a temporary overlay. The shipped migration, assertions, timeouts and retry policy did not change.

### Daemon shutdown after a session move

The [Cloud integration test](https://github.com/compozy/compozy/actions/runs/50228429581/job/154912591841) on `2398806cd` verified the second move attempt.
The test then failed when a daemon closed its global database. The retry passed.
Two shutdowns in the event log lasted 5,265 ms and 6,766 ms.
Their end times and durations place the start of the move and account deletion shutdowns about 8 ms apart.

Go cancels the test context before it runs cleanup callbacks. All daemons in one fixture started shutdown together.
Each callback now cancels its own daemon and waits for it. Explicit stops still work during a test.

A temporary Go overlay measured the persistence phase of each daemon shutdown.
Three runs per configuration used PostgreSQL, race detection, two Go processors and four parallel tests.
The runs covered the move, account deletion, billing renewal and operator bridge.
Each row includes 30 shutdowns.

| Platform and fixture | Passed / failed / skipped | Shutdowns that overlapped a sibling | Median persistence | Maximum persistence |
| --- | ---: | ---: | ---: | ---: |
| macOS, original | 24 / 0 / 0 | 30 | 316 ms | 1,841 ms |
| macOS, ordered cleanup | 24 / 0 / 0 | 0 | 92 ms | 1,085 ms |
| Linux, original | 24 / 0 / 0 | 30 | 370 ms | 1,163 ms |
| Linux, ordered cleanup | 24 / 0 / 0 | 0 | 103 ms | 2,341 ms |
| Linux, ordered cleanup and shared slot for account deletion | 24 / 0 / 0 | 0 | 115 ms | 639 ms |
| Linux, account deletion and billing share the move slot | 24 / 0 / 0 | 0 | 77 ms | 268 ms |

Ordered cleanup removed the overlap within a test. The slowest Linux close took 2,341 ms in account deletion.
This test now uses the existing slot for session moves. Its slowest close took 204 ms in the next three runs.
The other tests can still run in parallel.
A separate run also put billing in the same slot. This serialized an unrelated test. The submitted change leaves billing independent.
No local run reached the four-second limit. The local timings cannot prove the exact cause of the delay on the runner.
The production code, timeouts, test selection and retry limits did not change.

### Terminal detach timing under a scheduling pause

The [Linux CLI job](https://github.com/compozy/compozy/actions/runs/50235822452/job/154936626388) on `946ffaa95` retried two cases.
The single-byte read reached its deadline. The client sent input instead of the detach frame for the second case.
Both initial attempts took 1.09 seconds. Both retries passed.

A temporary Go overlay set a 45 ms timer after the first byte. It then paused only the test process for 1.15 seconds.
The original tests passed 1 / 6 runs. The other five reproduced both errors. The runner did not record a scheduler trace.
All six runs passed with a controlled clock. The tests still send real WebSocket frames and check their contents.
They check the first write at 500 ms before EOF and a second key press at 250 ms.
Two overlays changed the timer to 490 ms and 501 ms. The test rejected both values.

With race detection, 100 shuffled repetitions on each platform passed 700 / 0 / 0 on macOS and 700 / 0 / 0 on Linux.
The full CLI terminal selection passed 62 / 0 / 0 on macOS. The production timeout and retry policy did not change.

### December 18 retry census

The [next seven-day census](https://github.com/compozy/compozy/actions/runs/50242340529) listed 91 entries. Twelve appeared and ten left the window.
Three existing counts increased. Two recurrent failures on [main](https://github.com/compozy/compozy/actions/runs/50232221210) had separate causes.

- The [terminal journal](https://github.com/compozy/compozy/actions/runs/50232221210/job/154924836963) recorded a system actor for a human command.
  The socket can accept input before the interactive shell starts. The 300 ms idle fallback can consume the actor before the shell marker arrives.
  The fixture now waits for actual command output. The echo cannot match the expected text.
  The probe and the journal command share the original five-second deadline. A seven-second startup delay still failed the test.
- The [recent errors query](https://github.com/compozy/compozy/actions/runs/50232221210/job/154924836273) used the general timestamp index.
  The maintenance pass could collect statistics after the first insert. SQLite retained that one-row estimate after the other inserts.
  The test now commits all three summaries in one transaction. SQLite still has to use the filtered index without a temporary sort.
  The assertion failed when a temporary copy lacked the filtered index.

Temporary Go overlays delayed shell initialization by 600 ms or ran `PRAGMA optimize = 0x10012` after the first commit.
Counts below cover the individual cases. They exclude the parent suites.

| Experiment | macOS before | macOS after | Linux before | Linux after |
| --- | ---: | ---: | ---: | ---: |
| Shell startup | 0 / 3 / 0 | 5 / 0 / 0 | 0 / 3 / 0 | 3 / 0 / 0 |
| Statistics after the first commit | 0 / 3 / 0 | 3 / 0 / 0 | 0 / 3 / 0 | 3 / 0 / 0 |

Both experiments reproduced the recorded errors. The original runners did not capture the timing of those events.
A [read-only terminal test](https://github.com/compozy/compozy/actions/runs/50232221210/job/154924836231) also recovered once on main.
The read and detach tests passed 900 / 0 / 0 over 100 shuffled repetitions with race detection.
The [Linux CLI shard](https://github.com/compozy/compozy/actions/runs/50241389233/job/154954758451) passed all nine read and detach checks without a retry.
With the updated fixtures, the UDS lifecycle suite passed 5 / 0 / 0 on each platform.
Twenty repetitions of the summary suite passed 60 / 0 / 0 on each platform.
The production code, database schema, timeouts and retry policy did not change.

### Terminal group close in Chromium

On `08325a9f7`, the focused browser suite recorded 98 / 1 / 0 with retries disabled.
After Cancel, the test opened the same menu while its first submenu was still closing.
Playwright found the previous **All tabs** item. Chromium removed it before the click.
The second action now waits for the first submenu to leave the document.
After Cancel, both terminals must still run. After confirmation, neither terminal can remain in the running state.

A temporary diagnostic repeated the cancellation and recorded focus changes and menu removal.
The original sequence failed on the first reopen in three separate runs.
The updated sequence passed all three runs. Each run canceled ten times and then confirmed once.
The original scenario with this change passed 5 / 0 / 0 without retries.
The production menu, animations and scenario timeout did not change.

### Remote terminal at lease expiry

The [bridge test](https://github.com/compozy/compozy/actions/runs/50263416165/job/155027598897) timed out after Cloud disconnected.
The controller dropped the route during a health check. The [retry](https://github.com/compozy/compozy/actions/runs/50263416165/artifacts/17214080585) passed.
The runner did not record how long the host held the session lock.

A temporary overlay delayed one host session read by 2.3 seconds after the outage.
The real controller, daemon and PostgreSQL ran the original test with its two-second WebSocket deadline.
All three trials timed out before the host sent the policy close.
The expiry tick now uses the same published lease as request admission.
It detaches expired streams under the session state lock. It sends the close after it releases that lock.
The host checks the lease again before it revokes stored sessions.

- The delayed read passed 3 / 0 / 0 after the change. Three more timed trials received `4402` after 103, 55 and 252 ms.
  Each trial also reached the `cloud` diagnosis.
- The lock regression failed on the previous code. It checks that a valid stream stays open and the expired session loses access.
  The expiry suite passed 200 / 0 / 0 with race detection on macOS and 120 / 0 / 0 on Linux.
- The host and controller suites passed 130 / 0 / 0 with race detection.
  Three runs of the unmodified bridge suite passed 12 / 0 / 0 with race detection.

## Desktop restore and switching

The [December 16 census](https://github.com/compozy/compozy/actions/runs/49734963476/job/153209898109)
and the [December 17 census](https://github.com/compozy/compozy/actions/runs/49992148236/job/154098302987)
each recorded five samples without retries. Both medians were 0 ms against the 50 ms limits.
The [earlier failure](https://github.com/compozy/compozy/actions/runs/49659382779) remains in the history for [#1790].

A [later reload](https://github.com/compozy/compozy/actions/runs/50216916834/job/154874969191) took 505 ms.
The test requires each of the five reloads to take less than 500 ms.
The desktop now retains its loading view during the initial layout read. Slow reads release the controls after 200 ms.
Setup, failed reads and later workspace switches do not wait. The command stream starts with its handler.

In Chromium, six paired reloads per version used fourfold CPU throttling and alternated which version ran first.
Median time from snapshot response to eleven tabs fell from 305.5 to 254.0 ms.
Median time from navigation to those tabs fell from 1,049 to 895 ms. These are diagnostic samples.
The existing E2E-023 suite passed 5 / 0 / 0 without throttling or retries.
The restores took 56.4, 47.2, 48.2, 47.9 and 46.8 ms. Both long-task medians were 0 ms.
The [Linux census](https://github.com/compozy/compozy/actions/runs/50223926460/job/154897965100) on `41967412a` passed 5 / 0 / 0.
Restores took 149.3, 131.7, 131.2, 182.9 and 125 ms. One switch took 56 ms. Both long-task medians were 0 ms.

The chrome hook suite passed 25 / 0 / 0. A separate browser test held the settings response until the controls appeared.
The same desktop element displayed all three tabs after release. A reload restored them in both themes at 320 and 1,680 pixels.
Two early probes tried to continue a browser request that Playwright had already handled. Starting interception on a blank document isolated the new navigation.
The isolated probe and a repeat with saved theme preferences each passed 1 / 0 / 0.

## Real daemon under SQLite load

The Linux lab used the public API, CLI and runtime with a scripted ACP provider.
All 30 streams completed. All 30 transcripts survived a clean restart.
The strict audit found no blockers or warnings. Both lab teardowns recorded `clean: true`.
The first teardown required `lsof` in the container. A fresh end-to-end run then passed without intervention.

| Operation | Samples | p99 (ms) | Maximum (ms) |
| --- | ---: | ---: | ---: |
| Catalog | 200 | 34.19 | 50.27 |
| Rename | 40 | 110.05 | 118.08 |
| Transcript | 3,000 | 36.34 | 52.18 |

## Paired SQLite load

The fixed control was `d35c63c9a9f70806583d8595f0279f78c5dff84f`.
The local candidate was `8f4177276661b6e51bf271438d6a42aad1c33fdd` before the branch rebase.
The experiment used Linux arm64, Go 1.27.3 and `GOMAXPROCS=2`.
The harness acquired migration authority only for the synthetic copy. The historical baseline retained its original open routine.

The experiment used 30 sessions with 1,000 turns each. Four balanced pairs ran for 30 seconds each after a five-second warmup.
Every sweep removed 43,169 rows. Each median throughput ratio met the 95% minimum.
The median transcript time divided by its budget was 0.1174. All four transcript controls completed.

| Pair | Baseline transcript maximum (ms) | Candidate maximum (ms) | Budget (ms) |
| --- | ---: | ---: | ---: |
| 1 | 243.358 | 89.791 | 1,000 |
| 2 | 186.669 | 145.096 | 1,000 |
| 3 | 252.204 | 75.457 | 1,000 |
| 4 | 120.280 | 195.322 | 1,000 |

Neither side had operation failures. The control had 54 passive checkpoint warnings and one long sweep.
The candidate had zero warnings. The upgrade preserved 830,020 rows, the Observe results and the retired sequence limit.
The SHA-256 digest across all columns stayed `e127f4cd408ae5bf01b7119d4d98108543a517cdc2c73547301befaeb742f944`.

A second run captured Go runtime traces during all four pairs. These measurements serve only for diagnosis.
All four transcript write controls completed. The candidate had no operation failures or warnings.
The control had 19 health failures, three summary failures and one transcript read failure.
It logged 81 passive checkpoint warnings, three long sweeps and 20 contention warnings.
Both separate syscall comparisons were incomplete. The experiment supports no claim about file-write volume.

The [GitHub acceptance job](https://github.com/compozy/compozy/actions/runs/50180492173) on eed7c3a0d also passed the four pairs and the 1 GB upgrade.
The fixed baseline had 267 operation failures across those pairs. It had 87 summary failures, 86 health failures and 86 interactive state failures.
Five transcript reads and three catalog refreshes also failed on that baseline. All four transcript write controls completed.
The candidate had zero operation failures, zero warnings and no throughput regressions. Its largest transcript write took 240.272 ms.
The upgrade retained all 830,020 rows and the same digest. The syscall traces did not support a byte comparison.

The [second GitHub run](https://github.com/compozy/compozy/actions/runs/50195518488) on `29f1606dc` preserved the same rows and digest.
The control had 923 operation failures and 1,190 warnings. All four transcript write controls completed.
The candidate had no operation failures, warnings or throughput regressions.
Its longest transcript write took 1,087.832 ms. The corresponding control took 1,752.879 ms.
A transcript write covers more work than a core database commit. It cannot identify the cause of the earlier commit delay.

Both binaries also ran a cancellation check with two sessions. Each process received SIGTERM during a five-minute trial.
Each stopped with an error, retained its trace and emitted no partial report. Both copies passed integrity checks and reopened.
A repeat on each used copy hit duplicate IDs. Trials on fresh copies completed with zero failures.

The [third GitHub run](https://github.com/compozy/compozy/actions/runs/50203277270) on `d69e8eaa6` preserved the same 830,020 rows and digest.
The control had six operation failures and 80 warnings. All four transcript controls completed.
The candidate reported no failures, warnings, invalid trials or throughput regressions. The maximum transcript write took 248.048 ms.
Each retention sweep removed 43,169 rows. The traces do not support a byte comparison.

The [fourth GitHub run](https://github.com/compozy/compozy/actions/runs/50209628019) on `38b75e690` retained 830,020 rows and their digest.
The control reported 1,096 operation failures and 1,335 warnings. All four transcript write controls completed.
The candidate had zero operation failures, invalid trials or throughput regressions. One session transcript commit produced a warning.
The slowest transcript write took 1,091.834 ms, within its paired limit of 1,521.371 ms. The traces do not support a byte comparison.

The [fifth GitHub run](https://github.com/compozy/compozy/actions/runs/50216937137) on `cb8a37e5e` preserved 830,020 rows and their digest.
The control had 181 operation failures and 290 warnings. All four transcript write controls completed.
The candidate had zero operation failures, warnings, invalid trials or throughput regressions.
Its maximum transcript write took 247.620 ms. Each sweep removed 43,169 rows.

The [sixth GitHub run](https://github.com/compozy/compozy/actions/runs/50223955637) on `41967412a` preserved all 830,020 rows and their digest.
The control reported 1,291 operation failures and 1,532 warnings. Its first pair lost one transcript write.
The candidate took 863.888 ms in that pair, below the absolute limit of 1,000 ms.
The candidate reported no failures, warnings, invalid trials or throughput regressions. Each sweep removed 43,169 rows.

### Simultaneous traces on `cb8a37e5e`

The [separate diagnostic](https://github.com/compozy/compozy/actions/runs/50217124716) recorded Go execution traces during all four pairs.
The diagnostic cannot establish acceptance. Four transcript writes in the last control exceeded their deadline while waiting for session writes.
The candidate reported zero operation failures and warnings.

The following observations use `UpdateSessionState` stacks. The Go trace clock snapshots align goroutine transitions with the transaction logs.
For each hold, subtract `elapsed_ms` from the log time and inspect syscall intervals on that goroutine.
Each listed `fsync` appears under `_walCheckpoint`. The last column counts retry failures that name the same transaction as owner.

| Control trace | Transaction | Goroutine | Hold (ms) | Checkpoint syncs (ms) | Retry failures |
| --- | ---: | ---: | ---: | ---: | ---: |
| `baseline-0.trace` | 24938 | 72810 | 1,916 | 723.7 and 1,121.9 | 81 |
| `baseline-2.trace` | 20264 | 72946 | 1,344 | 300.2 and 1,037.2 | 21 |
| `baseline-3.trace` | 22352 | 72917 | 1,026 | 341.6 and 673.1 | 17 |

The fixed control performed automatic checkpoints in the writer. The original issue commit and this branch disable those checkpoints.
The candidate had 37 system calls of at least 25 ms in the same operation. None was a checkpoint sync.
The longest was a 536.319 ms `pwrite` under `_walWriteToLog`. The longest admission wait was 560.258 ms.
On local Linux arm64, no candidate syscall in that operation reached 25 ms. Twelve control calls did.
These runs show variation between hosts. They cannot establish write volume or isolate the effect of runner hardware.

GitHub returned 404 for the original artifacts `13716188062` and `13717033637` on December 18.
The [recorded comparison](2026-11-03-sqlite-contention.md#unusable-transcript-controls-and-absolute-budget-proof-2026-11-12) and [issue evidence][#1433] preserve the failures.
The [original attempts](https://github.com/compozy/compozy/actions/runs/42710409599) lacked a simultaneous trace of the 1,030 ms core COMMIT.
The [previous investigation](2026-11-03-sqlite-contention.md#current-main-acceptance-follow-up-for-1433-2026-11-21) located a later telemetry delay in `fsync`.
Neither that measurement nor the new controls explain the historical core delay. No acceptance limit changed.

### Session checkpoint timing under synchronized writes

The [first uninstrumented run](https://github.com/compozy/compozy/actions/runs/50250131150) on `6201cd0a5` failed.
Control 0 missed 20 transcript writes. Its maximum could not set a budget.
The candidate took 1,090.622 ms against the absolute limit of 1,000 ms for that pair.
The candidate had no operation failures. Four session or telemetry warnings fit their complete controls in pairs 1 and 2.
The upgrade preserved all 830,020 rows and the digest across 28 columns.

A separate diagnostic in that run recorded two session commits of 1,159 and 1,163 ms.
During that interval, 20 session checkpoints had overlapping `fsync` calls. Three writer calls to `pwrite` took 897 to 902 ms.
The [traced comparison](https://github.com/compozy/compozy/actions/runs/50252900526) captured all eight trials on the same commit.
In each candidate trial, all 30 session checkpoint workers overlapped during the slowest transcript write.
The corresponding maxima were 888.3, 871.0, 862.4 and 869.9 ms.
Control 1 missed two transcript writes while waiting for the writer. Its incomplete maximum could not calibrate the pair.
Neither diagnostic counts as an acceptance pass. Neither recorded the original core commit.

Each session previously requested its first passive checkpoint after 128 writes.
The writer now uses the session ID to select the first threshold from 65 through 128 after open or idle maintenance.
Subsequent requests retain the 128-write interval. A batch that crosses a threshold still finishes before the request.
The checkpoint worker, admission deadline, idle truncation and close sequence stay the same.

Two local experiments used Linux arm64, `GOMAXPROCS=2`, 30 sessions, 1,000 turns per session and the same upgraded fixture.
Each arm used a five-second warmup and 30 seconds of measured load.
The first experiment recorded checkpoint entry and exit. Each row samples peak overlap when a checkpoint started within the measured interval.
This window missed the peak during the pause. The [full comparison](#session-checkpoints-after-a-shared-pause) includes the pause.

| Pair | Original | Staggered |
| --- | ---: | ---: |
| 1 | 30 | 2 |
| 2 | 30 | 2 |
| 3 | 30 | 1 |
| 4 | 26 | 2 |

The second experiment removed that instrumentation. An initial setup attempt refused an upgrade while a fixture reader held the source.
The measured runs used the harness's isolated copy, a fresh synchronized copy for each trial and alternating order.
Both arms used the same code except for the checkpoint schedule. This comparison isolates the change from the older GitHub baseline.

| Transcript writes | Original | Staggered |
| --- | ---: | ---: |
| Pair 1 maximum, ms | 111.931 | 89.893 |
| Pair 2 maximum, ms | 185.424 | 106.970 |
| Pair 3 maximum, ms | 136.188 | 127.413 |
| Pair 4 maximum, ms | 134.478 | 79.881 |
| Median maximum, ms | 135.333 | 98.431 |
| Median p95, ms | 13.115 | 14.001 |
| Median p99, ms | 17.943 | 21.312 |

The maximum decreased in all four pairs. The median p95 and p99 increased.
All eight trials completed without failures or warnings. Each sweep deleted 43,169 rows. The lowest median throughput ratio was 1.0036.
This comparison isolates a checkpoint burst. It does not establish the cause of the historical core delay.

The regression case reserved the maintenance connection and observed actual checkpoint requests against SQLite.
It failed in three of three runs with the old writer. It passed 20 / 0 / 0 repetitions with the new writer under the race detector.
The session database and load harness suites passed 234 / 0 / 0 with race detection and integration tags.
Three Linux runs of the checkpoint suite passed 45 / 0 / 0.

### Session checkpoints after a shared pause

The [first trace](https://github.com/compozy/compozy/actions/runs/50252900526) used the old schedule.
The [second trace](https://github.com/compozy/compozy/actions/runs/50257394923) used the staggered write threshold on `22f41d4bf`.
The workload writes every 50 ms for five seconds, then waits for the other workers.
The timers for idle maintenance expired together, about 50 ms before the measured load began.

The table counts overlapping session `fsync` calls of at least 25 ms under `CheckpointPassiveConnection`.
The first window is the longest transcript write. It started within 20 ms of the measured load in every trial.
The second window counts checkpoint syncs that began from second 1 to second 30 of the measured load.
These traces are diagnostic. The runners differed. The timings cannot establish a change in performance on the same hardware.

| Trial | Original on resume | Staggered writes on resume | Original sustained | Staggered writes sustained |
| --- | ---: | ---: | ---: | ---: |
| 0 | 30 | 29 | 19 | 3 |
| 1 | 30 | 29 | 14 | 4 |
| 2 | 30 | 30 | 11 | 4 |
| 3 | 30 | 29 | 20 | 3 |

The longest `UpdateSessionState` system call on the candidate took 481.0 ms in the first recording and 266.3 ms in the second.
Both were `pwrite` calls in the WAL commit path. They overlapped 30 session syncs.
Neither recording reproduced the historical core warning.

An independent calculation included the local warmup and the interval before measurement.
The staggered write threshold reduced overlap under continuous load, but 28 to 30 sessions still reached idle maintenance together.
The writer now checks for an oversized WAL after one idle second, as before.
For a smaller WAL, the session ID distributes passive requests across the next second.
A new write cancels the pending idle request. The writer retains its count toward the next periodic checkpoint.
The original truncation deadline, retry schedule and shutdown sequence still apply.

In four more local pairs, both builds used the staggered write threshold.
Only the candidate also staggered small idle checkpoints.
The following peaks include the warmup and the pause. Each trial kept the original session and turn counts.

| Pair | Staggered writes | Staggered writes and idle backfill |
| --- | ---: | ---: |
| 1 | 30 | 2 |
| 2 | 30 | 3 |
| 3 | 30 | 2 |
| 4 | 30 | 1 |

All eight trials closed 30 sessions and removed exactly 43,169 summaries each. No operation failed.
The regression test used real SQLite connections and a controlled clock.
It observed one simultaneous group on the original writer in three of three runs.
It passed three of three runs with both offsets under the race detector.
It checks truncation admission, bounded idle delay, cancellation on resume and the retained write count.
The session database and load harness passed 235 / 0 / 0 with integration tags and race detection.
Each timing case passed 20 / 0 / 0 additional repetitions under the race detector.
Three Linux runs of the checkpoint suite passed 48 / 0 / 0.

The uninstrumented comparison used fresh copies and alternated the order of the two builds.
Both builds used the staggered write threshold. Only idle backfill differed.
The p95 and p99 decreased in every pair. The maximum increased in three of four pairs.
The lowest median throughput ratio was 1.0004. No trial reported failures, warnings or a throughput regression.

| Transcript writes | Staggered writes | Staggered writes and idle backfill |
| --- | ---: | ---: |
| Pair 1 maximum, ms | 43.579 | 24.527 |
| Pair 2 maximum, ms | 30.292 | 31.920 |
| Pair 3 maximum, ms | 26.978 | 35.081 |
| Pair 4 maximum, ms | 85.183 | 101.873 |
| Median maximum, ms | 36.936 | 33.501 |
| Median p50, ms | 7.799 | 7.153 |
| Median p95, ms | 12.329 | 11.593 |
| Median p99, ms | 16.134 | 15.111 |

The diagnosis applies to synchronized session maintenance. A simultaneous recording of the historical core delay remains unavailable.

### Session checkpoints during a storage delay

The [comparison on `82af8c95c`](https://github.com/compozy/compozy/actions/runs/50269728235) failed.
The control had 1,289 failed operations, including 49 transcript writes.
Candidate trial 2 had four summary timeouts and one failed transcript write at 2,000.629 ms.
Core, session and telemetry commits overlapped for part of their 1,315, 2,100 and 2,439 ms durations.

A diagnostic replay on the same runner recorded a 6,080 ms telemetry WAL `fsync`.
Four session checkpoint syncs overlapped at the start. The count reached 30 during the pause.
A [separate trace](https://github.com/compozy/compozy/actions/runs/50273049698) on another runner recorded peaks of 3, 3, 3 and 2.
Those counts include session checkpoint syncs of at least 25 ms. No candidate request failed in the second recording.
Neither recording identifies the cause of the initial pause. Neither counts toward acceptance.

The process now admits up to four optional session checkpoints at a time.
This limit leaves room for the observed overlap on the faster runner and bounds accumulation on slow storage.
Waiting workers hold no connection or family lease. Shutdown cancels their wait.
The 200 ms admission budget starts when a slot becomes available.
Writers, idle truncation, final close and other databases retain their own paths.

Two local Linux comparisons used 30 sessions, four pairs each and alternating order.
Each sweep removed 43,169 summaries. All 16 trials completed without failures, warnings or throughput regressions.
The table shows the median of each statistic across four trials, in milliseconds.

| Transcript write | Delayed, unrestricted | Delayed, four slots | Uninstrumented, unrestricted | Uninstrumented, four slots |
| --- | ---: | ---: | ---: | ---: |
| p50 | 13.944 | 9.072 | 7.039 | 6.599 |
| p95 | 37.164 | 32.512 | 11.652 | 10.899 |
| p99 | 67.831 | 64.332 | 14.890 | 13.897 |
| Maximum | 366.781 | 397.558 | 53.175 | 42.396 |

The first experiment added 640 ms before passive I/O on both builds. It used a semaphore prototype and a host volume.
Peak concurrency changed from 9, 9, 11 and 11 to 4 in every pair. Each trial completed 150 checkpoints across all sessions.
The first two pairs shared the host with Go builds. The longest sweep took 27.392 seconds with the limit.
The median maximum increased in this experiment. The limit bounds concurrent work and cannot guarantee faster storage.
The second experiment used the production channel on Linux storage without an injected delay.
The lowest median throughput ratios were 0.99985 and 1.00081, respectively.

The cancellation case failed without the limit. With the limit, the session and load suites passed 236 / 0 / 0 under the race detector.
Twenty repetitions of the five concurrency cases and their parent passed 120 / 0 / 0.
Three Linux runs of the checkpoint suite passed 51 / 0 / 0.

[#2339]: https://github.com/compozy/compozy/issues/2339
[#2333]: https://github.com/compozy/compozy/issues/2333
[PR #2334]: https://github.com/compozy/compozy/pull/2334
[#2332]: https://github.com/compozy/compozy/issues/2332
[#2329]: https://github.com/compozy/compozy/issues/2329
[#2327]: https://github.com/compozy/compozy/issues/2327
[#2326]: https://github.com/compozy/compozy/issues/2326
[#2325]: https://github.com/compozy/compozy/issues/2325
[#2319]: https://github.com/compozy/compozy/issues/2319
[PR #519]: https://github.com/compozy/compozy/pull/519
[PR #2331]: https://github.com/compozy/compozy/pull/2331
[#2298]: https://github.com/compozy/compozy/issues/2298
[#2297]: https://github.com/compozy/compozy/issues/2297
[#2294]: https://github.com/compozy/compozy/issues/2294
[#2293]: https://github.com/compozy/compozy/issues/2293
[#2260]: https://github.com/compozy/compozy/issues/2260
[#2253]: https://github.com/compozy/compozy/issues/2253
[#2232]: https://github.com/compozy/compozy/issues/2232
[#2230]: https://github.com/compozy/compozy/issues/2230
[#2229]: https://github.com/compozy/compozy/issues/2229
[#2226]: https://github.com/compozy/compozy/issues/2226
[#2213]: https://github.com/compozy/compozy/issues/2213
[PR #2282]: https://github.com/compozy/compozy/pull/2282
[#2212]: https://github.com/compozy/compozy/issues/2212
[#2207]: https://github.com/compozy/compozy/issues/2207
[#2186]: https://github.com/compozy/compozy/issues/2186
[#2177]: https://github.com/compozy/compozy/issues/2177
[PR #1913]: https://github.com/compozy/compozy/pull/1913
[#2172]: https://github.com/compozy/compozy/issues/2172
[#2171]: https://github.com/compozy/compozy/issues/2171
[PR #2182]: https://github.com/compozy/compozy/pull/2182
[#2142]: https://github.com/compozy/compozy/issues/2142
[PR #2143]: https://github.com/compozy/compozy/pull/2143
[PR #2149]: https://github.com/compozy/compozy/pull/2149
[PR #2255]: https://github.com/compozy/compozy/pull/2255
[PR #2299]: https://github.com/compozy/compozy/pull/2299
[#2012]: https://github.com/compozy/compozy/issues/2012
[#1813]: https://github.com/compozy/compozy/issues/1813
[PR #2307]: https://github.com/compozy/compozy/pull/2307
[PR #2318]: https://github.com/compozy/compozy/pull/2318
[#1790]: https://github.com/compozy/compozy/issues/1790
[PR #2304]: https://github.com/compozy/compozy/pull/2304
[#1433]: https://github.com/compozy/compozy/issues/1433
