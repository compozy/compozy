---
id: MS-worktree-config-bootstrap
area: MS
title: Configure future worktree creation without moving existing checkouts
persona: Dora
journey: J-worktree-management
expected: Worktree defaults, parent-workspace overlays, personal-profile and workspace-profile destination layers, copy and setup bootstrap, timeouts, discovery caching, and the default task mode apply live only to future operations; invalid values name the exact config key, adoption skips bootstrap, setup failure leaves a truthful ready-but-flagged worktree, and existing paths never move after a live config edit.
entry_points: config.toml [worktrees].root|run_branch_namespace|copy_list|setup_command|setup_timeout|teardown_command|teardown_timeout|checkout_timeout|clone_child_checkouts|discovery_cache_ttl; [task.orchestration.profile].default_worktree_mode; active `--profile <name>` config context; compozy config show|list|get; compozy config set|unset --scope user|profile|workspace -o json; workspace named-profile config layer
qa_status: untested
bug_ids: BUG-20260813-default-home-global-config-reclassified; BUG-20260813-worktree-config-paths-not-mutable
fix_status: fixed
retest_status: pass
fix_commits: 2e741d9d; a216668f
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-081758-371939-lab/qa-artifacts/qa/bootstrap-manifest.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/daemon-status-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/config-operator-home-list-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/config-worktree-slow-setup-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-cancel-complete.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-cli-lifecycle; TA-task-per-run-worktree-isolation
---

QA impact 2026-08-22: profile config layers add a writable personal-profile target and hard-cut the
user scope name. Reset for the Task 13 layered-write walk; historical worktree-bootstrap evidence is
still useful but does not settle the new destination matrix.

Walk: set one worktree value at each supported user, personal-profile, workspace, and
workspace-profile destination, then create a future worktree and verify the winning source and
destination in CLI, Settings, HTTP, UDS, and native config output. Existing checkout paths must stay
unchanged when the active profile or layer changes.

QA impact: Task 01 adds the worktree configuration lifecycle and bootstrap contract; Tasks 04 and
08 expose the default task mode and public documentation. The walk must compare defaults with a
workspace overlay, reject each invalid shape as `worktree_config_invalid`, and prove the minimal
setup environment contains no daemon secret or inherited `GIT_*` value.

2026-08-13 fix replay: a fresh isolated daemon retained the native operator home, registered it as
the default workspace, and exposed a running public status without reclassifying the operator's
global config. Public config mutation then applied and removed `worktrees.setup_command` live; a
browser creation reached pending setup and cancellation removed both its checkout and branch. The
remaining invalid-value, copy, failure, timeout, cache, and default-policy matrix continues in the
Task 10 charter.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Teardown removal walk

In an isolated lab, set `worktrees.teardown_command` and `worktrees.teardown_timeout` through
`compozy config set` and verify read-back plus `live` apply history. Verify user/profile/workspace
precedence, an explicit empty command disabling the inherited command, and rejection of zero timeout.

Create a worktree whose setup creates a marker. Teardown must read that marker in the checkout,
write an external cleanup marker using `COMPOZY_WORKSPACE_ROOT`, and emit stdout/stderr. Remove it
and verify cleanup happened before checkout deletion. Observe `worktree.teardown_output` on the
worktree event stream; secret-shaped output must be redacted. Repeat with exit 7 and a command
exceeding its timeout: one `worktree.teardown_failed` diagnostic appears and removal completes.

A denying `worktree.pre_remove` hook must leave both checkout and cleanup marker untouched, even
with force. Unset teardown, repeated removal and missing-checkout reconciliation must not run it.
Dismiss a failed/missing record with an existing path: dismissal must remain metadata-only.

Validation ownership: focused real-Git lifecycle integration and canonical removal/config suites;
public CLI/HTTP/SSE lab walk remains CI-owned under the issue's local machine constraint.

Repeat removal for a worktree owned by a named profile with a different teardown command and
shorter timeout. Confirm the owner profile wins over user/workspace defaults; an explicit empty
profile command disables inherited cleanup. Print a registered multiline secret across separate
writes to stdout and stderr: after completion, neither output event exposes either secret line.
Have teardown create a new unpushed commit and confirm normal removal refuses and retains the
checkout; explicit force follows the existing removal risk policy. Output and failure events for
per-run worktrees retain their run attribution.

## Shared child checkout key

QA impact 2026-12-21 (`swarm-cow-checkouts`, QA-001): not walked. No result is recorded. The status is reset to
`untested` for this section. The deferred matrix above also remains outstanding.

1. With no config entry, run `compozy config get worktrees.clone_child_checkouts`. Expect `true`.
2. Add an `own` Swarm member. Expect the log event `worktree child checkout ready` with `method=clone` on APFS.
3. Run `compozy config set worktrees.clone_child_checkouts false --scope workspace`. Expect a `live` apply record and no
   restart. Verify that the existing member checkout does not change.
4. Add another `own` member. Expect `method=git` with `reason=disabled` and a complete checkout.
5. Repeat the read and write with `compozy__config_get`, `compozy__config_set` and `compozy__config_unset`.
   Expect the same value and scope as the CLI.
6. Set the value to `"yes"` in the config file. Expect a rejection that names `clone_child_checkouts`. Correct the file.
7. Create a worktree with `compozy worktree create`, with the key on and then off. Expect no child checkout event.
8. Unset the key in every scope. Verify that no config file contains it. With an isolated copy of the home,
   start the previous release and expect it to load the config. Add the key and expect that release to reject the file.
