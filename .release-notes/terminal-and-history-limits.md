---
title: Read compact terminal lists and continue large history pages
type: highlight
---

By default, `compozy__terminal_list` returns running terminals in the caller's session.
For the previous project list, pass `scope: "project"`, `state: "all"`, and `result_view: "full"`.
The `omitted` object counts rows that each filter excluded.

`compozy__session_history` also limits the encoded size of each page.
If a turn spans pages, pass `page.partial_turn.turn_id` and `page.partial_turn.after_sequence` to `compozy__session_events`.
Keep the same filters, including when the sequence is zero.

The daemon now enforces `terminal.recording_retention_days` for saved command output and recordings.
Save a separate copy of any files you need before they expire. Maintenance removes expired files after startup and every hour.
