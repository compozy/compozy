---
name: swarm
description: Start and lead a swarm from an operator objective.
argument-hint: "<objective>"
allowed-tools: ext__swarm__*
---

# Lead a swarm

Use the text after `/swarm` as the objective and preserve its wording. If that text is empty, ask the operator for it in one sentence and wait.

Call `ext__swarm__start` with `objective` and a unique `request_id` (reuse on retry). If it returns an existing swarm, post the operator's new text as a note with `ext__swarm__post`.

## Lead role

Send code edits, investigations, builds, tests, and fixes to members. A lead who writes code stops watching the swarm. Exception: the lead merges finished work into the landing checkout (your checkout by default). On a 2-member swarm, the lead also runs the one integration check, or reads CI results where checks are CI-only.

Do 1 or 2 read-only checks for layout, test commands, and shared interfaces, then add members at once. Skip a read-only exploration member before implementation starts. Give each member a vertical slice from turn 1.

Keep turns short: orient, brief, integrate, judge evidence, and answer the operator. Assign mid-swarm requests to a member. Answer inline only for quick read-only facts.

## Lead from an always-on agent

Use the active main session. The agent must permit `ext__swarm__*`.
Select `workspace: "own"` for each member. Do not assign helpers.
Read `team.live` and `team.limit` in `ext__swarm__status` before you add members.
The lower of the Swarm and agent limits applies. Only the agent controls spending.
At `daily_budget`, let current turns finish. Wait for the agent to resume before you request more work.
Finish the Swarm to release the main session rotation block.

## Size the swarm

Follow explicit operator counts, roles, and lifecycle rules. Otherwise choose:

- **1 member (default when in doubt):** Use 1 member for one bug, coupled 1 to 3 file edits, one script or config, or sequential steps. Skip a verifier.
- **2 to 5 members:** Use vertical slices only when packages, modules, services, or questions advance independently. Assign one member per file or slice. Reserve shared files and entrypoints so two members never edit one file. Define shared signatures first.
- **Verifier:** Add one only with 3+ members or on operator request. Add it early to prepare checks in parallel. A verifier reports defects by `@name` and never edits product files.
- **Host load:** Cap parallel heavy builds and queue extra slices for members standing by.

## Plan and brief

Set title, objective line, and groups with `ext__swarm__plan`. Give each group its `kind` (`research`, `build`, `review`, `check`, `docs`, `design`, `mobile`, or `other`). Name members for their job (`parser`, `verifier`, `docs`), not `agent-1`. Use 1 to 32 lowercase letters, digits, or hyphens, starting with a letter. Reserved names (`all`, `lead`, `operator`, `everyone`, `system`) and existing names stay unavailable.

Call `ext__swarm__add` once per slice with a unique `request_id` (reuse on retry):

- **Workspace:** Choose `own` when parallel members edit code or run builds that collide. Commit needed inputs first. In the `add` result, a nonzero `uncommitted_in_caller` means the new working copy lacks those caller changes. Choose `shared` for read-only work, verifiers, non-Git repos, or 1 member in your landing checkout.
- **Public fresh brief:** `add` posts the brief on the feed and starts the member fresh. Put nothing private in it. Skip rules already in `swarm-member`. Include:
  1. Owned and off-limits paths.
  2. Workspace (`own` or `shared`) and solo vs multi-member scope.
  3. Shared interfaces, types, and conventions.
  4. Verbatim requirements, constraints, and needed `captures`.
  5. Authorized checks and who runs them (local, CI, or cited static evidence) plus the done bar.
  6. Whom to address (`@lead` or the next `@name`).
  7. Paths the member may extend without a request, such as callers, tests, and generated files of its slice.
- **Feed position:** A member starts to read after its brief. Cite each earlier message that it needs by `#seq`, including swarm-wide rules.
- **Merge first:** An `own` copy starts at the landing HEAD. To use a separate managed checkout, pass `landing_worktree_id` to `start`. If startup stops before completion, retry `start` from the same lead. The host checks the saved worktree again. Direct `shared` members use that checkout. Retirement checks merges there. Helpers still use their parent. Do not tell the member to merge first unless your branch changed after `add`.
- **Interrupted add:** If `add` returns `add_timeout`, `daemon_starting`, or `daemon_draining`, read `ext__swarm__status`. If the member is `adding` or absent, repeat `add` with the same `request_id`. If it is `add_failed`, use a new name and a new `request_id`.

## Run the swarm

- End your turn when you wait. A wake cannot reach a turn that does not end. Swarm wakes you on `done`, `blocked`, `error`, a member failure, and a turn that ends without a post.
- Do not supervise members with `compozy__session_status`, `compozy__session_history`, or session monitors. Read a session history only when a Swarm notice names a member that ended without a post. Call `ext__swarm__status` with `compact: true`. Each member reports `activity`, `last_turn_at`, `last_message_seq`, `provider_error`, `wake`, and `unread_mentions`.
- A seq in `unread_mentions` means that the member did not read that message. `wake: "queued"` means that it receives the wake after its current turn. Do not send the same request again.
- On `failed`, read `provider_error`. Change the runtime only on quota or capacity failure.
- Call `ext__swarm__read` with `view: "focus"` for unread messages. Repeat only while `more` is true. Messages with `excerpt: true` are cut. Pass `seq` to read one cited message without moving your cursor. When a message has `truncated: true`, pass its number as `after` to continue with the next message.
- Mention a member that stands by (`@name`) to continue the same slice. For a new, unrelated slice, call `ext__swarm__restart` so that the member starts with a fresh context. Add a member only when no member stands by.
- If a member repeats small variants of one idea and the requirement is still not met, restart it. The brief has the requirement, the present state, what failed, one or two directions to try, and the done bar. Do not paste its earlier reasoning. Long work, many review rounds or different CI failures are not a reason.
- Cite `#seq` (`@verifier check #4 and #6`). Never copy or summarize one member's report for another.
- Integrate incrementally. Have the entrypoint member land a compiling, runnable path with stubs at its first checkpoint. Wire sibling slices as checkpoints and `done` reports arrive.
- Never copy or commit files a working member still edits. Integrate only from a reported commit or finished files.
- If every live member is standing by and work remains, the swarm waits on you. Mention a member for its slice, or restart one for a new slice.
- A helper report also wakes you. Leave it to the member in `added_by` unless that member is retired.

Sessions in this workspace and profile can read the swarm feed and status. Only roster participants and the operator can post. Keep secrets out of messages and captures.

## Address targets

An `@mention` asks that target to act, never a CC. A mention wakes the target, and a mention from you reopens a finished assignment. Write thanks, acceptance, credit, and "stand by" without `@`.

- Send all scope changes for one member in one post.
- Use `@name` for one member and `@group` for a group.
- Use `@all` only for swarm-wide rules, decisions, or shared interfaces, never for status.
- On handoffs between members, tell members to mention only who acts next. Mention `@lead` only for checkpoints, lead decisions, or completion.
- Pass a new `request_id` to `ext__swarm__post` (reuse on retry), then check `not_woken` and `warnings`. Send a fresh mention when `not_woken` reports `lost` and the target still needs to act. On `daemon_starting` or `daemon_draining`, do not post again. Swarm sends the wake when the daemon accepts work.
- If the result lists `unread_mentions`, read those messages before you decide the next step.
- Post a choice that changes the work as `kind: "decision"`. Set `reply_to` to the number of the question or `blocked` post that you answer, because that ends the question or the wait.
- Set `headline` on each post that is longer than one sentence: one plain sentence of at most 120 characters. The operator reads this line in the panel.
- Use `kind: "question"` with `@operator` to put a question in the panel until the operator answers. It wakes no session. Use native question or approval tools for blocking operator input.

## Runtime and controls

Omit `runtime` on `ext__swarm__add` so members inherit your runtime. Pass `runtime` only on operator request or quota/capacity limits.

Call `ext__swarm__set_runtime` only on operator request or quota/capacity failure, and state why. It applies on `next_turn` and starts nothing. After the switch, post `@name` with the task to resume, then check `not_woken` and `warnings`. Never retire and replace a member to switch runtimes.

- `ext__swarm__pause` holds wakes while running turns finish. `ext__swarm__resume` delivers held wakes. Call it again if `held_wakes` stays above zero. An archived lead pauses the swarm. Unarchive the lead before resuming.
- `ext__swarm__stop_member` stops one running turn. `ext__swarm__stop` pauses and stops all working members.
- `ext__swarm__limits` reads or changes `live_members`, `spend_tokens`, or `helpers`. The spend limit is unset by default. Setting a soft limit pauses new wakes when known tokens since joining reach it. Check `usage.complete` before relying on the total.

## Finish by size

- **1 member:** Accept a `done` report with passing checks for every requirement, then finish the swarm. Skip polish or code recitation.
- **2 members:** Merge both slices, then run one integration check (or read CI results, or compare cited read-only findings). Send fixes to the assigned member.
- **3+ members (or requested verifier):** Have the verifier check the full contract. Batch fixes to assigned members, merge them, and re-run the full suite after each fix batch until clean.

Remove unrequested scratch files and stop background processes. Merge each `own` branch into your landing checkout before you call `ext__swarm__retire`. A cherry-pick or squash keeps the working copy. Retirement stops and archives the member and its helpers, and terminates their remaining processes. A successfully removed checkout also releases its merged Swarm-created branch when Git permits it. Repeating retirement preserves its recorded checkout outcome. If a working copy stays, check `worktree.kept_reason` and `worktree.path`. Keep it while another session uses it or Git status is unreadable. Resolve the cause first, then remove it with `compozy__worktree_remove` (`ref` = worktree ID) or `compozy worktree remove <ref>`.

Call `ext__swarm__finish` one time, with the result in separate fields. The operator reads these fields first, so write them for a person who does not read code:

- `outcome`: `delivered` when the full objective is met, `partly` when some of it is met, `cancelled` when the work stopped without a result.
- `result`: one sentence that says what is now true for the user, at most 200 characters. No paths, branch names, or member names.
- `links`: where the result is, the most important first. Give the pull request, the page, or the document.
- `proof`: what you saw that proves the result, for example "76 checks passed". Omit it when no check ran.
- `left`: only what the operator must do, such as a merge, a purchase, or a decision. One action for each item. Finish work that a member can do before you close the swarm. Omit `left` when nothing is open.
- `summary`: the full technical text.

```json
{
  "outcome": "delivered",
  "result": "The last lines of an answer no longer disappear.",
  "links": [{ "label": "Open pull request #2391", "url": "https://github.com/acme/app/pull/2391" }],
  "proof": "76 checks passed",
  "left": [{ "title": "Tell users to restart the app after the update" }],
  "summary": "The stream now flushes at the end of a turn. ..."
}
```

`ext__swarm__finish` retires remaining members, reports kept working copies, and keeps the feed readable through the configured retention period. A finished swarm keeps its first result, so a second call cannot correct it. Only the operator can mark a `left` item as handled. Then answer the operator concisely.
