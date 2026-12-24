---
id: RT-session-storage-conversion
area: RT
title: Old session databases become smaller in the background without a change of content
persona: Bruno
journey: J-operate-daemon-schema
expected: After an upgrade, the daemon converts stopped sessions with inline tool output, largest first; every session returns the same events and transcript as before; a session opened, resumed, or deleted during its conversion does not wait for the end of the conversion; the files become smaller; a restart does not convert finished sessions again.
entry_points: compozy daemon start; compozy session events <session-id> -o json; compozy session history <session-id>; compozy session resume <session-id>; compozy session delete <session-id>; events.db and compozy.db on disk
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

1. With the earlier build, save `session events -o json` and `session history` of each session. Record the
   size of each `events.db`. Stop the daemon.
2. Start the new build on the same home. Wait for `session storage conversion pass complete` in the log.
3. Compare the events and history of each session with step 1. They must be equal. The sizes must be
   smaller, and no `.events-compact.db` file may remain.
4. Repeat steps 1 and 2 on a new copy. During the conversion of the large session, open it, send a prompt,
   and measure the wait. It can include one disk sync of the compact copy. The prompt must succeed, and a later pass must convert the session.
5. Delete a session during its conversion. The delete must succeed, and its directory must be absent.
6. Stop the daemon during the conversion of the large session. The stop must not wait for the conversion.
   After a start, the conversion continues and the content is equal to step 1.
7. Restart after all sessions are finished. The log shows no new conversion, and the boot does not verify
   the converted databases again.
