---
title: Identify the session that sends a prompt to another computer
type: fix
---

With `--computer`, `compozy session prompt` now identifies the managed session that runs the command.
Previously, the receiver could see the operator as the sender.
The CLI rejects `--from-session none` and other session IDs in this case.
The native tool resolves attachment paths on the selected computer.
A person at a terminal still sends as the operator.

**Migration notes.** Without `--computer`, a managed session still sends as the operator by default.
The CLI prints a warning on standard error.
Use `--from-session auto` now to send as the current session.
In v0.8.22, the CLI removes the local operator default for managed sessions.
Use `--from-session none` to request local operator input explicitly.
