---
title: Identify extension notices and session messages in the queue and history
type: fix
---

Swarm notices now show their extension sender. The session outline keeps every retained sent message and adds optional `origin` metadata. Existing history keeps its recorded attribution.

**Migration notes.** In v0.9.0, Host API `sessions/prompt` calls without an invocation receive an extension header and use the automated queue tier. Those rows wait behind operator and session input, respect instance pauses and cannot be edited or promoted. Pass the active `invocation_id` when forwarding the caller's own message. Prompts, queue operations and event reads enforce profile and workspace ownership.

For an interrupted Swarm send with an older operator receipt, read `sessions/prompt/status` with the original key. Retrying as an extension would conflict. The v4 and unmarked v5 receipt compatibility paths retire in v0.10.0.

Global database migration `00251` records the parent event that resumed a native subagent. On restart, the daemon checks tasks interrupted in the past 24 hours for a recorded resume that it had yet to process. Older results, pending progress and late launch receipts no longer replace the resumed task’s updates. The migration runs automatically and preserves existing rows. No manual steps are required.
