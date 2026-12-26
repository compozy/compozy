---
id: ET-web-session-pr-chip
area: ET
title: Read a session's pull request in its window topbar and act on it from the chip
persona: Bruno
journey:
expected: The header shows the PR number and one status mark. The menu shows the check counts, failures, review status and merge conflicts. Stale data has a clock mark. Without a PR, the header shows the branch name. A long name keeps both ends. Focus or hover to read the full name. Session details keeps linked work available in narrow windows. The chip menu leads with the managed worktree's exit action (Commit & push / Push / Create PR through the existing exit dialogs and progress), else "Fix failing checks", else "Address review comments", else Open PR; then Open PR, Review changes, Refresh (with the last check time) and any remaining "Ask the agent" prompt; then the item's worktree (hint "Runs here" where the session runs), Copy pull request link, Link another… and Unlink from this session. A Linked work row's menu and the session menu's `Pull request #N ▸` are the same tree. Unavailable actions are absent; a session the operator cannot control gets no exit action and no agent prompt. A prompt is one normal user message naming the PR number, URL and head (plus the failing checks), queued behind a running turn and resuming a stopped session. Refresh spins the chip and lands fresh facts, or keeps the cached facts and toasts the cause. The chip re-reads every 60 s while the document is visible.
entry_points: web session window topbar (session-pull-request-chip, session-pull-request-menu); GET /api/sessions/{id} (`branch`, `pull_request`, `pull_request_lookup`); POST /api/sessions/{id}/pull-request/refresh; worktree exit plan + WorktreeCommitDialog / WorktreePrDialog
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-route-chrome-topbar; ET-web-sessions-board-toggle; RT-web-attention-toast-delivery
---

Introduced by the Sessions Kanban spec (`.compozy/tasks/sessions-kanban`, US-004..US-008, E2E-001, E2E-003, visual contract VC-01..VC-18).

Walk (real GitHub credential, disposable repository): open a session working on a fresh feature branch; the topbar shows `⎇ <branch>` with the pending marker, then the bare branch once the lookup confirms no PR. Ask the agent to open a draft PR; after the turn settles the chip shows `#N` and a spinner. Open its menu to confirm **Draft**. Let CI fail: the chip shows "N failing" in danger and its menu leads with "Fix failing checks"; send it and confirm one user message naming `#N`, the URL, the head SHA and the failing checks. Mark the PR ready and approve it with green checks: the chip shows a check mark only after a fresh read. Confirm **Ready to merge** in the menu. Disconnect GitHub and press Refresh: cached facts stay, a toast names the cause, and the chip gains the stale clock. In a managed worktree with uncommitted changes the menu leads with the exit plan's action and runs it through the existing commit/PR dialogs. A spawned (non-controllable) session's menu has Open PR and Refresh only.

Owning automated coverage: E2E-001 and E2E-003 (`web/e2e/__tests__/session-pull-request-chip.spec.ts`, store-seeded cache rows), `lib/__tests__/pull-request.test.ts` (UT-060..UT-064, UT-073), `use-session-topbar-slot.test.tsx` (chip placement, menu primary, non-controllable menu), `query-options.test.ts` (UT-072). The real-forge refresh and exit-action legs are not covered by the seeded browser walk.

QA impact 2026-10-24 (review remediation; integrated re-walk pending): with dirty
changes and a commit-primary exit plan, the chip offers the enabled Commit & push
row. After switching a managed worktree's checked-out branch, the chip and board
resolve the current status branch; detached HEAD does not retain the old PR.
Focused evidence: pull-request menu suite and real SQLite branch/board suites pass.

Linked work 2026-11-02: the chip now names the most urgent linked item, not only the
session's branch, and a session with several items shows `+N PRs` or `+N more` beside it.
Exit actions, Refresh and prompts on the chip stay with the session's own branch; another
branch's lead offers Open PR and a list reread, as does its list row. A lone rolled-up item's
chip menu offers Open session for its child. The walk lives in
`ET-session-pull-request-link`; `E2E-006` owns the seeded journey in CI.

Linked work 2026-11-03 (#1203): a session with several linked items no longer promotes
one of them. The head shows a single chip with the PR icon, `N linked PRs` (or `N linked`
when one is a branch), with a calm dot when an item needs you; it opens the list, where each
item keeps its own status. A single linked item keeps the full chip described above.

Release regression 2026-10-24: the Fix failing checks journey must send exactly
one user message naming the PR and failing check, and the fixture agent must
accept it and answer. A provider error echo is not evidence of successful prompt
handling. The existing E2E-003 owns this check; CI re-walk is pending.

QA impact 2026-11-04 (#1263, forge quota): when the forge reports a rate limit the
chip keeps its cached facts with the stale clock and the tooltip and Refresh toast read
"Rate limited by GitHub until HH:MM". Until that time Refresh, the turn-end check and
list reads return cached facts without calling GitHub. Branches without a PR are
looked up again after 10 minutes, backing off to an hour; removed worktrees show their
cached PR without a lookup. Focused evidence: `TestManagerForgeQuota`,
`TestPullRequestService`, `TestServiceStatus` (400 removed + 3 active worktrees make 3
forge calls per list read), and `lib/__tests__/pull-request.test.ts`.

Review follow-up (#1263): an incomplete match keeps the one-minute retry window,
and a failed lookup becomes due at its retry time even over terminal cached facts.
A removed row sharing a branch name with an active row in another repository must
retain its own cached PR without a forge call. A queued automatic display refresh
is discarded on removal; explicit delivery evidence remains separately readable.
Primary quota exhaustion uses the later valid reset; a secondary limit with quota
remaining and no Retry-After uses the one-minute fallback. Search/read RPC failures
carry the same rate-limit cause and reset into the shared gate.

QA impact 2026-12-24 (canceled checks): on a pull request with green CI, add a label that starts
a second CI run and cancels the first one. While the second run works, the chip shows pending. After
the second run is green, the chip shows no failure, the menu has no "Fix failing checks", and
**Ready to merge** is available. Cancel the newest run by hand: the chip then shows the failure.
Focused evidence: the GitHub forge provider suite. The walk is pending.

In a fork with a confirmed parent, verify that the branch chip can show the parent request.
Verify that numbered session links and picker results use the fork, even when the parent has the same PR number.
Refresh both views. Verify that neither replaces the other repository's URL, state or checks.
Confirm that Open PR names the contributor and target repository before submission.
Remove the parent remote in a second workspace. Confirm that PR discovery there stays in the fork.
Check access denial, missing or expired login, SSO, and repository visibility messages in both languages.
