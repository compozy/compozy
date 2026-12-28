---
id: TA-spec-conductor-delivery
area: TA
title: Deliver a two-slice spec through spec_conductor
persona: Bruno
journey: J-deliver-through-agents
expected: A spec_conductor session delivers a two-slice spec from an untracked spec directory through one integration worktree, recovers from restarts without repeating a slice, refuses to replace an active conductor, and runs reviewers read-only.
entry_points: compozy session new --agent spec_conductor; compozy session prompt; compozy session status; compozy__worktree_list; git log --grep Spec-Slice
qa_status: partial
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
last_report: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
overlaps: RT-upgrade-spec-cycle-hard-cut
---

Spec QA-001, covering US-001, US-005.AC-2, US-005.EC-1 and child reporting.

Use a gitignored spec with two slices. S2 depends on S1. Require one reviewer.

1. Disable Swarm. Verify that delivery asks for Swarm before changing files or creating a worktree.
2. Enable Swarm. Start the conductor in the workspace root. Repeat with a session-created conductor.
3. Confirm one Swarm with build and review groups. Check explicit runtime choices and default inheritance.
4. Check the panel in English and Brazilian Portuguese. Confirm the slice, member, questions and outcomes.
5. Request a repair by mention. Verify the same session receives it without a session monitor.
6. Kill the isolated daemon with SIGKILL after the first merge. Restart it and resume the same lead.
7. Check one S1 trailer and the same Swarm ID. Verify S2 starts from the S1 merge commit.
8. Check that the reviewer uses the integration checkout and writes only its findings file.
9. Verify retirement checks the integration branch. Check the final result, proof, links and remaining work.
10. Resume a legacy checkpoint with a squash trailer. Confirm the conductor skips that slice.
11. Start another conductor while the owner runs. Verify it stops. Check the proposal gate with a missing plan.
12. Reopen a saved layout with the retired panel and an annotated session. Verify the session opens without an error.
