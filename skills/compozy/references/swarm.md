# Swarm

In an operator-created session, send `/swarm <objective>` or `/swarm:swarm <objective>`. The session becomes the lead. The bundled Swarm skill tells the lead how to divide the objective and brief its members.

- `ext__swarm__start` accepts the objective and a request ID. A session that already leads an open swarm gets that swarm back.
- `ext__swarm__plan` updates the title, objective line, and assignment groups.
- `ext__swarm__add` creates an annotated child session, records the brief, and admits its first prompt. Choose `workspace: "own"` to work from the caller's current commit in a separate working copy, or `"shared"` to use the caller's checkout. Retry an interrupted call from the same session with its original request ID.
- `ext__swarm__status` reads the roster and limits. Supply `swarm_id` if your session is outside the swarm. An operator can also select a participant with `compozy tool invoke ... --session <id>`.
- `ext__swarm__list` lists swarms in the current workspace and profile.
- `ext__swarm__settings` gets or sets operator defaults for future swarms.

For operator examples and the limits of each setting, see the Swarm guide.
