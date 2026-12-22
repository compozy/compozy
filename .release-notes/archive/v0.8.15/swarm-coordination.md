---
title: Made Swarm coordination reliable across daemon restarts and cheaper to follow
type: fix
---

Swarm no longer loses a wake when the daemon starts or stops. The wake waits and Swarm sends it when
the daemon accepts work. An interrupted `ext__swarm__add` returns a retry instruction, accepts
`runtime: null` and shortens a long assignment label with a warning.

A new member reads the feed from its brief instead of the full history. `ext__swarm__read` accepts
`view: "focus"` to cut messages that do not address the reader. `ext__swarm__status` reports the last
turn, provider error, unread messages and outstanding wake of each member, and `compact: true`
returns a shorter roster.

The lead receives one notice when a member ends its turn without a report. Swarm repeats a quiet
notice only after new activity. No operator action is required.
