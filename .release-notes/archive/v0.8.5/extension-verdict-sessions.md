---
title: Isolated verdict sessions for extensions
type: feat
---

Extensions can call `sessions/verdict` to run an isolated verdict turn and `sessions/usage` to read a session's token aggregate. The new `session.verdict` consent area is separate from session write access and lies outside the marketplace ceiling, so a marketplace extension cannot obtain it.

The verdict lifecycle now lives in one shared runner used by both the Loop gate and the Host API. The Loop gate keeps its existing teardown: a judge session ends stopped and stays visible, exactly as before. Only the host-visible verdict path archives its session, because that session must not linger in the session list.

At boot, verdict-only sessions that a restart interrupted — starting, active or stopping — are stopped with a failure cause and archived. Verdict-only sessions that had already stopped are left untouched, since they are completed records their loop or extension still owns.

QA: `docs/qa/scenarios/RT-extension-verdict-sessions.md` walks both methods end to end; it is pending a
lab walk on this head.
