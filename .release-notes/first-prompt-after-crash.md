---
title: A new session accepts its first prompt after a crash
type: fix
---

If CompozyOS ended without a clean stop, a session that had no prompt yet refused its first prompt with
`session_not_active`. The next prompt now starts it. An agent, an extension or an automation can also stop it.
