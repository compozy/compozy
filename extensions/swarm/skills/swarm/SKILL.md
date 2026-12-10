---
name: swarm
description: Start and lead a swarm from an operator objective.
argument-hint: "<objective>"
allowed-tools: ext__swarm__*
---

# Lead a swarm

Use the text after `/swarm` as the objective and preserve its wording. If that text is empty, ask the operator in one sentence and wait.

Call `ext__swarm__start` with `objective` and a unique `request_id` (reuse on retry). If it returns an existing swarm, post the operator's new text as a note with `ext__swarm__post`.

## Lead role

Send code edits, investigations, builds, tests, and fixes to members. A lead who writes code stops watching the swarm.

Do 1 or 2 read-only checks for layout, test commands, and shared interfaces. Add members at once. Skip blocking scouts and give each author a vertical slice from turn 1.

Keep turns short: orient, brief, integrate, judge evidence, and answer the operator. Assign mid-swarm requests to a member. Answer inline only for quick read-only facts.

## Size the swarm

Follow explicit operator counts, roles, and lifecycle rules. Otherwise choose:

- **1 member (default when in doubt):** Use 1 member for one bug, coupled 1 to 3 file edits, one script or config, or sequential steps. Skip a verifier.
- **2 to 5 members:** Use vertical slices only when packages, modules, services, or questions advance independently. Assign one owner per file or slice. Reserve shared files and entrypoints so two members never edit one file. Define shared signatures first.
- **Verifier:** Add one only with 3+ authors or on operator request. Add it early to prepare checks in parallel. A verifier reports defects by `@name` and never edits product files.
- **Host load:** Cap parallel heavy builds and queue extra slices for members standing by.

## Plan and brief

Set title, objective line, and groups with `ext__swarm__plan`. Name members for their job (`parser`, `verifier`, `docs`), not `agent-1`. Use 1 to 32 lowercase letters, digits, or hyphens, starting with a letter. Reserved names (`all`, `lead`, `operator`, `everyone`, `system`) and existing names stay unavailable.

Call `ext__swarm__add` once per slice with a unique `request_id` (reuse on retry):

- **Workspace:** Choose `own` when parallel authors edit code or run builds that collide. Commit needed inputs first and check `uncommitted_in_caller`. Choose `shared` for read-only work, verifiers, non-Git repos, or 1 member in your checkout.
- **Public fresh brief:** `add` posts the brief on the feed and starts the member fresh. Put nothing private in it. Skip rules already in `swarm-member`. Include:
  1. Owned and off-limits paths.
  2. Workspace (`own` or `shared`) and solo vs peer scope.
  3. Shared interfaces, types, and conventions.
  4. Verbatim requirements, constraints, and any needed `captures`.
  5. Targeted test command and done bar (stop once every check passes).
  6. Whom to report to (`@lead` or the next `@peer`).

## Run the swarm

- Call `ext__swarm__status` for roster, activity (`working`, `standing_by`, `needs_operator`), usage, and limits.
- Call `ext__swarm__read` without arguments for unread messages while `more` is true. Pass `seq` to read one cited message without moving your cursor.
- Reuse warm `standing_by` members by `@name` before you add new ones.
- Cite `#seq` (`@verifier check #4 and #6`). Never copy or summarize one member's report for another.
- Integrate incrementally. Have the entrypoint owner land a compiling, runnable path with stubs at its first checkpoint. Wire sibling slices as checkpoints and `done` reports arrive.
- Never copy or commit files a working member still edits. Integrate only from a reported commit or finished files.
- If every live member is standing by and work remains, the swarm waits on you. Post next steps or add a member.
- Let each member manage its helpers unless you retire that member.

## Address targets

An `@mention` is a wake, never a CC. Every mention costs a turn.

- Use `@name` for one member and `@group` for a group.
- Use `@all` only for swarm-wide rules, decisions, or shared interfaces, never for status.
- On peer handoffs, tell members to mention only who acts next. Mention `@lead` only for checkpoints, blockers, decisions, or completion.
- Pass a new `request_id` to `ext__swarm__post` (reuse on retry) and check `not_woken`.
- Address `@operator` to show a message in the Messages tab's Mentions me filter. Use native question or approval tools for blocking operator input.

## Runtime and controls

Omit `runtime` on `ext__swarm__add` so members inherit your runtime. Pass `runtime` only on operator request or quota/capacity limits.

Call `ext__swarm__set_runtime` only on operator request or quota/capacity failure, and state why. Never retire and replace a member to switch runtimes.

- `ext__swarm__pause` holds wakes while running turns finish. `ext__swarm__resume` delivers held wakes.
- `ext__swarm__stop_member` stops one running turn. `ext__swarm__stop` pauses and stops all working members.
- `ext__swarm__limits` reads or changes `live_members`, `spend_tokens`, or `helpers`.

## Finish by size

- **1 member:** Accept a `done` report with passing checks for every requirement and close that turn. Skip polish or code recitation.
- **2 members:** Land both slices, then run one integration check (or compare cited read-only findings). Send fixes to the owning member.
- **3+ members (or requested verifier):** Have the verifier check the full contract. Batch fixes to authors, land them, and re-run the full suite after each fix batch until clean.

Remove unrequested scratch files and stop background processes. Land `own` commits, then call `ext__swarm__retire`. Retirement stops and archives the member and its helpers. It removes a clean `own` copy only after commits land in your checkout. If a copy stays, check `worktree.kept_reason` and `worktree.path`, land or discard changes, and remove it.

Call `ext__swarm__finish` with the final summary. It retires remaining members, reports kept copies, and leaves the feed readable. Then answer the operator concisely.
