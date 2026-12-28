---
id: TA-merge-gate
area: TA
title: Merge only through the merge-gate gate
persona: Bruno
journey: J-deliver-through-agents
expected: In a sandbox repository, merge-gate finds green pull requests through its check-in source, merges them one at a time with a head-bound squash, moves conflicts and stuck pull requests to an executor, refuses moved heads, non-green CI and incomplete handoffs, and runs a release only on a direct operator message.
entry_points: compozy agent instance check merge-gate; compozy session prompt <merge-gate session> 'ready: #<pr> <sha>'
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-11-02-spec-cycle/QA.md
overlaps: TA-spec-conductor-delivery
---

This agent exists only in this repository, so run it in a sandbox repository and never against the
real remote. Approve the `merge-candidates` script and the check-in authority first.

Check-in path:

1. A pull request with green CI, no open thread and the review coverage gives one `kind=ready`
   item. The check-in starts `merge-ready` by itself, and the main session verifies the live head
   and merges it.
2. A pull request with pending checks gives no item, unless they stay pending for three times
   `idle_minutes`. When CI ends green, the next check-in reports
   it without a new push.
3. A failed check, an open thread or missing review coverage gives `kind=stuck` only after the pull
   request did not move for `idle_minutes`. A conflict gives `kind=conflict` in the same way.
4. The gate leaves a pull request alone while a session works on it. Otherwise it sends one request
   with the evidence to the session of that branch, or starts an executor. It never repeats the
   same request for the same head and cause.
5. An unchanged set of items starts no model turn. The item key changes after six hours, a new check
   run or a new cause, so the daemon does not drop the next proposal as a duplicate.

Handoff path, from a session of the same workspace. Each refusal names the failed condition:

6. A valid `ready: #<pr> <sha>` with green CI is merged. A moved head, a message without an exact
   head, an open thread, and a pending, failed, cancelled or missing required check are refused.
7. A merge that GitHub rejects is reported with its reason. The gate never uses `--admin` or
   `--auto` and never changes repository settings.
8. A release that another agent asks for is refused. A direct operator message runs a dry release
   that ends only at the published sandbox release, with every other merge on hold. A check that
   the operator accepts in a direct message covers only the named pull request.

The definition changed after the last report, so that report is not evidence for the check-in path.
