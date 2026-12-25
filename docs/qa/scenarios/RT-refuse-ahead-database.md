---
id: RT-refuse-ahead-database
area: RT
title: Refuse a database ahead of the binary
persona: Bruno
journey: J-operate-daemon-schema
expected: A daemon-global database that is ahead stops the start before normal work, and a session database that is ahead refuses only that session. A restart with a binary that refuses the global or the telemetry database keeps the running daemon. Meanwhile, remaining local CLI opens return exactly one parseable JSON error document with diagnostic.code schema_ahead, the surface, canonical path, and newer-binary-or-complete-family remediation; MCP auth reaches the daemon instead of opening the database locally.
entry_points: compozy daemon start --foreground; compozy extension list -o json; compozy provider auth status <bound-secret-provider> -o json
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-rt-current-source-20260730-20260730-061631-252740-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: RT-refuse-legacy-database; RT-boot-broken-items
---

The 2026-07-12 cycle passed Safety Invariant 12 with the earlier recovery copy. Peer-review remediation changed
that public contract to whole-family preservation, so the scenario is reset for the next targeted cycle; migration
history must still never be repaired in place.

QA impact 2026-12-25 (restart check and session isolation): the check before a restart reads the telemetry
database too.

1. Use an isolated home with a running daemon and one active session.
2. Add the version `99990101000000` to the table `goose_db_version_telemetry` of `compozy.db.telemetry.db`.
3. Run `compozy daemon restart`. Check that the command fails, that the reason names the telemetry stream, and
   that the daemon keeps the same process ID and the active session.
4. Remove that row and restart again. Check that the restart succeeds.
5. Repeat the steps with the table `goose_db_version_global` of `compozy.db`.

`RT-boot-broken-items` owns the steps for a session database that is ahead.

Owning suites: `TestRunRestartPreflightReportsBootReadiness` and `TestBootSessionRepair`.
