---
id: APP-start-installed-daemon
area: APP
title: Start my installed-but-stopped runtime by opening the app
persona: Dora
journey: J-desktop-attach-daily
expected: Opening the app with the runtime installed but stopped shows starting progress and lands in the product UI after required boot work. Readiness polling windows do not kill a live daemon or restart its boot work. Observation continues until readiness, actual exit, or caller cancellation; actual boot failures retain bounded retries. The started runtime survives app quit with `compozy status` healthy.
entry_points: dock/launcher icon with an installed, stopped runtime; compozy app open
qa_status: untested
bug_ids: BUG-20260810-desktop-runtime-stalls; BUG-20260810-initial-boot-window-absent
fix_status: fixed
retest_status: pass
fix_commits: b415f24b; b3aa3d27; bd610cfa; 02b55a46; f081a1e
evidence: docs/qa/reports/2026-08-17-electron-shell.md
last_report: docs/qa/reports/2026-08-17-electron-shell.md
overlaps:
---

PRD stories: US-004 (start with visible progress; EC-1 start failure → evidence + retry, no loop;
EC-2 slow start bounded; EC-3 simultaneous starters → exactly one runtime). Test IDs: E2E-004
(start half), E2E-011 (bounded honest progress); IT-002, IT-008, IT-024; UT-024, UT-025, UT-027.

Per-OS evidence: macOS and Linux record the starting-progress state, the resulting healthy
product UI, and a `compozy status` transcript after quit proving the runtime survived. The
concurrent-starter race (EC-3) and crash-loop bound (IT-008 behavior) are walked on at least one
release OS with the process evidence retained.

QA impact 2026-08-11: startup now waits for the recorded daemon and may retry only a runtime it
has proven desktop-owned. The isolated macOS working-tree walk started daemon PID `89043`, reached
product state with one listener, and kept the daemon healthy after app quit. Packaged progress UI
and Linux artifact evidence remain blocked for the mandatory pre-publish smoke.

Issue 559 changes the slow-start expectation: a polling-window expiration alone is not a boot failure. Stalled live processes remain pending with periodic diagnostics; cancellation releases the startup mutation lock without terminating the daemon. Owning CLI cancellation/exit tests and the 30-second isolated runtime pause are recorded in `docs/qa/reports/2026-09-09-issue-559-safe-update-recovery.md`. This slice does not re-claim the historical browser/session or full OS matrix evidence.

Issue 666 Linux regression: install an AppImage in `~/Applications`, remove its desktop entry,
and verify `app status` remains installed while the authenticated shell is running and reports
the shell's current version. Quit and run `app open /workspaces`: direct executable launch must
receive the URL as one argument. On launch, inspect the recreated desktop entry for the current
AppImage path/version, `%u`, and `MimeType=x-scheme-handler/compozyos;`; verify `xdg-mime query
default x-scheme-handler/compozyos` and launch the URL through KDE without protocol recursion.
Native KDE/AppImage evidence remains a platform QA requirement; macOS checks do not prove it.

2026-11-11 boot-cost impact: native tool catalog initialization avoids repeated canonicalization
of byte-identical result schemas and encoder allocation for strings that need no JSON escaping.
Canonical schema bytes and persisted digests must remain identical. The real SQLite
`TestBootLoopReconciliationBarrier` keeps its original one/five-second guards and all 16 claim
rejections; a timeout records goroutine stacks to identify the blocked boot phase. Local CPU
profiles and focused tests do not replace Linux-race CI or the desktop platform walks above.

First-run state-record regression (#1595 / #1547): while bootstrap moves from
`starting/start` to `starting/ready`, every published `app.json` must retain a
start attempt. Preserve the reported retry count until leaving `starting`; a new
start without a count begins at 1. Poll the real `app status -o json` through
product-state publication with strict schema validation intact, then confirm
installed/running/product and attached/owned runtime. The existing app-state
publisher suite reads the actual temporary record, and the Electron first-run
journey owns the real CLI walk. CI owns execution; no local run or platform
verdict is claimed. The separate schema maximum of 3 versus CLI retry budget of 5
needs a compatibility-contract decision; this repair neither clamps counts nor
changes that bound.

2026-11-12 boot window redesign (#1549): starting an installed runtime stays in the centered layout, with the symbol, "Starting CompozyOS", a sweeping point line and the brand `horizon` Atmosphere behind it in dark theme only. A retry shows `attempt N of 5` next to the clock. Walk addition: the window shows no step list or version pill when nothing is installed or upgraded. Status reset to untested.

2026-11-16 trusted sidecar startup regression (#1766): in an isolated Compozy home,
declare `jam` only in `mcp.json` and set `[tools.policy] trusted_sources = ["mcp:jam"]`
in `config.toml`. Start the installed runtime through the app or `compozy daemon start`
and require readiness without moving the server to TOML. Repeat with a TOML-only server
and with matching TOML/JSON names (the JSON definition wins). A source absent from both
files must still fail with `tools.policy.trusted_sources[0] references unknown MCP source`;
a malformed sidecar must report `daemon: load global MCP JSON`. Daemon boot reads the
global home layer only; profile and workspace overlays remain resolved at their existing
owners. `TestBootConfigTrustedMCPSources` owns automated boot-config coverage with real
temporary files. CI owns execution; no local daemon or desktop walk is claimed.
After a sidecar-only boot without `config.toml`, remove or rename a sidecar server and
require its publication to retire on refresh; separately injected servers must remain.
Tool listing and search must continue without the retired source, and unqualified lookup
must allow a same-name extension when no manual declaration remains. The existing
declaring-scope publication and MCP resolver suites own these regressions.

## Windows 10 drive root

On build 19045, start the app from a local drive with a private home. Check that the daemon reads the configuration.
Use a junction in the test directory path. Check that private file access still rejects that path.

## Recover a global schema upgrade

1. Record a workspace ID. Stop the isolated schema 255 daemon.
2. Follow the [complete backup procedure](../../../packages/site/content/docs/operations/database.mdx#back-up-the-complete-home-before-an-upgrade). Use a home path with spaces.
3. Check hidden files, configuration, profiles, agents, skills, extension data, sessions, sidecars and symbolic links.
4. Start the current binary. Verify schema 256, database integrity and the original workspace ID.
5. Stop the daemon. Verify that a schema 255 binary refuses the upgraded home.
6. Start the compatible binary again. Verify the same workspace and database integrity.
7. Start the older binary with a separate copy of the cold backup. Verify the original workspace and schema 255.

QA impact 2026-12-24 (a start that fails, walk pending):

1. Put the home on another disk and make `COMPOZY_HOME` a symbolic link to it. The app must open its
   product, and `compozy app status -o json` must report `running:true`. Quit the app, put a regular
   file at `app.sock` in the home, and open the app. The app must still open its product, and
   `logs/desktop.log` must name the reason why the app control channel did not start.
2. Make `app.json` in the home a folder and open the app. A message must show the cause and the path of
   `desktop.log`. Select OK. The app quits.
3. Send `SIGSTOP` to the daemon when `desktop-bootstrap.jsonl` has the `ready` event and before the
   product opens. After 10 seconds the boot window must show "The product window did not load before its
   deadline." Send `SIGCONT` and select **Try again**. Exactly one product window must open.
