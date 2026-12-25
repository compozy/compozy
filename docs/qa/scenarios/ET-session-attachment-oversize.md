---
id: ET-session-attachment-oversize
area: ET
title: Refuse an oversized session attachment
persona: Théo
journey: J-session-attachments
expected: A file above session.attachments.max_file_bytes is refused before prompt dispatch with a clear limit error; the draft remains usable and no attachment ref or transcript message is created.
entry_points: web session composer; attachment upload API
qa_status: pass
bug_ids: BUG-20260815-session-attachment-cli-closed-pipe
fix_status: fixed
retest_status: pass
fix_commits: current-pr-head
evidence: docs/qa/evidence/2026-08-15-session-attachments-pr-412-final/16-packaged-oversize-413.png; qa-artifacts/qa/cli-oversize.json
last_report: docs/qa/reports/2026-08-15-session-attachments-pr-412-final.md
overlaps: 
---

## Total size of one message

Each file can be below the limit and the message can still be too large for the coding agent.

1. Attach three PDF files of about 9 MiB each to one message in the Web composer, then send it.
2. The response is `413` with the code `prompt_attachments_too_large` and `details.bytes` and
   `details.max_bytes`. The notice names both sizes in the language of the reader, and the draft and its
   files stay in the composer.
3. The session continues to work. Remove one file and send again. The agent receives the message.
4. Do steps 1 and 2 with `compozy session prompt` and `compozy__session_prompt`. Both show the total and
   the limit of 22 MiB, and the transcript has no new message.
5. Send the three files while a turn is in progress. The message is refused at once and does not enter the
   queue.
