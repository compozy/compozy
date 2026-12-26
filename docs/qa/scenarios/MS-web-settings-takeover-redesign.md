---
id: MS-web-settings-takeover-redesign
area: MS
title: Settings takeover shell with srow pages and save models
persona: Dora
journey: J-administer-runtime-settings
expected: The settings window renders the 264px takeover sidebar (the host's Close Settings action closes the window; search with `/` shortcut filters sections; Basics/Personal/Agents/Advanced groups; runtime foot naming CompozyOS, never "daemon") collapsing to a chip strip under 56rem. Section labels read Remote access, Notifications, and Diagnostics, while their slugs stay `gateway`, `attention`, and `observability`, and searching the retired word still finds the renamed section. Pages use one-decision srows with consequence sentences, at most one Advanced fold per page, and choice cards with neutral selection. Draft pages show the floating save bar only when dirty/saving/error and flash "Saved" after a clean save; restart-needed changes surface the typed restart notice.
entry_points: web settings window (General, Automation, Skills, Hooks, Extensions, Diagnostics, Notifications, Remote access)
qa_status: untested
bug_ids: BUG-20261004-settings-search-shortcut-inactive; BUG-20261004-settings-choices-ignore-window; BUG-20261004-settings-idle-timeout-display; BUG-20261004-settings-startup-false-offline; BUG-20261004-settings-offline-save-stuck
fix_status: fixed
retest_status: pass
fix_commits: b4166a6c2; baec8d019; 3268b7477; 4ce6fd811; 23dddb441
evidence: docs/qa/evidence/2026-10-02-untested/settings-idle-typeahead-dora-after-reload-observed.json; docs/qa/evidence/2026-10-02-untested/settings-idle-typeahead-dora-after-save.json; docs/qa/reports/2026-10-02-untested.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: MS-037; ET-012; ET-044; ET-045
---

2026-08-20 retry: skipped by explicit user instruction. No settings search, save, or error path was walked.

Introduced by the opendesign settings redesign (docs/design/opendesign/_done/settings/settings-general.html and siblings, implemented 2026-07-21). Historical visual contract evidence: .compozy/tasks/os-shell/evidence/visual/opendesign-redesigns/VC-S1/.

2026-08-20 qa-impact: reset by the normie-friendly UI foundation pass. `settings/lib/sections.ts`
renamed the `operator` group `Operator` → **Personal** and three section labels: `Gateway` →
**Remote access**, `Attention` → **Notifications**, `Observability` → **Diagnostics**. Slugs, routes,
and config keys are unchanged — these are UI aliases.

The retired words were folded into each section's `keywords` string on purpose, so the search field
is a first-class part of the walk: typing "gateway", "attention", or "observability" must still land
on the renamed section. An operator with the old vocabulary in their head is the realistic user here,
and losing them to a rename would be the actual regression.

Also re-read the restart/apply surfaces and the operator-verb error copy in this pass
(`lib/restart-presentation.ts`, `settings-apply-records-panel.tsx`): the humanized-error sweep
rewrote raw failure strings into plain sentences, so a settings failure should now name what did not
happen and what to do, without a Go error string as the primary text.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

QA impact (#2135): section GET responses include a `revision` token (`sha256:...`), and section update requests (`PATCH`/`PUT`) send `expected_revision`. Concurrent edits from another tab, CLI, or config write return `409 Conflict` (`code: "settings_stale"`, `current_revision`) without overwriting the newer state; the floating save bar surfaces the conflict with **Reload latest** and **Reapply changes** actions.

2026-10-04 Dora navigation walk: `/` does not focus the visible search after fresh entry or a
neutral content click. The three retired-word aliases, browser Back and the compact chip strip
work. BUG-20261004-settings-search-shortcut-inactive owns the failure; complete save-model and
visual-reference legs remain pending. Evidence: settings-navigation-dora-ended.json and the linked
receipts under docs/qa/evidence/2026-10-02-untested/; all four screenshots inspected.

2026-10-04 repair: b4166a6c2 fixes keyboard entry and passes the original-persona final-bundle
replay. The fix/retest fields describe that defect; the full scenario remains untested while its
remaining save-model and visual-contract legs are open.

Reference reconciliation before the remaining visual walk: ff60d4ea1 moved the named General
prototype to `_done/settings/` with only the page title changing from Compozy to CompozyOS.
The current artifact retains that provenance; later font and retired-surface changes are recorded
in its Git history. The historical VC-S1 bundle is absent in both this worktree and the owner
checkout, so it supplies no current evidence. COPY.md's UI aliases own Basics/Personal/Agents/
Advanced; live OS host chrome owns Close Settings. These explicit owners replace the obsolete
group/exit wording above without changing search, navigation, save or restart requirements.

2026-10-04 continuation: The clean 864px visual pair reveals permission choices that ignore the compact Settings layout. BUG-20261004-settings-choices-ignore-window owns the mismatch; use the existing window container token and re-walk. Save/error/restart coverage remains separate.

2026-10-04 final General replay: permission choices stack at 864px and retain three columns at
1440px. Both final visual-contract bundles pass after individual image inspection. Follow-up
behavior walks Unsaved, Discard, Saving and Saved; independent API reads and reload confirm both
the changed value and restoration of the complete baseline. The native timeout-select attempt
did not change its value and remains unverified. Other Settings pages and error/restart legs
remain pending; clean General parity and its successful save do not settle the full scenario.

2026-10-04 fresh Dora timeout walk: choosing 4 hours and saving persists 4h0m0s, but the
save bar remains dirty and reload shows Never. BUG-20261004-settings-idle-timeout-display owns
this divergence. The typed Restart needed notice is visible. Public PATCH cleanup restores the
entire baseline after the closed session. The compact-choice repair is verified at baec8d019;
other Settings-page/error/restart legs remain separate from this failed General save.

2026-10-04 repaired General replay: Dora saves four hours, observes Saving then Saved, and
reload still displays four hours with the typed restart notice. Restoring Never through Web
returns the complete baseline and current runtime state; invalid-duration public PATCH returns
400 without changing it. All five screenshots are inspected; the 20-frame recording is closed.
The existing 48 focused tests and Web typecheck/build pass; fix SHA and gate remain pending.

2026-10-04 delivery and startup finding: the idle-duration repair is verified at 3268b7477
after the exact-tree gate passes. Fresh entry also reveals an enabled Settings button before its
command is available; clicking it reports a reachable CompozyOS as unreachable and requires a
later click. BUG-20261004-settings-startup-false-offline owns that defect. The broad row remains
Fail until this repair and the remaining page/error legs are completed.


2026-10-04 remaining-page walk: startup availability is verified at 4ce6fd811. Memory and
Diagnostics save/reload/restore, negative retention validation, truthful empty Hooks and local-only
Remote access audit pass. Extensions persists, but an offline Save stays on Saving with both
actions disabled, then auto-submits on reconnect. BUG-20261004-settings-offline-save-stuck owns
that error-recovery failure. The closed 41-frame session, 15 inspected PNGs and independent
public reads are recorded in the report. All complete config baselines and current runtime
state are restored, with no restart or active sessions. The broad scenario remains Fail.


2026-10-04 final offline repair replay: Extensions now explains the failed save, keeps its draft
editable and permits Discard while offline. Reconnection alone does not write; explicit retry
shows Saved, persists through reload and can be restored. Memory and Notifications recovery
canaries pass. Eight final PNGs are inspected and the 26-frame recording is closed. Full config
baselines and current runtime state are restored. The broader page/navigation/visual legs have
current-cycle proof; required gate and commit bookkeeping remain before promotion. Evidence:
settings-offline-guidance-dora-ended.json and related receipts in the report evidence directory.

2026-10-04 closure: offline recovery is verified at 23dddb441 after the exact-tree gate passes
(693 Web files / 6,982 tests). All named page, navigation, visual, draft/save/error and typed
restart legs have current-cycle proof. Set the complete scenario to pass/fixed; all five
linked defects are verified. The separate Notifications delivery charter retains its own gaps.

CI follow-up 2026-10-05: The focused real-daemon browser recovery scenario creates
two live sessions before injecting restart failure and confirms the warning,
failure reason, and retry control. That simulated restart projection is now owned by
`web/src/systems/settings/components/__tests__/settings-restart-notice.test.tsx` (failure, warning,
and retry) and `web/src/systems/settings/hooks/__tests__/use-settings-restart.test.tsx`
(polling and failure propagation); `settings.spec.ts` retains the real-daemon restart journey.
The non-loopback transport scenario verifies
the fixed safe refusal remains visible through the root error boundary while
HTTP is denied and UDS/CLI config access still works. Both re-walks passed. See
[PR 691 CI remediation](../reports/2026-10-05-pr-691-ci.md).

QA impact 2026-10-07 (memory removal): Settings now lists 18 sections; the Memory section and `/settings/memory` were removed (a restored Settings window on that route lands on the overview, and a direct visit renders not-found). The takeover shell contract is unchanged; the "Memory page" remarks in the 2026-10-04 walks above are historical. No verdict change.

QA impact 2026-11-01 (responsiveness audit): restart consumers now observe the
active-session count and restart-required flag from the shared status query.
Unrelated uptime/health updates must not alter the restart notice; live session
counts, externally applied restart requirements, dismiss/snooze state, failure
details, and retry must remain current. The status cache still retains its full
response and polling cadence is unchanged.

The [performance report](../reports/2026-11-01-performance/events-settings.md)
records the Profiler comparison and focused hook/notice verification. The real
Settings restart journey and current-head CI remain pending for this audit;
historical verdicts above are unchanged.

## Setting rows at narrow widths

1. Open General and Terminal in a narrow Settings window. Confirm long controls wrap below their labels before they crowd the text. Switches stay beside the first line when space permits. Check that errors and consequences remain visible at increased text scale.
2. Tab to Automations under Manage in Automation, then to Settings file changes in General. Verify the focus outline is visible within the panel, including at its edges. Activate each row and confirm that its destination or action is unchanged.
3. Search Settings for **shell** and open Terminal. With help closed, confirm **Mark command boundaries** announces that agents can tell commands apart in terminal history. Focus **About command boundaries** and read how shell markers identify the start and end of each command. Press Escape, then open it by touch and tap outside. The switch and any pending edits stay unchanged. Confirm a validation error remains attached to its field when help is closed.
4. In General, confirm **Pause idle agents after** announces that the next message resumes the agent. Open help for the memory benefit and the exception for agents that cannot resume. Dismiss and confirm the duration is unchanged.
5. In Diagnostics, **Record activity** explains that it logs agent messages, tool calls and token use. Confirm the switch announces this effect with help closed. Open help to read that conversations are always saved and that off stops the OpenTelemetry export and the automatic deletion. See `observability.enabled` and check that the switch stays unchanged. The retention row says that it deletes older activity while recording is on. The page has no transcript control.

### Right-to-left summaries

At 890px in a right-to-left window, open Hooks with two enabled hooks and three retired ones. Read “2 of 2 hooks enabled · 3 retired” in order. Keep the layout aligned to the right. Check the registered count, retirement notices, matcher and command arguments, including trailing punctuation. Compare the session and agent counts in General and the source counts in MCP servers. Confirm each phrase keeps its own reading order as the header wraps.

### Compact windows and save recovery

- Resize the Settings window to 320px wide on a wide desktop. Compare General, Notifications, Appearance, Palette, Automation, Diagnostics and Skills with the wide view. Keep the search and chip strip reachable and the loaded content aligned with its skeleton. Expand error details in a short window and reach Try again by keyboard.
- In General, check the update recommendation and apply history in a narrow sheet. Read each hash and diagnostic. Check privacy, time zone and memory reporting for visible restart requirements. Open help with touch and keyboard, dismiss with Escape and continue editing.
- Cause a settings revision conflict. Read the complete message and tab from Reload latest to Reapply changes. Verify both actions are reachable without horizontal scrolling. Confirm a save warning remains visible beside its status or below it. In Skills, add and remove a long allowed hook name.
- Check Automation's full running state and synchronization times and Diagnostics' storage total, percentage and status together. Turn on reduced motion and change storage usage. The gauge updates without animating.

### Diagnostics and support consent

In Diagnostics, open Advanced and read without help that the limit pauses new activity summaries and keeps saved records. Open help and compare the disk usage warning with the telemetry limit. Open Create bundle in a narrow window and confirm that consent, the disabled download action and Cancel remain visible. Cancel without creating a bundle.

### Appearance loading

Compare the Appearance loading state to its final pane. The language row comes first, then the theme and motion group, then four text controls before the wallpaper grid. Confirm that the custom folder placeholder stays within Skills on narrow screens and that an invalid folder points to the error in its own window.


QA impact 2026-12-15 (session labels): Settings includes `/settings/labels` under Workspace beside Profiles (searchable by "labels", "session labels", "groups", and registered as `settings.labels` in the command palette). Deep links (`?computer=&profile=`) and picker "Manage labels" open the initiating owner directly without silently falling back to local, support zero sessions, keyboard reorder (`Move up`/`Move down`), inline stale 409 reload, Single-mode conflict diagnostics, and Archived restore without generic config save or restart. Owning coverage: UT-004 (`sections.test.ts`, `settings-window-nav.test.tsx`, `session-label-settings.test.tsx`), E2E-002 (`settings.spec.ts`).

QA impact 2026-12-24: not walked. Open General, Layouts, Shortcuts and Computers at 390px, in English
and in Portuguese. The facts below the head wrap, and no line starts or ends with a dot. The sentence
that described the Account page and the Computers page is gone, also in the views that ask for a
sign-in. In Plugin marketplaces the long button goes below the group title.

QA impact 2026-12-25: not walked. Open Extensions, Hooks and Marketplace from a link in a window 800px
high. The nav shows the open section, and the search field stays at the top while the list scrolls.
Repeat at 390px, where the strip shows the open section. Scroll the nav, then resize the window without
a change from rail to strip, and confirm the nav stays where you left it. Compare the loading state of
General with its loaded page: the five permission levels keep their height. Each switch at the end of a
settings row has one size, also in Computers, Extensions and Account. **Last checked** in General uses
the short date of the other pages.
