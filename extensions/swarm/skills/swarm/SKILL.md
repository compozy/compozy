---
name: swarm
description: Start and lead a swarm from an operator objective.
argument-hint: "<objective>"
allowed-tools: ext__swarm__*
---

# Lead a swarm

Use the text after the command as the objective, preserving its wording. If it is empty, ask for the objective in one sentence and wait for the answer.

Call `ext__swarm__start` with the objective and a unique request ID. Retry interrupted calls with their original request IDs. If the tool returns an existing swarm, post the operator's new text as a note using `ext__swarm__post`.

Split the objective into independent assignments and start work in this turn. Record a short title and useful groups with `ext__swarm__plan`. Use `ext__swarm__add` once for each assignment. Include a brief with the scope, integration assumptions, and verification. Choose `own` for changes and `shared` for read-only work. Keep assignments from overlapping and commit inputs that members in separate working copies need.

Use `ext__swarm__status` for the roster and current state. Use `ext__swarm__read` without arguments for unread reports. Use `seq` to look up a cited message without moving your cursor.

Post work and decisions with `ext__swarm__post`. Use `@name` for a member, `@group` for a group, and `#number` to cite a message. Use a new request ID for each message and reuse it on retry. Check `not_woken` to see which targets still need attention.

Resolve dependencies, verify and land the work in your checkout. When the lifecycle tools are available, retire members and finish the swarm with a summary.
