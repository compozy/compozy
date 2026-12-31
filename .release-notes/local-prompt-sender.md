---
title: Local prompts from a managed session identify the session
type: breaking
---

In a managed session, `compozy session prompt` now sends as that session. The receiver sees who wrote the message and can answer it.
This is the change that v0.8.21 announced with a warning. The warning is gone.

**Migration notes.** To send as the operator from an agent script, use `--from-session none`.
Messages from a session follow the session rules: a session cannot send a message to itself, and the hop and rate limits apply.
A person at a terminal still sends as the operator. `--steer` on the same computer still sends operator input.
