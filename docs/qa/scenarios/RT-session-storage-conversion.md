---
id: RT-session-storage-conversion
area: RT
title: Old session databases become smaller in the background without a change of content
persona: Bruno
journey: J-operate-daemon-schema
expected: After an upgrade, the daemon converts stopped sessions with inline tool output, largest first; with the same build, every session returns the same events and history before and after the conversion; a session opened, resumed, or deleted during its conversion does not wait for the end of the conversion; the files become smaller; a restart does not convert finished sessions again.
entry_points: compozy daemon start; compozy session events <session-id> -o json; compozy session history <session-id>; compozy session resume <session-id>; compozy session remove <session-id>; events.db and compozy.db on disk
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-12-24-session-storage-conversion.md
last_report: docs/qa/reports/2026-12-24-session-storage-conversion.md
overlaps: RT-session-event-owner-isolation; RT-session-delete-owned-history
---

## Lab

Run the lab only with the permission of the operator of the computer.

Use an isolated home that an earlier release wrote. It needs one session database of 500 MB or more and
several small ones, all with long tool output. The worker starts two minutes after readiness.

- **Isolation.** Make the lab with `eng-qa-bootstrap`, profile `targeted`, surface `runtime`. It gives the lab
  its own `COMPOZY_HOME`, HTTP port and socket. Do not start the new build before step 1 is complete.
- **Earlier build.** Download `compozy_darwin_arm64.tar.gz` and `checksums.txt` of release v0.7.4 into an
  empty directory. Compare the checksum. v0.7.4 stores tool output inline. Releases from v0.8.0 require an account to
  create a session, so they cannot make the synthetic data. To include their migrations, start v0.8.16 one time on
  a copy of the home.
- **Synthetic data.** Build `internal/testutil/acpmock/cmd/acpmock-driver`. Set it as `command` of the
  provider in the `config.toml` of the lab, with `auth_mode = "none"`, so no real provider or
  account is used. Give the fixture agent `approve-all` permissions, a `model` config option, and one turn with
  100 `command_exec` steps. Each step runs a shell command that prints about 60 KB of numbered text. Put the process ID in each line, so each output
  is different. The terminal keeps 64 KB of one output.
- **Sizes.** Repeat the prompt in one session until its `events.db` has 500 MB. Send it one time in each of
  five other sessions. Stop all sessions.
- **Master copy.** After step 1, copy the stopped home to a second directory. Before steps 2, 4, 5 and 6,
  put a new copy at the original path, so stored absolute paths stay correct.
- **Free disk space.** Have 8 GB free. Each copy of the home and each saved output uses about 0.6 GB. The
  conversion refuses to run without the size of the database plus 256 MB. The Go build cache is not included.
- **Duration.** The data takes about 10 minutes, and the walk about 25 minutes. The worker waits two minutes after each
  start.

## Before conversion

Complete step 1 first. Start the new build on a separate copy of the stopped home.
Before the worker starts, inspect a stopped history without a pending rewind. Confirm that it retains its original schema.
For an older history with an interrupted rewind, verify that startup completes the rewind and records one audit event.
Open one stopped session immediately after startup. Read events and history concurrently.
Confirm that both calls preserve the original events, including pending rewind receipts.
Check a separate older database with a different owner. Confirm that the daemon refuses access and leaves the files unchanged.
Stop the daemon during background upgrades. Restart and verify that the remaining sessions still open.
Confirm that `compozy doctor` reports the ownership failure and that the worker never converts that database.

## Steps

1. With the earlier build, save all events and the `session history` of each session. One `session events` call returns
   at most 1,000 events, so read pages with `--after <sequence> --last 1000`. Compare the number of events with the
   database. Record the size of each `events.db`. Stop the daemon.
2. Start the new build on the same home. Before the worker starts, save the events and history again. Then wait
   for `session storage conversion pass complete` in the log.
3. Compare the events and history of each session before and after the conversion, both from the new build. They must
   have identical bytes. Against step 1, the new build can add fields, but no value may change. The sizes must be
   smaller, and no `.events-compact.db` file may remain.
4. Repeat step 2 on a new copy. Send a prompt to the large session while its rows are converted, and on
   another copy during its compaction. The prompt opens the stopped session. Measure the wait, and compare it with
   a prompt before the conversion. It can include one disk sync of the compact copy. The prompt must succeed, and a
   later pass must convert the session.
5. Delete a session during its conversion. The delete must succeed, and its directory must be absent.
6. Stop the daemon during the conversion of the large session. The stop must not wait for the conversion.
   After a start, the conversion continues and the content is equal to step 3.
7. Restart after all sessions are finished. The log shows no new conversion. The boot can verify each database one
   time if the previous boot upgraded it. A boot after that one opens none.
