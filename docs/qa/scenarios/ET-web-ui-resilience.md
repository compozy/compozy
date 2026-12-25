---
id: ET-web-ui-resilience
area: ET
title: Preserve truthful and accessible async UI across Web systems
persona: Bruno
journey: J-operate-desktop-shell
expected: Known-geometry first loads render stable Skeleton geometry for the selected rows or cards view; action-pending feedback remains local while conflicting mutations are serialized; controls backed by unavailable data stay disabled; custom filter menus expose each supported comparison exactly once; schedule previews refresh on their second or minute boundary, including after invalid input becomes valid; focus remains visible on revealed actions and disclosures; operational errors do not invalidate unrelated form fields; errors are announced; and motion is interruptible, composited, and reduced-motion safe.
entry_points: Web Agents, Automations, Loops, Marketplace, Notifications, Onboarding, Scheduler, Settings, Tasks, Vault, and Session surfaces; shared Filters; Web and UI Storybook
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /tmp/eng-ui-screenshot.EdZjtp/evidence; /tmp/eng-ui-screenshot.batch-d.X6X6Rq/out;/Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: TA-039; ET-web-loop-editor-topbar; ET-web-marketplace-landing-browse; ET-window-manager-layout-gestures; ET-web-settings-hooks; ET-web-vault-opendesign-listing; RT-021
---

Added by the 2026-07-21 full frontend systems audit. Flag only: the next QA cycle owns live
keyboard, filters, loading, mutation-race, error-announcement, reduced-motion, and responsive retesting.

2026-10-24, PR #972 post-merge review A-972-01: the shell publishes the effective reduced-motion
preference to document CSS, including React view-transition snapshots. With system motion enabled,
turn on Appearance → Reduce motion and switch loaded Settings sections and sessions; content must
update without animation. Repeat with only system reduced motion enabled and with both enabled.
Turn both off and verify content transitions resume. Check that toggling the preference does not
change the daemon window-manager revision. With either preference enabled, skeleton sweeps must
stop completely while the delayed reveal keeps its normal delay, so fast loads do not flash.
The canonical E2E-004 / E2E-013 Appearance journey
covers the real browser snapshot animations; the complete resilience scenario remains pending.

2026-09-10, issue #593: shared settings Save bars retain retry and discard actions for a valid dirty
draft after failure, while invalid drafts remain unsavable. Verify error announcement, retry after
network recovery, edit-after-failure, and discard in Layouts; keep saving actions disabled in flight.
Targeted evidence: `docs/qa/reports/2026-09-10-issue-593-layout-settings-save.md` (does not rerun the
entire resilience scenario).

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-08 (Automations spec task 07): the Jobs and Triggers web apps merged into one Automations window. Web entry points moved to `/automations` (old `/jobs*` and `/triggers*` links redirect until v0.5.0); walk through the new route. Daemon, CLI and API behavior in this scenario is unchanged.

QA impact 2026-12-24 (production visual polish): panels, menus, sheets and tooltips now run at the documented 120, 180 and 260 ms tiers, and window transitions at the shell tiers. With reduced motion on, from the system or from Appearance, the loading icon of a toast, the runtime model search, the update notice, the account grace notice and the checkpoint picker must stand still and stay visible.

QA impact 2026-12-24 (web sweep): a popover, menu, select or hover card is not visible while its trigger
is out of view. In a session that streams an answer, open the More actions menu of an old message and
let the transcript follow the answer. The menu must not stay over the window head or over another
window. Escape closes it. Then open a popover with a text field in a scrolling panel, type in it and
scroll the trigger away and back: the text and the focus stay. A menu that opens at the pointer, such as
the menu of a session row, stays visible at the edge of the screen.

QA impact 2026-12-24 (web sweep): a list does not scroll by itself under the pointer. In the value menu
of a filter with many options and in an agent or model picker, scroll until a row is partly hidden and
move the pointer onto it. The row is highlighted, the list stays still and a click picks that row. Then
hold ↓ and ↑: the highlighted row is always completely visible.

QA impact 2026-12-25: not walked. Turn on Appearance, then Reduce motion, with the system preference off. Open and close a sheet, switch sessions, open and close a branch of the session list, and open a popover: each change is immediate. The working dots, the spinning marks and the live pulses stand still and stay visible. Turn the switch off and check that motion returns without a reload.
