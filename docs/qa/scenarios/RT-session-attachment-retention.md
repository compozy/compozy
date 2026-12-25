---
id: RT-session-attachment-retention
area: RT
title: Keep conversation images until a documented bound is reached
persona: Théo
journey: J-session-attachments
expected: With the default bounds, more than 200 stored images stay readable in their conversations until 1 GiB, 5000 files or 720 hours is reached. The oldest file that no queued prompt needs goes first. A removed image returns HTTP 404 with attachment_not_found. One attachment with a damaged sidecar returns an error only for itself, the daemon still starts, and uploads, reads and sweeps of the other attachments continue with one warning in the log.
entry_points: HTTP+UDS attachment upload and bytes read; web session transcript; daemon restart; config.toml [session.attachments.retention]; COMPOZY_HOME session-attachments
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-queued-attachment-dispatch; RT-session-delete-attachment-files
---
