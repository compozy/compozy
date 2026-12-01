---
title: Isolated verdict sessions for extensions
type: feat
---

Extensions can call `sessions/verdict` to run an isolated verdict turn and `sessions/usage` to read a session's token aggregate. The new `session.verdict` consent area is separate from session write access and lies outside the marketplace ceiling.

The shared verdict runner now stops and archives the Loop gate's judge session; previously the gate only stopped it.
