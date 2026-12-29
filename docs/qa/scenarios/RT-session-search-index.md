---
id: RT-session-search-index
area: RT
title: Build, clean and repair the text index of the session search
persona: Dora
journey: J-15
expected: The daemon builds the index in the background without a delay of its start or of a prompt, the newest sessions first, and reports the progress. A finished message becomes searchable, and a deleted, cleared or rewound message leaves the index before the action reports success and its file soon after, or when a search that still reads ends. A rebuild, a damaged file, a newer file or a missing file never changes a session. The state is truthful on HTTP, UDS, CLI and the app, and title results continue while the index is unavailable.
entry_points: compozy session search-index status; compozy session search-index rebuild; GET /api/sessions/search/index; POST /api/sessions/search/index/rebuild; compozy logs --type session.search.index_ready; $COMPOZY_HOME/compozy.db.search.db
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-session-search-all; RT-compozy-global-database; RT-session-delete-owned-history; RT-conversation-rewind
---

story: As the administrator of the runtime, I trust that search covers my sessions, that deleted text is gone, and that a bad index is never a bad day.

Preconditions: an isolated lab from `eng-qa-bootstrap` with mock ACP agents. Use a copy of a home from an earlier release with
at least a few hundred sessions, archived sessions included. Run every file check inside the lab home only.

Walk:

1. Start this build on the copied home. The daemon is ready and accepts a prompt while
   `compozy session search-index status` reports `building`. The indexed count grows to the total. The app shows
   "Preparing message search · {n} of {total} sessions", and the newest sessions give results first.
2. The state becomes `ready`. `compozy logs --type session.search.index_ready -o json` has one event with `sessions`, `failed` and
   `duration_ms`. `GET /api/sessions/search/index` over HTTP and UDS returns the same state and counts as the CLI.
3. Inspect the files. `compozy.db.search.db` and its companions have mode `0600`. The schema of `compozy.db` and of an `events.db` did not
   change because of the search.
4. Restart the daemon. The state becomes `ready` again, and no second `index_ready` event exists when no session was missing.
5. Send a prompt with a unique token. During the turn, the token of the operator message becomes searchable. The reply becomes searchable after it
   is complete. A token that exists only in a tool output has no result.
6. Send a unique token T1 in a session. Search finds it. Delete the session. The next search has no result, and the bytes of T1
   are not in `compozy.db.search.db` or its `-wal` file. A search that is reading can keep them in the `-wal` file. In that
   case, wait until it ends and look again after some seconds.
7. Repeat step 6 with a conversation clear and with a rewind to before the message. Text before the rewind point stays searchable.
8. Fork a session. A search for a text from before the fork gives only the source session.
9. Run `compozy session search-index rebuild`. The command returns at once, the state is `building`, and
   `session.search.index_reset` has the reason `rebuild_requested`. Run it again during the build: it has no effect. After the build, the
   results of a fixed query are the same as before, and the session list did not change. In an agent session, `status` and
   `rebuild` give the error `agent_scope_denied`, and no build starts.
10. Stop the daemon and delete `compozy.db.search.db` with its companions. Start it. The index builds again and every session is present.
11. Stop the daemon, write random bytes over the start of the file, and start it. The daemon starts. The event has the reason `damaged`
    and the index builds again.
12. Stop the daemon, raise the version in `goose_db_version_search`, and start it. The event has the reason `newer_schema` and the
    index builds again.
13. Stop the daemon and make the index path impossible to open (a directory with that name). Start it. Prompts, deletes and the session
    list work. The state is `unavailable`, the app shows title results with "Message search isn't available right now. These are
    title matches.", and the state recovers after you remove the directory.
14. Damage the `events.db` of one session and rebuild. The state is `degraded`, `failed_sessions` is 1, and the other sessions stay searchable.
15. Search for a unique phrase from each surface. The phrase and the message text are not in the daemon log or in the events.
16. Pair a phone and send `GET /api/sessions/search` with its credential. The computer refuses the route.

Owning automated coverage: `internal/store/searchdb/store_test.go`, `internal/sessionsearch/indexer_test.go`,
`internal/session/search_index_test.go`, `internal/daemon/daemon_integration_test.go`, `internal/api/core/session_search_index_test.go` and
`internal/remotehost/mobile_gate_test.go`.

QA impact 2026-12-23 (session search): all steps are new and are not walked.

## Atomic page writes

1. Record the results of a search for a message, a file and a command.
2. Restart the isolated daemon during a rebuild. Wait for the index to report `ready`.
3. Compare the messages, target names and use counts with the recorded results.

The search database suite checks both FTS5 indexes after inserts, replacements, empty messages and resets.
A page with 200 new entries adds one segment to each index. A refused page leaves the previous index and progress intact.
