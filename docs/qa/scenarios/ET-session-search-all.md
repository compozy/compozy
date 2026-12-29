---
id: ET-session-search-all
area: ET
title: Find a past session by its messages from the palette and the session list
persona: Théo
journey: J-command-os-from-palette
expected: A phrase from an old message finds its session in the palette root, in the Sessions view and in the session list, also when the session is archived, in Later, or a child session. Each session has one row, and a title match does not show again under "In messages". Enter opens the session at the message with Find active on the same words. Filters narrow the results as chips or typed keys, a refused filter names its problem, and the preview follows the selection and steps through the matches. Incomplete results say so, and the results of another profile or project never show.
entry_points: ⌘K root; ⌘E Sessions view; session list "Search sessions" field; GET /api/sessions/search; GET /api/sessions/search/preview; compozy session search --all; compozy__session_search_all
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-search-index; ET-palette-sessions-view-switch; ET-palette-registry-driven-root; RT-session-archive-catalog; CH-session-history-navigation
---

story: As a returning operator, I remember a sentence and not the session, and I get back to that message in a few keystrokes.

Preconditions: an isolated lab from `eng-qa-bootstrap` with mock ACP agents, a live daemon and the Web shell. Two
projects, `alpha` and `beta`. Wait until `compozy session search-index status` reports `ready`. Seed these sessions:

- A: active, in `alpha`. An operator message has "cobalt lighthouse rule". Three later messages have "lighthouse".
- B: archived, in `alpha`. An agent message has "cobalt lighthouse".
- C: in Later, in `alpha`, with "cobalt lighthouse" in its title and in a message.
- D: active, in `alpha`. Its child session has "cobalt lighthouse". D does not have it.
- E: active, in `beta`, with "cobalt lighthouse".
- F: active, in `alpha`. The agent reads `docs/plan.md`, changes `package.json` with its edit tool, and runs `go test ./internal/cli`.
- G: a side chat of A with "cobalt lighthouse".

Walk — palette root:

1. Focus `alpha` and press ⌘K. The placeholder reads "Search apps, sessions, messages, and actions…". Type `cobalt lighthouse`.
   C shows under "Sessions" and not under "In messages". "In messages" has at most three rows, with the words marked, the
   author, and the match count. Archived and Later rows have their mark. G is absent.
2. Select A with the arrows and press Enter. The palette closes and the session opens at the message. Find is open with
   `cobalt lighthouse` and its match is selected. Reload the page: the search does not run again.
3. Repeat the search and select D. The row names the child session as the place of the message. Enter opens the child session.
4. Select "Search all projects". The scope becomes All projects and E joins the results.
5. Type `package.json`. "Sessions that used package.json" is a row. Enter opens the Sessions view with F under "Files and commands".
6. Type `cobalt lighthouse` and select "Show all results in Sessions". The Sessions view opens with the same text.
7. Make the window 740 px high and search again: "In messages" has at most two rows, and the results scroll below the field.
8. Open a new tab, choose a destination, and type `cobalt lighthouse`. Title results are present. "In messages" is absent.

Walk — Sessions view:

9. Press ⌘E and type `cobalt lighthouse`. Only the groups with a result are present. Move with ↓: the preview follows and
   shows the messages around the match, with the matched one marked.
10. Type `lighthouse` and select A. The preview gives the position in four matches, such as "1 of 4". With the caret at the end, →
    goes to the next match and ← goes back. At the first match, ← moves the caret. Enter opens the session at the previewed match.
    Repeat in a session with more than 50 matches: → passes each match once, the count stays, and → at the last match goes to
    the first one. The "Previous match" button at the first match goes to the last one. Add `from:me`: the count has only your matches.
    Give D a title with `lighthouse` and two messages with it in its child only. D is under "Sessions", and its preview shows and names
    the child with "{n} of 2". Enter opens D. After →, Enter opens the child at the previewed match.
11. Open the filter button and add "Written by" → "Me". It becomes a chip and "Sessions" has no rows. Backspace in an empty
    field removes the chip. Backspace again returns to the commands.
12. Type `project:`. Project names show with session counts when the text also has a word. Tab accepts the first one as a chip.
13. Type `project:nope lighthouse`. The view reads "No project named “nope”" and offers to clear the filters. Try
    `before:yesterday lighthouse`, `from:bob lighthouse`, and `is:open lighthouse`: each one names its problem.
14. Type only `is:archived`. The view reads "Add a word to search, or use file: or cmd:.". Type only `project:nope` and a space:
    the view reads "No project named “nope”". Type only `before:yesterday` and a space: the view names the date.
15. Type `file:package.json`. F is under "Files and commands" with "Changed once" and the time. Type `file:docs/plan.md`: F reads
    "Read once". Type `cmd:"go test"`: F reads "Ran once". Change a file through a shell command only: `file:` does not find it.
16. Add the date filter "Last 30 days" and then "Last 7 days". One date chip stays, with the new value, and the results follow.
    Type `after:30d after:7d cobalt`: the results are the ones of 30 days, in both orders.
17. Rewind A to before a match while the palette shows it. The preview reads "This message is no longer in the session.".
    Repeat the same search at once in the palette and in the list: the removed message never shows, not even for a moment.
18. Make the palette narrow. The preview is absent, and results and keys still work.

Walk — session list:

19. In the active list, type `cobalt lighthouse`. Title matches stay in their groups, "In messages" follows, and archived and
    Later sessions have their mark. ↓ moves from the field to the first result. Escape empties the field and the list
    returns to its earlier scroll position. Type the text again, select a result, and send a message with the phrase from
    the CLI to a session that has no match. Its row shows in less than a minute without a loading state, and the selection and the
    scroll position stay.
20. Select a worktree for the window and search for a text of another worktree. The search finds it.
21. Open Archived and search. Only archived sessions show. "Search all sessions" keeps the text and searches the active list. Repeat on Later.
22. Open Pinned and search. Titles narrow and "In messages" is absent. Repeat on Always-on agents.
    In View options, select Always-on agents → Drawer in a project with an always-on agent, then search a word of its
    conversation. The drawer leaves, the agent's matches show in the groups and in "In messages" with the other sessions, and
    the group counts include them. Empty the field: the drawer returns as it was. Repeat with Avatar strip.
23. Open the row of a message result. The session opens at the message. The message rows take no selection and no drag.
24. Type `project:alpha lighthouse` in the list. Title matches show in a separate "Sessions" group. Type `file:package.json`:
    F is under "Files and commands" with "Changed once", and its row opens the session at the last use.

31. Stop the daemon and type a new word in the Sessions view: "Couldn’t load sessions" with **Retry**. Start the daemon and
    press **Retry**: the results come for the same word. With the daemon stopped, open the session list without a text: it says
    that the sessions did not load, and it does not say that there are no sessions.

Walk — scope, computers and language:

25. Create a session with the phrase in a second profile. From the first profile, no surface shows it, and
    `project:` with a project of that profile reads "No project named …".
26. Connect a second computer with this version and search with it in scope. Its rows name the computer and open there. Connect one with
    an older version: its title matches show, with "{computer} shows title matches only. Update it to search messages.".
    In a project that the second computer does not have, its rows are absent from the palette root and from the Sessions view.
    "Search all projects" adds them.
    Rebuild the index of the second computer and search: a note names it and shows the progress. Stop its answers: the note reads
    "{computer} didn't answer. These results don't include its sessions.". Search in All projects and then select one
    project: no row of another project shows while the new results come.
    Let only the project list of the second computer fail (`GET /api/workspaces` returns 503) and search in a project that both
    have: the palette root and the Sessions view show the same note, and no row of another project of that computer.
27. Change the language to Brazilian Portuguese. Repeat steps 1, 9, 13 and 19. All text is Portuguese and the filter keys stay English.
28. Repeat step 9 with a screen reader. It announces the result count, and the marked words read as part of the sentence.
    Search for a two-letter text that is only in an old message of a home with more than 20,000 messages. The note "The search didn't
    read everything. Try a longer word or add a filter." shows without results, and the screen reader announces it.
    In the session list, search a word that is in more than 50 titles, without a filter. The same note shows, and the screen
    reader announces it with the count.

Walk — CLI and native tool:

29. `compozy session search --all "cobalt lighthouse" -o json` from `alpha` returns the same sessions as step 1. Add
    `--archive only`, then `--later only`, then `--all-workspaces`: the rows follow. `--match words` with `--all` exits `2`.
30. From an agent session that has the phrase, call `compozy__session_search_all`. The calling session and its children are absent.
    With `include_self: true` they are present. Call `compozy__session_search` with `match.session_id` and `match: "words"`:
    the same message is present with `segments`.

Search latency — In the Runtime benchmarks workflow, open the Session search p95 job for the PR head.
Record the six p95 values in milliseconds. Each value must be below 100 ms.
Use the `session-search-<head SHA>` artifact for the raw samples.
The workload uses 20,000 sessions, 250,000 messages and 100 searches per case.
It covers common terms across the library, the newest project and the oldest project, frequent terms, rare terms and two words.

Owning automated coverage: `internal/searchtext`, `internal/sessionsearch` and `internal/api/core` suites for the language, the
order and the routes; `internal/cli/session_test.go` and `internal/tools/builtin/builtin_test.go` for the CLI and the tool;
web `use-os-palette-root.test.tsx`, `session-list.test.tsx` and `use-session-search.test.tsx`; and the "session search" block of
`web/e2e/__tests__/session-hardening.spec.ts` for steps 1, 2 and 19 with an archived session.

QA impact 2026-12-23 (session search): all steps are new and are not walked.

QA impact 2026-12-25: step 31 is new and is not walked.


## Badge filters

1. Create 51 idle sessions with the same word in the title. Give an older working session the same word.
2. Search for that word in the Sessions view. Check that a plus sign marks counts for incomplete groups.
3. Select **Working**. Verify that the older session appears even when the first 50 matches were idle.
4. Repeat with `compozy session search --all --badge running <word>` and `compozy__session_search_all`.
5. Link an older computer. Verify that its results still filter locally and that no unknown parameter error appears.

## Search page replacement

1. Index 200 messages with unique terms and file names in one session.
2. Compare the message matches, target rows and use counts in the palette and CLI.
3. Rewind past the last use of a file. Check that its result disappears.
4. Rebuild the index. Repeat the search and compare the remaining messages and use counts.
