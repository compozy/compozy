---
id: RT-subagent-isolated-worktree
area: RT
title: Delegate independent code changes on an isolated branch
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: An isolated child starts at the caller HEAD or requested base, runs in a distinct durable worktree, receives delivery instructions, and exposes pinned Git and PR facts when it settles; admitted worktrees survive all subagent terminal paths and recovery preserves changed work.
entry_points: compozy__subagent_delegate; compozy__subagent_status; compozy session subagents show; compozy worktree deliver
qa_status: untested
bug_ids: none
fix_status: none
retest_status: pending
fix_commits: none
evidence: none
last_report: none
overlaps: RT-subagent-delegate; RT-subagent-restart; ET-web-subagent-card; RT-session-spawn-wake
---

Spec: `.compozy/tasks/agent-collaboration/_spec.md`, Business Rules 10–16. Canonical automated
owners: session subagent suite, daemon subagent integration suite and worktree real-Git suite.
Keep **Use other computers for subagents** off for this local scenario. For remote results, see [Computer distribution](RT-computer-distribution.md).

1. Commit a starting point, leave a separate uncommitted file, and delegate two tasks with the same
   title and `isolation: worktree`. Confirm distinct branches and checkouts at the caller HEAD;
   neither checkout contains the uncommitted file. Replay one request with the same idempotency key:
   its subagent and checkout identities must remain unchanged.
2. Delegate from an isolated child with shared mode, then worktree mode. Confirm inherited checkout
   for shared mode and a new checkout at that child's HEAD for worktree mode. Explicit `base_ref`
   overrides the default. Shared plus a nonblank base is rejected.
3. Commit in an isolated child and deliver with `compozy worktree deliver`. On settlement, compare
   the wake, native status, HTTP/UDS payload and CLI show/JSON: branch, base SHA, commits ahead,
   dirty-file count and PR URL/state agree. CLI show uses the compact branch/base/ahead/clean line,
   a numbered PR link and an Observed timestamp; unknown facts are omitted. Advance the base ref;
   the snapshot stays pinned.
   A missing forge returns unknown; a successful no-PR lookup returns none. Capture an async
   `subagent.settled` hook and compare its isolation/worktree snapshot with native status.
4. Exercise setup failure and hook denial: have setup write a non-ignored file before failing. No
   child is admitted; setup-failed checkouts and branches are force-removed, including setup output.
   The error is respectively isolation_failed or capability_denied.
5. Restart at each compensation boundary, including before worktree association and before child
   linkage. Confirm recovery finds the run-owned checkout and exact deterministic child. Stop and
   join the unadmitted child before cleanup; retain admitted, dirty or ahead checkouts. A failed
   rollback keeps its anchor and retries successfully on a later boot.
6. Complete, cancel, stop the parent and archive. Confirm admitted worktrees remain available and
   existing worktree removal refusals still apply.
7. Have an isolated child commit a change and leave a separate uncommitted file. After it settles,
   delegate a correction from the same parent with `prior_subagent_id`, a handoff, and
   `isolation: "worktree"`. Omit `base_ref`. Confirm the new worktree has a distinct branch and its
   `base_ref` and `base_sha` match the prior branch and its commit. The new checkout contains the
   committed change and excludes the uncommitted file. Repeat with an explicit base pointing to
   the original starting commit and confirm that base wins. Repeat with a prior shared subagent
   and an omitted base and confirm the new checkout starts at the caller's HEAD.

8. Commit an ignore rule for `reports/`. Send `files: ["reports/input"]` and `return_files: ["reports/output"]` with worktree isolation.
   Change the source during the queue. Confirm that setup cannot see the input and the child receives the original bytes.
9. Change the input in the child. Create the requested report and a dummy `.env.local` under the output folder.
   Compare `file_return` in the hook, status, CLI, HTTP and UDS. Expect two returned files and one credential exclusion.
   Confirm that the parent checkout stays unchanged. Delete the subagent and confirm that the return folder disappears.
10. Restart while another request waits. Confirm one parent wake, status `failed`, error `delegation interrupted` and removal of `in`.
11. Request 65 input paths, then 501 regular files, then more than 50 MiB. Expect refusal before the child starts.
12. Exceed the size limit in the requested output. Confirm `file_return.state = too_large`. The output stays in the worktree.
