# Worktrees

## Ownership And Selection

A worktree belongs to one workspace and remains workspace-isolated across registry, status, event,
HTTP, UDS, and CLI reads. Resolve it by id, name, or contained path. A ready worktree can host a
session through `compozy session new --worktree <ref>`; create and bind one atomically with
`--new-worktree[=name]`. These selectors are mutually exclusive with `--cwd`.

ACP client file operations use the session `cwd` and the workspace's registered additional
directories. Under `approve-all`, native Antigravity can request read and edit approval outside
those roots for its own file tools. CompozyOS agent terminals require a working directory inside
the bound checkout.

A governed child gets the same binding: `compozy spawn --worktree <ref>` or
`--new-worktree[=name] [--base <ref>] [--branch <name>]`, native `compozy__session_spawn`
`worktree`/`new_worktree`, and HTTP/UDS `POST /api/agent/spawn` with the same fields. The child
starts with the worktree as its working directory and provider sandbox root. With a `workspace`
that names another registered workspace, the cross-workspace spawn is authorized first and the
worktree is resolved or created in that workspace. A worktree created for
a refused spawn is removed again. The spawn result reports the worktree's `id`, `branch`, `path`,
and `base_sha`; read live Git facts (commits ahead, dirty files, PR) with
`compozy worktree status <ref> --refresh --forge -o json` or `compozy__worktree_inspect`.

Worktree catalog reads are the profile-model exception: `compozy worktree list` always lists the
workspace catalog across profiles, does not accept `--profile` or `--all-profiles`, and labels every
row with its owning profile in human and structured output. Use that owner when choosing a worktree;
mutations still resolve one active profile and cannot change a worktree owned by another profile.

Use structured output for reads and mutations:

    compozy worktree list --refresh -o json
    compozy worktree create feature-auth --base main -o json
    compozy worktree adopt /absolute/path/to/worktree -o json
    compozy worktree inspect feature-auth -o json
    compozy worktree status feature-auth --refresh --forge -o json

`compozy__worktree_list` returns the newest worktree first. In a workspace with many worktrees, pass
`state` (for example `"ready"`) and `limit`; `total` counts all matches. Use `refresh` only when you
need live Git status. A checkout that does not answer in 10 seconds has null `dirty`, `ahead` and
`behind` in its row; inspect that worktree to read the cause.

Without `--base`, a new branch starts from the default branch of the remote. The base is the remote
branch, such as `origin/main`, when the local branch has no commits of its own or is absent. The base is
the local branch when it has commits that the remote does not have. CompozyOS does not contact the remote
and does not move the local branch. Run `git fetch` first when the work needs the newest commits.

Adopting the same path again is idempotent. If a registered path is `missing`, adoption revalidates
its Git identity and restores the existing record to `ready`; a different repository remains refused.

Git leaves submodule folders empty in a new worktree, and CompozyOS does not fill them. `inspect`, `list`,
`compozy__worktree_inspect` and `compozy__worktree_list` return `empty_submodules`: the folders that have
files in the project folder and none in the worktree. When a build needs them, run
`git submodule update --init --recursive` in the worktree. Git then refuses a removal without force, also
when the submodules have no changes. Push the work in each submodule before a forced removal deletes it.
For a clean registered checkout, `worktree_submodules_require_confirmation` asks for separate approval.
A stopped session that still uses the checkout blocks confirmation with `worktree_session_bound` until you archive or move it.
Stop all writes to the checkout and its submodules. Git can delete files and submodule commits written after inspection.
Get explicit approval for that risk before you select **Force remove** or send `confirm_submodules=true` on the DELETE request.
Omit `force` and `delete_branch`. The pre-removal hook receives `force: true` and can deny removal.
CompozyOS checks populated submodules recursively. It also checks repositories the linked worktree retains after submodule deinitialization.
Changes or commits outside remote-tracking branches block confirmation.
Ignored files in the worktree or any submodule also block confirmation. Use `git status --ignored` in each checkout.
Move these files outside the worktree with the owner's approval.
Preserve that work before you retry.

Creation is asynchronous. Follow the catalog/per-worktree streams or inspect the record while it is
`pending`; success reaches `ready`. A failed accepted creation rolls back in order — the linked
checkout and its Git admin entry first, then the branch,
only when that creation minted it and the checkout is gone — and the record stays `failed` with
`pending_phase` naming the failed phase and `create_error` its redacted cause (`inspect`/`list`).
It emits `worktree.creation_failed` plus a WARN log, or an ERROR log when rollback is incomplete
(the cause then says `rollback incomplete` and leftover Git state is kept for inspection). A failed
record keeps its name until `compozy worktree dismiss <ref>`; binding a session to it returns
`worktree_not_ready` with the cause. Only `cancel` with a complete rollback deletes the pending row.
The next boot retries an incomplete rollback. A registered checkout must still hold the Git
initialization lock and pass the safety checks. If Git lost its registration, the checkout must
keep its original Git pointer and contain only files that match the recorded commit. CompozyOS moves
a verified directory to a sibling named `.compozy-interrupted-*`. The log gives its location.
Inspect the preserved files before you remove that directory. CompozyOS removes a branch it created
only if the branch still points to the recorded commit and no checkout holds it.

If the error names a partial checkout, inspect the directory and move it aside to preserve its
files. Retry cleanup on the next boot. On success, `create_error` keeps the original failure.
Boot reconciliation settles an interrupted record the same way. `git worktree add` runs under
`worktrees.checkout_timeout` (default `15m`); raise it for very large repositories. A setup-command
failure instead leaves a usable `ready` record with `setup_state=failed`.
`compozy worktree cancel <ref>` applies only while creation is pending.

Retry with the same child ID and base. `caller_head` retains the first commit across branch changes.
Keep the original mode even for identical SHAs. Before the first session receipt, a different ref returns `worktree_name_taken`.
Without a recorded mode, match the stored ref or sampled SHA exactly.

Recovery verifies identity, branch, commit and files. It reuses a clean completed checkout with `setup_state=failed` after interrupted setup.
Changes, untracked or ignored files, or unreadable status or metadata keep the child `pending` across restarts and retries.
Recovery and discard preserve its ID, path, branch and lock.
With `locked initializing`, a file can appear both deleted and untracked.
Do not unlock or force removal.

1. Compare `compozy worktree inspect <id> --workspace . -o json` with `git worktree list --porcelain`.
2. In the child, use `git --no-optional-locks status --porcelain=v2 --branch --untracked-files=all --ignored=matching --ignore-submodules=none`.
3. Back up the checkout and Git metadata separately. Ask the owner to reconcile the index and files with `created_head`.
4. Retry only if Git confirms the original branch, commit and lock without changes or warnings.

After restart, cancellation uses the same checks. Only successful cancellation of a clean checkout releases its ID.

Every worktree that CompozyOS creates can share the disk blocks of unchanged files with an existing
checkout of the repository. This includes the CLI, Web, native tools, sessions, forks, runs, isolated
subagents, child sessions and moved sessions. Adoption writes no files. Both checkouts must be on one volume.
Sharing works on macOS with APFS, and on Linux with btrfs or XFS with reflink (not measured on Linux).
Paths, content and modes equal a plain Git checkout. Sharing never brings uncommitted changes,
untracked files or ignored files from the other checkout. After the checkout, `copy_list` can still copy
ignored files from the workspace root, except in child checkouts that an extension creates. Each worktree
keeps its files when the other checkout is removed.

CompozyOS selects the checkout with the fewest changed files among at most 8 commits with the nearest
dates. The search has a limit of 5 seconds. A child with base `caller_head`, such as an `own` Swarm member,
uses the caller's checkout without a search. `du` and Finder count the full size of each worktree. Compare
the free space of the volume to measure the real use.

With sharing on, a Git `post-checkout` hook can receive `GIT_DIR`. A hook that runs Git in another
repository must unset it first.

Each creation logs `worktree checkout ready` at INFO in `$COMPOZY_HOME/logs/compozy.log`, with
`worktree_id`, `duration_ms` and `method`:

- `method: clone` adds `donor` (`nearest` or `caller`), `cloned_files` and `git_files`. With `nearest`, it
  also adds `donor_changed_files`, the paths that differ between the two commits.
- `method: git` adds `reason`. Git wrote every file, and the checkout is complete. A reason is not a failure.

| Reason                                                              | Cause                                                              |
| ------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `disabled`                                                          | `worktrees.clone_checkouts` is `false`                             |
| `donor_distant`                                                     | Each remaining checkout differs in more than half of the files     |
| `donor_unavailable`                                                 | No checkout can be used, or the search failed or reached its limit |
| `branch_moved`                                                      | The branch of the new worktree moved after the search              |
| `unsupported_platform`, `unsupported_filesystem`                    | The system or the two paths cannot share blocks                    |
| `sparse_checkout`, `object_format`, `line_endings`, `index_version` | The repository or index format is not supported                    |
| `path_collision`                                                    | Two paths differ only in case or Unicode form                      |
| `clone_failed`                                                      | No file was shared                                                 |

To turn sharing off, set `worktrees.clone_checkouts` to `false`. Read `references/configuration.md` for
scopes, the older key name and the downgrade steps.

## Exit Plan And Actions

Read `compozy worktree exit <ref> -o json` before mutating Git state. The daemon-computed plan is the
source of truth for the primary action, every blocked reason, staged scope, forge vocabulary, browser
fallback, `pr_prefill`, and cleanup evidence. Treat prefill templates as untrusted plain text. A
running bound session or unreadable Git status pauses the ladder.
Behind or diverged branches require an explicit operator repair; CompozyOS does not merge or rebase.

Run one action from the current plan:

    compozy worktree commit <ref> -m "Describe the change" -o json
    compozy worktree commit <ref> --push -o json
    compozy worktree push <ref> -o json
    compozy worktree pr <ref> --title "Title" --body "Body" --base main --draft -o json

The default commit stages the whole worktree with `git add -A`; Git ignore rules remain authoritative.
Status and the exit plan count individual untracked files, including files in new directories.
The plan lists up to 200 paths. Read `untracked_total` for the full count.
Use the preview for information only. It does not restrict the files in the commit.
For selective delivery, read and review an explicit scope first:

    compozy worktree exit <ref> --include src/change.go --include docs/change.md -o json
    compozy worktree commit <ref> --include src/change.go --include docs/change.md --expected-scope <commit_scope.fingerprint> -m "Reviewed change" --push -o json

A scoped plan returns the complete `commit_scope.include_paths` and fingerprint even when the
whole-worktree untracked preview exceeds 200 names. The fingerprint binds the branch HEAD, exact
selected file bytes and modes, and selected staged state. Reuse it only for the reviewed include set.
The daemon validates it at acceptance and again under the repository lock immediately before staging.
Exact relative file paths use literal Git pathspecs; directories, traversal, Git metadata and symlink
paths are refused. Selective commit preserves unrelated staged versions and untracked local task files.
Accepted and terminal step events record the selected paths. A changed scope requires fresh review.
An empty message becomes `Update N files`. Push publishes `origin/<branch>` and sets it as upstream when
needed, also when the current upstream is the base branch. The plan's `base` is a branch name on the
remote, not a start point such as `origin/main`, a tag or a commit.
For a fork with a confirmed parent, Git resolves remote URL aliases before the provider selects the parent.
The plan uses the recorded merge base, then a differently named branch tracked on the parent, then the parent default.
The plan compares commits and reads the template at the same parent commit.
If the comparison is unavailable, fetch the selected parent branch and request the plan again.
Push targets `origin` and preserves parent tracking. Use the registered worktree branch for each exit action.
If HEAD changes during a push, inspect the remote branch before another attempt.

PR creation uses the serving `forge.provider` extension and returns an existing open PR instead of
duplicating it. Without a serving credentialed provider, the plan can still expose a browser compare
URL but does not claim that CompozyOS can create the PR.

Each action returns a durable `op_id` and continues after the request disconnects. Follow
`GET /api/workspaces/{workspace_id}/worktrees/{worktree_id}/stream` for replayable step events,
including bounded redacted `worktree.exit_hook_output` chunks during commit and push. Each Git command
of a commit or push has 15 minutes, so do not repeat an action whose hooks still run. Other changes to
worktrees of the same repository wait during that time.
Cancel only the intended running operation with `compozy worktree exit-cancel <ref> --op <op_id>`; a stale or
finished id is a no-op and cannot cancel a later action.

HTTP and UDS expose the same exit contract at `GET .../exit`, `POST .../exit/actions`, and
`POST .../exit/cancel`. `POST .../exit/prepare` resolves forge capabilities with an eight-second
request deadline and returns the same exit-plan payload without mutating Git. The Web PR action
uses this explicit preparation before choosing native creation or browser fallback, including after
a daemon restart. Ordinary `GET .../exit` reads remain provider-free. Repeat `include` query parameters on `GET .../exit` for a scoped plan. Action input is
`{action, message?, title?, body?, draft?, base?, include_paths?, expected_scope?, delivery_id?, expected_head?}`
and accepted execution returns `{op_id}`. For `action: "deliver"`, `delivery_id`, `expected_head`,
`message`, `base`, a nonempty `include_paths`, and `expected_scope` are required; the validated
native session owns caller identity.

## Cleanup

Inspect the exit plan's cleanup evidence before removal. Local evidence proves whether commits exist
elsewhere; fresh forge state can prove a PR merged. `cleanup.blocker` gives the number of commits that
are not pushed yet. A remote branch with the same name does not make them safe. New files that Git does
not track block removal, also when `status.showUntrackedFiles` hides them from `git status`.
Removal preserves operator-owned branches and Git history. The narrow exception is an unchanged runtime-owned per-run branch: CompozyOS compare-deletes
it only while it still points at the recorded creation commit and emits `worktree.branch_reclaimed`.
Removal excludes commits whose patches are already present in the comparison base, local default branch, or a local
remote-tracking ref, including cherry-picked or rebased landings with different commit IDs.
No upstream or PR is required for that evidence. Unique commits still require explicit force;
remote evidence reflects locally available refs, so fetch first if a recent landing is not visible.
When dirty or unpushed work remains, the first remove call returns a machine-readable refusal; use
`compozy worktree remove <ref> --force` only after reviewing it. Use `compozy worktree dismiss <ref>`
to clear a retained tombstone after external deletion or an unrecoverable missing path. `worktree remove` also accepts a
`missing` record when its saved path is still absent and every bound session is archived. This
metadata-only path runs no Git commands, hooks, or filesystem deletion; `--force` cannot override
a reappeared path or a non-archived session. Historical attribution is retained as a dismissed record. Every
worktree verb that takes `<ref>` accepts an ID or name. Dismissal keeps history addressable by the old
ID while releasing the name for a new worktree; every non-dismissed row continues to reserve its name.
Structured mutation receipts return the canonical ID after resolving a name. Because removal keeps
the branch, recreate a released name with `--existing-branch <branch>` to retain that history, or
choose `--branch <new-branch>` for a distinct branch.

Local branch deletion is an explicit opt-in: `compozy worktree remove <ref> --delete-branch` or, for a
missing record, `compozy worktree dismiss <ref> --delete-branch` (HTTP/UDS `delete_branch=true`;
native `compozy__worktree_remove` input `delete_branch`). It runs only after the checkout removal or
dismissal succeeds and uses Git's merged-only delete; `--force` also deletes unmerged commits. The
root checkout's HEAD branch and the default branch of the remote (`main` without a remote) are always kept.
If a remote exists but its default branch is unknown, deletion is refused with `delete_failed`.
Run `git remote set-head <remote> --auto`, then repeat the command. The
receipt's `branch` object reports `deleted: true` or a kept `reason` (`root_checkout_branch`,
`default_branch`, `not_fully_merged`, `checked_out_elsewhere`, `checkout_present`,
`registration_present`, `branch_absent`, `no_branch`, `delete_failed`) — a kept branch is not a
failed cleanup. Re-running the same command on the removed or dismissed record retries only the
branch step. Dismissal with the opt-in releases Git's stale registration only when the path,
branch and saved Git administrative identity match the record;
it never prunes other worktrees. Without the opt-in, callers keep the established `204` behavior.

A configured but deleted upstream is readable: `has_upstream=true` with unknown `ahead`/`behind`.
Refresh with `compozy worktree status <ref> --refresh --forge -o json` before cleanup. Fresh merged
forge evidence matching the current HEAD permits removal after squash merge and remote branch
deletion without `--force`. Missing, expired, or mismatched evidence does not excuse unpushed work;
dirty files and active sessions still block removal. The exit plan describes an unavailable upstream
instead of claiming that no push is pending. Removal checks evidence again after pre-remove hooks.

A discovered (not adopted) linked worktree can be removed without adopting it. Pass the path exactly
as `compozy worktree list -o json` reports it in `discovered[].path`, because Git matches stale
entries by that spelling (on macOS, `/private/tmp/...` is not `/tmp/...`):

    compozy worktree remove --path /private/tmp/detached-a217e52e -o json

HTTP/UDS use `POST /api/workspaces/{workspace_id}/worktrees/discovered/remove` with
`{path, force?, expect_stale?}`; native `compozy__worktree_remove` takes `path` instead of `ref`. A stale (prunable) entry
only loses its Git metadata. `expect_stale: true` freezes a stale-only confirmation: if the checkout is present
again, the request is refused with `worktree_discovered_changed` and nothing is removed. A live checkout gets the same identity checks
as adoption and the same `worktree_dirty_requires_force` / `worktree_unpushed_requires_force`
refusal with a risk inventory. A detached HEAD counts commits that no branch, tag or remote keeps.
Retry with `--force` after review. Discovered removal never deletes a branch, so `--path` cannot be
combined with a ref or `--delete-branch`. A path that a live record owns, in this or any other
workspace on the same repository, is refused with `worktree_registered`: remove that record by its ref. The `worktree.pre_remove` gate runs with
`discovered: true`, an empty `worktree_id`, no `origin` and the `profile_id` of the profile that requested the removal.

An orphaned checkout is a folder that still exists while its `.git` link is gone and Git still
registers it (`prunable`), usually left by an interrupted removal. Git refuses to remove it even with
force, so CompozyOS answers `409 worktree_checkout_orphaned` on both the record and the `--path` route,
with an `error` sentence and a risk inventory: `risk.leftover_files` counts every leftover file (Git
cannot tell which changed) and `risk.unpushed_commits` counts commits only a detached HEAD still
holds. Nothing is removed. Retry with `--force` after review: CompozyOS deletes the leftover folder,
then clears only that entry from Git's list; the branch is kept unless `--delete-branch` applies its
usual rules. A daemon restart during a removal leaves such a record `ready` for this decision instead
of failing startup.

In Web bulk removal, **Retry failed** remains non-force. A dirty/unpushed/orphaned refusal with a risk
inventory offers **Force remove…**, which opens a second confirmation listing only eligible
worktrees and their changed files and unique commits. Confirming retries only those targets with
force. With **Also delete local branches** selected, this also authorizes deletion of their unmerged
branches; the root and default branches remain protected. Other refusals cannot be forced. Discovered rows offer **Delete worktree…** (stale rows: **Remove
stale entry…**) and join **Select worktrees…**. They are removed by Git path and keep their branch.

## Batch Removal And Preview

Use `compozy worktree remove <ref> [<ref>...] --dry-run -o json` to inspect up to 100 targets.
Native `compozy__worktree_remove` accepts `targets: [{"ref":"name-or-id"},{"path":"listed-path"}]`
and optional `dry_run`, `force`, `delete_branch`. Each target requires exactly one selector;
`expect_stale` is path-only, and path targets cannot be combined with `delete_branch`.
Singular native `ref` or `path` also accepts `dry_run: true`.
HTTP/UDS expose the same request as `POST /api/workspaces/{workspace_id}/worktrees/remove`.

Preview returns `{dry_run: true, results: [...]}` with per-item `ready`, `refused` or `failed`,
current `risk` when available, and deterministic `code`/`error` on refusal or failure. It does not
run hooks or teardown, write status or change checkout/registry state. Actual removal rechecks
safety; the preview is not an authorization token. Non-dry batches return `removed`, `refused`
or `failed` in input order and continue after each failure. Inspect every result, including branch
outcomes. CLI non-dry batches fail if any item fails. Existing singular calls without `dry_run`
keep their request and response shapes.

Registered checkout removal stages bytes under `<worktrees-root>/.compozy-trash/<id>` after safety,
hooks and teardown, then clears Git metadata and finishes the row before background deletion.
One daemon worker paces deletion, yields during CPU pressure and sweeps leftovers on boot.
A failed rename falls back to synchronous deletion. Do not treat staged files as active worktrees.
A failed fenced read rolls the original row back; repeat removal by ID to reconcile an abandoned
`removing` row without restarting the daemon. An active removal keeps its exclusive usage lock.
The collector rediscovers workspace/profile roots on startup and only sweeps `.compozy-trash`
directories bearing its ownership marker. Unmarked directories and system Trash stay untouched.
Checkouts with submodule metadata use synchronous Git removal to retain its safety checks.
The CLI gives batches one ordinary request budget per target; caller cancellation still applies.
Before clearing registration, non-force removal rechecks the staged checkout and restores it on
new changes. Adoption rejects trash paths, and collection preserves live registered checkouts.

If restoring a refused staged checkout fails, its record stays `removing` and collection keeps
its bytes. Retry removal after freeing the original path: recovery verifies the saved Git pointer,
restores the checkout and repeats safety checks before permitting any discard. Relative Git
pointers and orphaned checkouts use synchronous removal. After the staged safety check succeeds,
CompozyOS saves durable removal approval before clearing Git registration. If that cleanup finishes
before an interrupted state write, recovery uses the approval to finish the removal record without
restoring a checkout with missing Git metadata. An external Git prune without that approval keeps
the record `removing` and preserves staged bytes for recovery. Managed roots reached through
parent-directory symlinks use their resolved location consistently for staging, recovery and cleanup;
the trash directory itself must still pass the ownership and symlink checks. Literal percent signs,
escape-like sequences and Unicode in configured directory names are preserved.

## Configuration And Errors

`[worktrees]` controls new managed placement, per-run branch namespace, bootstrap copy/setup, and
discovery freshness. Defaults are empty `root` (resolved under `$COMPOZY_HOME/worktrees`), `run/`,
empty `copy_list`, `setup_command` and `teardown_command`, `10m` setup and teardown timeouts,
`30s` discovery TTL and `clone_checkouts = true`. All apply live to
later operations; existing paths and accepted decisions do not move. Read
`references/configuration.md` in full before changing them. Loop and orchestration policies remain in
`references/loops.md` and `references/tasks-and-orchestration.md`.

Branch on the deterministic API/CLI code before free-form text. The worktree vocabulary is:
`worktree_git_unavailable`, `worktree_git_version_unsupported`, `workspace_not_git_backed`,
`worktree_name_taken`, `worktree_path_exists`, `branch_held_by_worktree`,
`branch_checked_out_at_root`, `base_ref_not_found`, `repo_has_no_commits`, `worktree_not_found`,
`worktree_not_ready`, `worktree_pending`, `worktree_missing`, `worktree_ref_invalid`,
`adoption_main_checkout`, `adoption_foreign_repository`, `adoption_unreadable`,
`worktree_registered`, `worktree_discovered_changed`, `worktree_operation_in_progress`, `worktree_session_active`, `worktree_status_unreadable`,
`worktree_dirty_requires_force`, `worktree_unpushed_requires_force`,
`worktree_safety_check_failed`, `worktree_removal_failed`, `worktree_checkout_orphaned`,
`per_run_materialization_failed`,
`worktree_config_invalid`, `worktree_denied_by_hook`, `worktree_not_pending`, `forge_unavailable`,
`forge_error`, and `worktree_exit_action_invalid`.

### Managed delivery handoff

A bound managed session first reviews a scoped exit plan, then submits that exact scope:

    compozy worktree exit <ref> --include src/change.go --include docs/change.md -o json
    compozy worktree deliver <ref> --delivery-id <stable-intent-id> --expected-head <reviewed-sha> --include src/change.go --include docs/change.md --expected-scope <commit_scope.fingerprint> -m <message> --title <title> --body <body> --base <branch>

Both the repeatable `--include` paths and the scoped plan's `--expected-scope` fingerprint are
required for managed delivery. Whole-worktree `commit` remains a separate action. The local UDS
validates `COMPOZY_SESSION_ID` and `COMPOZY_AGENT`; a request body cannot select another caller.
This action always creates or reuses a draft PR through the native forge provider.

The command returns an operation ID after durably admitting the delivery intent. CompozyOS then stops that exact bound caller and completes delivery autonomously. A session admission fence prevents new or resumed sessions on that checkout; another active bound session refuses the handoff. Unrelated sessions remain running. Repository and worktree usage locks serialize the Git effects. Selected delivery preserves unrelated working files and staged entries; the actual commit tree must match the authorized candidate before any push.

Use a stable delivery ID when retrying an identical intent. The daemon retains its journal under the configured worktrees root and reconciles worktree path, branch, base SHA, remote destination, original HEAD, expected commit tree and exact draft PR before repeating effects after restart or an ambiguous provider response. Reusing an ID for another intent is refused. Managed delivery requires a single identical fetch/push destination and publishes one explicit branch refspec. A changed identity or competing session fails explicitly instead of broadening the authorization.

The selected index is checked again before staging. Recovery accepts only the original reviewed
scope or the recorded proof of the daemon's own authorized staging. A safety refusal is terminal
and requires a new reviewed intent; it cannot repeatedly stop a resumed caller after restart.
A push that the remote or the pre-push hook declines is a safety refusal too. A lost connection or a
time limit is not. The operation fails, but the journal keeps the intent and the commit. Submit the
same delivery ID again, or start the daemon again, and the delivery continues with the push.
Unreadable journals remain available for diagnosis while unmatched interrupted operation receipts
settle as explicit failures without session, Git, or forge effects.

Pull request commands accept an origin with an SSH host alias of `github.com`, for example
`git@github.com-work:org/repo.git`, and the port 443 host `ssh.github.com`. Do not change the remote
to the plain host, because the alias selects the SSH key for the push.

## Isolated subagents

Use `compozy__subagent_delegate` with `isolation: "worktree"` when a child should change code on
its own branch. The branch is `<run_branch_namespace><title-slug>-<8 hex>` (the suffix comes from
the subagent ID). `base_ref` accepts a commit-ish. When it is omitted or blank, a linked prior
subagent's worktree branch is the base. The prior subagent must belong to the same parent session
and workspace. The base defaults to the caller checkout's HEAD for a fresh delegation or a linked
prior subagent that used shared isolation. Commit intended starting changes first.
A shared child of an isolated subagent inherits that checkout; another isolated child starts from
its HEAD. The workspace and permission boundaries remain those of the parent.

The child commits on that branch and can run `compozy worktree deliver` to open a pull request.
`compozy session subagents show <id>` and the status tool expose its branch, immutable base SHA,
commits ahead, dirty-file count and PR facts, captured when it settles. These are snapshots, not
live status; use `compozy worktree status --refresh --forge` for a fresh read.

Completion, cancellation, stop cascades and archive retain admitted worktrees. Remove them through
the existing worktree commands and their safety refusals. Before admission, cleanup stops and joins
any child first; dirty files or commits preserve the checkout with `worktree_retained`. Failed
cleanup remains anchored and is retried at the next daemon boot.

Settlement fields, including `pull_request_status`, are omitted while the child is running.
A settled `unknown` PR status means the forge lookup was unavailable or failed; it does not mean
that no PR exists.

### Display observations and delivery evidence

Worktree and session displays share canonical PR observations keyed by workspace, normalized origin
repository and branch. Changing origin never reuses facts from the old repository. The cache favors
an open PR from that same repository, then the most recently updated terminal PR. Display observations
expire after 60 seconds for open/no PR results and 10 minutes for terminal PRs. Provider errors retain
facts, delay automatic retries and expose lookup state. These cached facts never authorize delivery
or removal: exact delivery queries and current-HEAD cleanup checks obtain action-local evidence.
Completed actions request a separate canonical display refresh.

## Teardown on removal

Set `worktrees.teardown_command` to clean up resources started by setup, for example
`docker compose down`. The default is empty (disabled); `teardown_timeout` defaults to `10m`
and must be positive. Both keys merge independently across user, profile, workspace and
workspace-profile layers. Removal resolves these settings for the worktree owner profile.
An explicit empty command disables an inherited command.

Teardown runs in the managed checkout after removal safety checks and `worktree.pre_remove`
approval, before Git removes the directory. Hook denial skips teardown, including forced removal.
It uses the same shell and allowlisted environment as setup: `PATH`, `HOME`, `LANG`, `TMPDIR`,
`LC_*`, `SHELL`, `COMPOZY_WORKSPACE_ROOT`, `COMPOZY_WORKTREE_PATH`, `COMPOZY_WORKTREE_ID`, and
`COMPOZY_WORKTREE_BRANCH`. Load any project-specific environment from the checkout explicitly.

Each stdout/stderr stream is captured up to 16 KiB and redacted as a whole, including multiline
secrets. When the command finishes, the worktree event stream publishes the captured output as
`worktree.teardown_output` with `stream` and `chunk`. A launch failure, nonzero exit or timeout emits `worktree.teardown_failed`
with a bounded diagnostic and continues removal. A timeout terminates the command's process group.
Removal rechecks checkout identity and unpushed-work risks after teardown; commands should be safe to retry.
These events do not change the recorded setup result.

Dismiss remains metadata-only and never runs teardown, even if a checkout reappears. Missing paths,
already removed records and discovered, unregistered worktrees also skip teardown. Adopted records
use the configured teardown when removed. Unset teardown preserves existing removal behavior.

## Change an existing session's worktree

Use `compozy__session_worktree_bind` with `session_id`, `worktree`, and optional
`expected_worktree_id`, or `compozy__session_worktree_unbind` with the session and optional expected
binding. These sessions-toolset mutations preserve the session ID, transcript, window, and list
row. They do not fork. The target must be ready in the same workspace/profile. Bind and unbind
set the execution directory to the destination root; files remain in their original checkout.

Only idle ordinary project user sessions are eligible. Busy sessions (including self-calls during
a turn), pending input, Loop/subagent ownership, archived sessions, and User scope
are refused. `session_busy` is immediate; no deferred change is queued. A stale expected binding
returns `session_worktree_conflict`. An explicit empty expected ID means workspace root.

The daemon holds old/target checkout usage against removal and delivery, verifies the old provider
process exit, and persists a recoverable binding transition. The next turn uses the new cwd and
permission root with native resume or bounded transcript replay, plus one daemon directory-change
note. Explicitly unbind to recover from an unavailable checkout; missing worktrees do not silently
fall back. A restart completes an accepted durable transition. No database shape migration is needed.

CLI: `compozy session worktree bind <session> <worktree-ref>` and
`compozy session worktree unbind <session>`, both with optional `--expected-worktree`.
HTTP/UDS: `PUT /api/workspaces/{ws}/sessions/{id}/worktree` accepts
`{"worktree":"feature-auth","expected_worktree_id":""}`; `DELETE` accepts optional
`?expected_worktree_id=`. Both return 200 with the same `SessionResponse`; app-token access is denied.

Web offers Use worktree…, Change worktree…, and Use project root in the environment control.
The existing `session_catalog_changed` upsert carries optional `execution_location_changed: true`
after a binding transition. File-picker clients must invalidate their session-scoped results even
if independent detail polling already observed the new binding; ordinary upserts do not imply a cwd change.

New worktree… composes materialization before explicit binding. Branch/PR/board/status/delivery
projections update without navigation. `/worktree`, `/worktree-fork`, and conversation forks retain
their existing new-session behavior. Confirm `worktree_id` through
`GET /api/workspaces/{ws}/sessions/{id}` or `compozy session list --workspace <ws> --worktree <ref> -o json`.

## Review a worktree's changes

A session bound to a worktree reads its changes from that checkout, never from the provider's
resumed CWD. Call `compozy__session_changes` with the session's `session_id` (or run
`compozy session changes <session-id>`): `scope: "branch"` compares the worktree against its merge
base with the worktree's recorded base ref unless `base` names another ref, and
`scope: "uncommitted"` shows only edits since HEAD. A removed or unavailable worktree returns
`root_unavailable`; it does not fall back to the project root. To review a worktree with no
session, the Web Files app's root picker and the HTTP/UDS file routes accept the workspace form with
`worktree_id`. The Web session Review panel's Changes tab and the PR chip's Review changes action
read the same data. See `references/native-tools-sessions.md#session-changes` for inputs, caps, and error
codes.
