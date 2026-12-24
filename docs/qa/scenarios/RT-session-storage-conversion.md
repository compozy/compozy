---
id: RT-session-storage-conversion
area: RT
title: Old session databases become smaller in the background without a change of content
persona: Bruno
journey: J-operate-daemon-schema
expected: After an upgrade, the daemon converts stopped sessions with inline tool output, largest first; every session returns the same events and transcript as before; a session opened, resumed, or deleted during its conversion does not wait for the end of the conversion; the files become smaller; a restart does not convert finished sessions again.
entry_points: compozy daemon start; compozy session events <session-id> -o json; compozy session history <session-id>; compozy session resume <session-id>; compozy session remove <session-id>; events.db and compozy.db on disk
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-event-owner-isolation; RT-session-delete-owned-history
---

Use an isolated home that an earlier release wrote. It needs one session database of 500 MB or more and
several small ones, all with long tool output. The worker starts two minutes after readiness.

## Lab

Run the lab only with the permission of the operator of the computer.

- **Isolation.** Make the lab with `eng-qa-bootstrap`, profile `targeted`, surface `runtime`. It gives the lab
  its own `COMPOZY_HOME`, HTTP port and socket. Do not start the new build before step 1 is complete.
- **Earlier build.** Download `compozy_darwin_arm64.tar.gz` and `checksums.txt` of release v0.8.16 into an
  empty directory. Compare the checksum. v0.8.16 stores tool output inline.
- **Synthetic data.** Build `internal/testutil/acpmock/cmd/acpmock-driver`. Set it as `command` of the
  provider in the `config.toml` of the lab, so no real provider or account is used. Give the fixture agent
  `approve-all` permissions, a `model` config option, and one turn with 100 `command` steps. Each step runs
  a shell command that prints about 60 KB of numbered text. Put the process ID in each line, so each output
  is different. The terminal keeps 64 KB of one output.
- **Sizes.** Repeat the prompt in one session until its `events.db` has 500 MB. Send it one time in each of
  five other sessions. Stop all sessions.
- **Master copy.** After step 1, copy the stopped home to a second directory. Before steps 2, 4, 5 and 6,
  put a new copy at the original path, so stored absolute paths stay correct.
- **Free disk space.** Have 4 GB free. The master copy and the lab home use about 0.6 GB each. The
  conversion refuses to run without the size of the database plus 256 MB. The rest is for the two builds,
  the saved output and the logs. The Go build cache is not included.
- **Duration.** Not measured. The new build starts six times: in steps 2, 4, 5 and 7, and twice in step 6. The
  worker waits two minutes after each start, so the walk has at least 12 minutes of waiting.

## Steps

1. With the earlier build, save `session events -o json` and `session history` of each session. Record the
   size of each `events.db`. Stop the daemon.
2. Start the new build on the same home. Wait for `session storage conversion pass complete` in the log.
3. Compare the events and history of each session with step 1. They must be equal. The sizes must be
   smaller, and no `.events-compact.db` file may remain.
4. Repeat step 2 on a new copy. During the conversion of the large session, open it, send a prompt,
   and measure the wait. It can include one disk sync of the compact copy. The prompt must succeed, and a
   later pass must convert the session.
5. Delete a session during its conversion. The delete must succeed, and its directory must be absent.
6. Stop the daemon during the conversion of the large session. The stop must not wait for the conversion.
   After a start, the conversion continues and the content is equal to step 1.
7. Restart after all sessions are finished. The log shows no new conversion, and the boot does not verify
   the converted databases again.
