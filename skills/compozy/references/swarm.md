# Swarm

In an operator-created session, send `/swarm <objective>` or `/swarm:swarm <objective>`. The session becomes the lead. The bundled Swarm skill tells the lead how to divide the objective and brief its members.

- `ext__swarm__start` accepts the objective and a request ID. A session that already leads an open swarm gets that swarm back.
- `ext__swarm__plan` updates the title, objective line, and assignment groups.
- `ext__swarm__add` creates an annotated child session, records the brief, and admits its first prompt. Choose `workspace: "own"` to work from the caller's current commit in a separate working copy, or `"shared"` to use the caller's checkout. Retry an interrupted call from the same session with its original request ID.
- `ext__swarm__status` reads the roster, usage, and limits. Check `usage.complete` and `usage.missing_members` before treating the token total as complete. Supply `swarm_id` if your session is outside the swarm. An operator can also select a participant with `compozy tool invoke ... --session <id>`.
- `ext__swarm__list` lists swarms in the current workspace and profile.
- `ext__swarm__settings` gets or sets operator defaults for future swarms.
- `ext__swarm__pause` holds wakes and lets current turns finish. `ext__swarm__resume` delivers held wakes. `ext__swarm__stop` also ends running member turns.
- `ext__swarm__stop_member` stops one member's running turn. `ext__swarm__set_runtime` saves the member's runtime selection.
- `ext__swarm__retire` stops and archives a member and its helpers. Check the returned reason and path when it keeps a working copy.
- `ext__swarm__finish` retires the remaining members and adds the final summary to the read-only feed. `ext__swarm__limits` changes limits for the current swarm.

When known usage reaches `spend_tokens`, the swarm pauses with cause `spend_limit`.
Raise the limit above current usage or set it to `null` before resuming.

For operator examples and the limits of each setting, see the Swarm guide.

## Attach evidence

Pass `captures: [{ path, caption, series }]` to `ext__swarm__post` or
`ext__swarm__done`. Use a file in your working copy or the workspace. Swarm
keeps a copy and a thumbnail with the message, so removing the working copy
does not remove the capture. Use the same series name for successive captures
of the same screen.

Captures support PNG, JPEG, WebP and GIF, up to 10 MiB each. A swarm can store
up to 1 GiB of captures and thumbnails. If the tool returns
`capture_rejected`, see `details.reason` for the cause. Fix the capture or
remove it from the request and post the message again.
