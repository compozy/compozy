---
id: RT-acp-adapter-cold-start
area: RT
title: Recover cold npm adapter installation before ACP initialization
persona: Runtime Operator
journey: J-12-open-session-fast
expected: Cold npx preparation completes before initialize starts; concurrent preparations serialize and interrupted installs recover without deleting npm caches. Session failures and doctor retain recovery guidance.
entry_points: compozy session; compozy doctor; Loop run-agent
qa_status: partial
bug_ids: GitHub-1104
fix_status: implemented
retest_status: focused integration passed; Loop public walk remains CI-owned
fix_commits:
evidence: TestACPIntegrationNPXColdCache; TestLocalLauncherNPXPreparation; TestDoctorNPXStartupFailure
last_report:
overlaps: RT-session-native-stop; RT-session-fallback-chain
---

Use an isolated home and npm cache; never clear the operator's cache or restart
the operator's daemon. Start an unpinned npm ACP adapter from an empty cache,
interrupt preparation, then start it again. Confirm a real ACP initialize reply.
Start three sessions concurrently through a custom npx command and verify no
competing preparation, successful session creation, and no crash/quarantine for
the slow first install. Repeat through a Loop run-agent node in CI.

Hold initialize after process launch and confirm the ordinary 30-second deadline
still applies. Inspect the session failure and `compozy doctor --only provider`:
both must identify npx initialization and recommend retry/local command diagnosis.
A successful retry must clear the session failure diagnostic. A later session of the same provider that starts
must clear it too. Doctor must not show an adapter failure that is older than seven days.

Owning checks: `TestLocalLauncherNPXPreparation`, `TestACPControlRequestDeadlines`,
`TestNPXStartupDiagnostic`, `TestDoctorNPXStartupFailure`, and opt-in real npm
`TestACPIntegrationNPXColdCache` (`COMPOZY_TEST_NPX_COLD=1`). Full local E2E and
`make gate` are excluded by the issue execution contract; CI owns full gates.

Local evidence (2026-11-01): real npm 11.19.1 / Node 24.22.1, isolated cache,
interrupted after 3 seconds, retry preparation completed in 73.4 seconds and real
Codex ACP initialize in 10.0 seconds. Three concurrent custom-command starts and
cancellation/retry passed under race detection. Doctor HTTP response included the
cached unresolved initialize failure. Windows cross-build passed; native Windows
execution and the Loop public-surface journey remain CI validation scope.

Review remediation evidence: the cold-cache test now waits until npm's
`concurrency.lock` exists before canceling, asserts `context.Canceled`, and then
verifies recovery plus a real ACP initialize. The observed-lock re-walk passed
with 4.5 seconds for retry preparation and 6.1 seconds for initialize. Doctor
checks additionally cover structured failure reasons surviving truncated summaries,
excluding recovered sessions, and one inventory read per doctor invocation.

QA impact 2026-11-15 (#1747): a short-lived managed installer or adapter may exit
before its stdout consumer reads. Confirm all emitted output remains readable
after exit supervision completes, with the original exit code and no closed-file
read error. A descendant inheriting stdout must not block process-tree cleanup;
an escaped writer must trigger bounded transport drain with an explicit error.
Preparation and native Codex probes must close stdout when they stop consuming it.
The owning real-process checks are `TestProcessStdoutLifetime`,
`TestProcessShutdownCancellationContract`, and `TestLocalLauncherEnvironmentInheritance`;
Linux race and Windows execution are CI-owned. No local replay was run for this change.

## Short probe during installation

1. Start a Claude or Codex probe in an isolated npm cache. Hold the installation past the probe deadline.
2. Start a session during the installation. Confirm that the probe expires without starting an adapter.
3. Release the installation. Confirm that npm finishes before the next preparation starts.
4. Cancel a second installation explicitly. Check that the child processes exit and that a new start succeeds.
5. Repeat the short probe. Stop CompozyOS while npm still runs. Confirm that all installer processes exit before shutdown completes.
6. Repeat with `npx -p <package> -c <command>` and `npx --package=<package> <command>`. Both retries must await the first installation.

QA impact 2026-12-21 (#2408): a built-in provider no longer reaches this path when its managed adapter
is installed. Use a custom `npx` command for these steps. `RT-managed-acp-adapters` owns the installed adapter.

Send a nine MiB tool result with duplicate output. Verify that the tool completes and the next message arrives. Confirm that a complete read refuses a nine MiB regular file and a directory.
Read the first and last lines separately. Each short range must succeed.
On Unix, use ACP to create `notes.txt`, `.env.example`, `.env` and `.aws/credentials` with sample text.
Apply the daemon umask to the expected modes. Expect `0644` for the first two and `0600` for the others.
Repeat with a directory symlink so only the requested or resolved path matches `.aws/credentials`. Expect `0600` in both cases.
Set `notes.txt` to `0600` and `.env` to `0640`. Confirm that ACP preserves both modes on overwrite.

## Adapter update policy

1. Configure a minimum release age in npm. Publish two test versions on opposite sides of the cutoff.
2. Trigger an update and confirm that the older eligible release starts without an adapter error.
3. Replace the provider command. Check that the next automatic pass skips the unused adapter and retains its files.
