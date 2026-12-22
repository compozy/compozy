---
title: Less repeated work in the daemon, the web app and commands
type: highlight
---

This release removes repeated work from many paths of CompozyOS. The times below are CI medians of
single operations, before and after. They do not show the total CPU or memory of a running daemon.

- **Home.** The activity read of Home fell from 36.6 ms to 0.15 ms. The first read after a daemon
  start still counts the stored events.
- **Usage.** The token usage read of a session fell from 512 µs to 31 µs.
- **MCP.** The MCP state of a session fell from 3.07 ms to 0.80 ms. When a large
  provider file changes but its MCP servers do not, the check fell from 73.2 ms to 6.6 ms.
- **Skills.** A repeated scan of 200 unchanged skills fell from 12.0 ms to 2.6 ms.
- **Session history.** One page of session events fell from 8.8 ms to 5.7 ms.
- **Commands.** A repeated configuration load fell from 112 µs to 8 µs.
- **Archive.** Archiving a session tree now reads only that tree. Before, the cost grew with the
  project: in one CI run with about 960 sessions, an archive blocked other writes for 7.2 s.

The web app downloads less. The code highlight worker fell from 10.8 MB to 46 KB, and the stylesheet
from 514 KB to 417 KB. The app also no longer reads every session with the project details. In one
local measurement of a project with 554 sessions, that response was 4.9 MB, and all but about 108 KB
of it was sessions. The write-ahead log of the main database, which had reached 144 MB on one
computer, now shrinks to at most 16 MB after a checkpoint.

Some behavior changes with this work:

- **File checkpoints.** The first checkpoint of a repository now imports it in the background, for
  up to 10 minutes. Messages in that time have no file snapshot, so a rewind restores only the
  conversation. A linked global Git ignore file no longer prevents file checkpoints.
- **First cleanup.** One moved session no longer stops the cleanup of old checkpoints. The first
  cleanup after the update can do much Git work and removes snapshots that are past their retention
  time.
- **Skill logs.** `skills.injection.suppressed` is now one record per turn with a `skills` list. If
  you read its `skill` or `source` field, read the list instead.

## Migration notes

The upgrade adds one index to the main database and changes no stored data. An older release refuses
the upgraded database. There is no in-place downgrade. Restore a complete pre-upgrade backup before
running an older binary.
