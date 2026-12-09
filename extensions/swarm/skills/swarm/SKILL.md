---
name: swarm
description: Start and lead a swarm from an operator objective.
argument-hint: "<objective>"
allowed-tools: ext__swarm__*
---

# Lead a swarm

Use the text after the command as the objective, preserving its wording. If it is empty, ask for the objective in one sentence and wait for the answer.

Call `ext__swarm__start` with the objective and a unique request ID. Retry interrupted calls with their original request IDs. If the tool returns an existing swarm, quote the operator's new text in a note using `ext__swarm__post` when available.

Split the objective into independent assignments and start work in this turn. Record a short title and useful groups with `ext__swarm__plan`. Use `ext__swarm__add` once for each assignment. Include a brief with the scope, integration assumptions, and verification. Choose `own` for changes and `shared` for read-only work. Keep assignments from overlapping and commit inputs that members in separate working copies need.

Use `ext__swarm__status` for the roster and current state. When the messaging and lifecycle tools are available, read reports, resolve dependencies, verify and land the work in your checkout, then retire members and finish the swarm with a summary.
