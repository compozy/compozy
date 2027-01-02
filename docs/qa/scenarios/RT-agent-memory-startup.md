---
id: RT-agent-memory-startup
area: RT
title: Agent memory is a bounded startup snapshot shared by definition identity
persona: Dora
journey: J-31
expected: Always-on sessions receive fenced notes from the correct profile and definition origin. On-demand sessions receive no memory. Existing sessions retain their startup notes after edits.
entry_points: agent memory CLI and API; session startup
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-11-03-vocabulary-alignment-qa.md
overlaps: MS-web-stays-on-placement
---

1. In an isolated lab, create a user-level always-on agent and add a note from workspace A.
2. Start that agent in workspace B. Inspect the startup manifest and confirm the note retains its source scope inside the agent-memory data fence.
3. Edit the note, then send another turn to the running session. Its startup snapshot remains unchanged. Start a new session and confirm it receives the edited note.
4. Define a repository agent with the same slug. Confirm it starts with separate memory; repeat with another operator profile.
5. Include Markdown fences and a closing `compozy-agent-memory` tag in a note. Confirm the rendered section keeps both inside the data envelope.
6. Confirm an on-demand agent receives no memory section and an empty memory file adds no section.

Implementation evidence: `TestAgentMemoryStartup` exercises the composed startup assembler with the real file store. The public-interface walk remains pending the CLI/API slices; unit evidence does not mark this scenario walked.

API parity checks: repeat inspect, digest-checked edit, add, replace, remove, search, validation, history and rollback over HTTP and UDS. A stale digest returns 409 with `agent_memory_conflict`; an on-demand definition returns 422 with `agent_not_always_on`. For agent callers, use two repository definitions with the same slug and confirm the caller cannot select the other origin. The shared-handler suite exercises file-backed mutations; network transport and native-tool walks remain pending.

Native-tool checks: in an always-on session, add a note, replace its text, search the result, then remove it. Confirm the structured digest/budget and removal count. Reject target agent/profile/workspace fields and on-demand callers. Repeat own-memory writes under `approve-reads`, then confirm `deny-all` still requires approval. Registry tests cover the file store and dispatch; the live lab walk remains pending final integration.

2026-11-01 (always-on-agent N-47) QA impact: replace a repeated substring so the
result exceeds 1,000 characters. Expect `agent_memory_entry_too_large` and unchanged
content/digest. A result of exactly 1,000 Unicode characters remains accepted,
including entries with expiry metadata. Owning filesystem suite: `TestStore/Should_bound_replacement_results_and_preserve_notes_after_rejection`.

2026-11-01 (always-on-agent N-52) QA impact: a memory retirement filesystem
failure must return an error before deleting the agent definition. Repair the
filesystem and retry the same deletion; it must retire the original notes and
remove only the requested definition. Canonical handler coverage extends
`TestBaseHandlersAgentDefinitionMutations/Should_delete_only_the_effective_workspace_definition_and_disclose_the_global_twin`.

2026-11-01 (always-on-agent D-26) QA impact: call memory inspect/read from an
agent session in Global scope without a project selector. Resolve that profile's
Global definition and memory origin without passing an empty project reference
to the workspace resolver. Owning shared-route regression: `TestAgentMemoryRoutes/Should_read_Global_memory_as_an_authenticated_Global_agent`.

2026-11-01 (always-on-agent N-48) QA impact: a same-name manually started session
without instance lineage must receive a denial from authenticated memory routes
and native memory tools. An instance main or same-agent descendant retains access.
Add a note in a named project and confirm its source is the project name, not its
opaque ID. Read, history, and mutation digests use `sha256:<hex>`; round-trip that
complete value through edits and rollback. Owning suites: `TestAgentMemoryRoutes`,
`TestAgentMemoryNativeTools`, and the real filesystem `TestStore` suite.

2026-11-02 (PR 1134 repair validation): open the Memory editor from a user-level
definition (`workspace=@user`) and confirm it loads. Add a note from a project
that inherits that definition, then read it from User scope and another inheriting
project. The content and digest must match even when the catalog republishes the
resolved definition under each project's visibility scope. A repository override
with the same name must retain a separate memory. `TestAgentMemoryRoutes` owns the
explicit User selector; `TestAgentMemoryStartup` owns definition-origin identity
and parity between catalog projection and startup memory.

QA impact 2026-11-03 (#1199 vocabulary, v0.5.1): memory routes and tools called for an on-demand agent return `agent_not_always_on`; the experimental routes have no compatibility window. Not walked; S4 walks it on the integration head.

2026-11-12 (always-on binding context) QA impact: the startup snapshot now holds notes
only. A line starting `- [rule] ` is an operator rule: it is left out of the
`compozy-agent-memory` fence and delivered with turns in `compozy-standing-context`
(`RT-always-on-standing-context`). Re-walk steps 2, 3 and 5 with one rule in the file and
confirm the fence text says rules arrive in the standing context. Agent memory tools refuse
rule edits with `agent_memory_rule_protected`; `compozy agent memory add --kind rule` and the
HTTP add route with `kind: "rule"` write one. Owning suites: `TestStore`,
`TestAgentMemoryRoutes`, `TestAgentMemoryNativeTools`,
`TestPromptInputCompositeIntegrationStandingContext`.

## Note identity and source

1. Add two notes with similar text. Inspect them with `compozy agent memory inspect <agent>`.
2. Use `compozy agent memory edit <agent> <entry-digest> <text>`. Confirm only the selected digest changes.
3. Use `compozy agent memory forget <agent> <entry-digest>` with the old digest. Expect HTTP 409 and `agent_memory_conflict`.
4. Read an expired note with `compozy agent memory archive <agent>`. Compare the digest with the native search result for `{"document":"archive"}`.
5. Compare learned notes across HTTP, UDS and CLI. Check the source session and turn.
6. Repeat the digest changes as an agent. Expect HTTP 403 and `person_only`.
7. Forget the archived note as the operator. Repeat extraction from the same source. Confirm the note stays absent.

## Automatic learning and recall

Use a disposable profile, a second profile and two instances of one definition. Keep one session open before the correction.
Use synthetic facts and a test credential that the redactor recognizes. Retain only redacted evidence.

1. Add a rule and a note that names Tuesday as the office day. Record both entries and the startup snapshot.
2. Tell the main session “The office day is now Wednesday.” Allow 15 idle minutes.
3. Open **Memory** and select **Learned**. Expect one Wednesday note. The active document must no longer contain the Tuesday note.
4. Select **View original message**. Compare the exact quote, session and turn against the correction.
5. Start a fresh batch with another fact. Send 20 operator turns without an idle interval. Expect one extraction batch for those turns.
6. Include the test credential in a separate correction. Check the extraction input and the saved notes. Neither may expose the credential.
7. Propose a rule change through extraction. Compare the original rule after replacement, archival and recall. Its text must stay identical.
8. Ask the earlier session about the office day. Expect Wednesday inside `<compozy-memory-recall>` without a change to its startup snapshot.
9. Ask an unrelated question. Expect no office note in recall. Start a fresh session and check for duplicates of startup notes.
10. Add four related notes outside the startup snapshot. Repeat a related query in a turn, a scheduled job and a check-in.
11. Expect at most three recalled notes and 1,500 characters in total. Recall must add no model call.
12. Compare the other instance with the same origin, a repository override and the second profile. Only the shared origin sees the correction.
13. Disable **Automatic memory** for one instance. Repeat the learning interval. Existing notes, manual edits and follow-up settings must remain available.

## Forget, archive and rebuild

Use separate copies of the lab for each interrupted operation. Keep the source files outside the index recovery fixture.

1. Edit a learned note by digest. Check that the new digest retains the source link and the old digest cannot change another note.
2. Start deletion of the edited note. Interrupt the daemon after it records the removal intent and before it writes the Markdown file.
3. Restart with the same home. Before extraction or recall, expect recovery to remove the note and complete the intent.
4. Replay the original turn. Search active and archived notes and inspect a related prompt. Expect no copy of the deleted note.
5. Repeat with extraction already running when the operator deletes the note. Finish extraction last. The note must stay absent.
6. State the same fact in a later operator turn. After learning, expect a new note linked to that later turn.
7. Open the note without access to its source session. Expect no link that discloses the source.
8. Let the daily sweep process a note past its `until` date. Check **Archive** and `compozy agent memory archive <agent>`.
9. Compare the archived digest with the original. Automatic recall must exclude the archived note.
10. Start a lab copy with both Markdown files intact and the derived memory index absent.
11. During the rebuild, check the search status. An operator turn must still run without recalled text.
12. After the rebuild, search both documents. Compare digests, source identities and counts. No deleted note may return.

## Repeated notes and individual undo

1. Teach an agent the same fact on two dates. Add eight other notes and one rule.
2. Open **Settings → Automation** and turn off **Join similar memory notes**. Check that `agents.always_on.memory_tidy` is `false`. Wait for daily maintenance. Check the newest note, both sources, archive and unchanged rule.
3. Read `compozy agent memory changes <agent>`. Compare the author, time and lines with `compozy__agent_memory_changes`.
4. Add a different note. Use `compozy agent memory undo <agent> <change-id>` as the operator.
5. Check both original notes, their sources and the later note. Check that the archive lost only the duplicate.
6. Repeat the request. Expect `memory_already_back`. Try from an agent shell. Expect `person_only`.
7. Enable model suggestions. Confirm that different dates, names and negations prevent a merge.
8. Edit a joined note. Expect `memory_changed_again` for the earlier merge. Forget the edited note and check both sources.
9. Repeat the list and undo operations over HTTP and UDS in a second project. Check isolation.
10. Save a note, remove it and save the same line again. Add a different note.
11. Check that the first addition has `can_undo: false`. Expect `memory_changed_again` on undo. Check that both notes remain.
12. Undo the second addition and the removal. Undo the first addition. Check that the different note remains.
13. Edit an archived duplicate and restore its text with another edit. Expect `memory_changed_again` for the original merge.
14. Include `Keep ‘ID’` and `Keep ‘Id’` in ten notes. Expect both after maintenance with model suggestions disabled and enabled.

### Changes in the web app

QA impact 2027-01-01 (always-on parity S28). Not walked.

1. Open **Memory** of the agent. Expect author, time and only the changed lines for each change, newest first.
2. Find the joined notes. Expect one line "Moved to the archive" and the explanation. Open **2 sources** and follow both links.
3. Select **Undo** on that change. Expect both notes on the board, the later note unchanged and "You undid this change."
4. Edit a note, then find the earlier change of that note. Expect the reason as visible text and no **Undo**.
5. Keep the page open. Change a note from the CLI, then select **Undo** on its earlier change.
   Expect the reason in the message and then in the row.
6. Edit a note on the board without saving. Expect disabled **Undo** buttons and the reason above the list.
7. Use **Older versions** to restore a complete version. Expect that restore as a new change.
8. Delete a source session. Expect "The original session is unavailable." for that source only.
9. Switch projects and profiles. Expect no change of the earlier scope.
10. Repeat steps 1 to 4 with the keyboard, at 390px and in Brazilian Portuguese. Focus must stay in the card after **Undo**.
