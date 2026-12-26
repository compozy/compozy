---
id: ET-session-attachment-paste-reload
area: ET
title: Paste, send, and reload a session image
persona: Théo
journey: J-session-attachments
expected: Pasting one supported image into the session composer shows a removable preview; sending succeeds, and a cold reload renders the same attachment from persisted event metadata and the scoped file route.
entry_points: web session composer; session transcript reload
qa_status: untested
bug_ids: BUG-20260815-session-attachment-store-unavailable
fix_status: fixed
retest_status: pass
fix_commits: 2603eed
evidence: docs/qa/evidence/2026-08-15-session-attachments-pr-412-final/10-pasted-image-ready.png; docs/qa/evidence/2026-08-15-session-attachments-pr-412-final/11-pasted-image-reloaded.png; qa-artifacts/qa/api-attachment-bytes.png
last_report: docs/qa/reports/2026-08-15-session-attachments-pr-412-final.md
overlaps: ET-web-session-composer-text-entry
---


## Image preview return — #738

At desktop size and a narrow viewport, open an image from both the draft composer and
its sent transcript. The preview must show the filename, full image, and visible Close
button. Close it with the button, Escape, and a click on the backdrop; each must return
focus to the initiating preview control and preserve the session URL. Reopen it after
every dismissal. The composer keeps the attachment and draft text; the transcript keeps
the conversation. An image inside the viewer does not navigate. Repeat in an OS-window
portal and verify a small window keeps the Close button reachable. Text/PDF and other non-image file links
download or open externally without navigating the current session. Reload must continue to read the scoped bytes URL.

Targeted verification and screenshots for this repair are recorded in
`docs/qa/reports/2026-10-16-issue-738-image-preview.md`; the historical pass above covers
the earlier persistence journey and does not imply a fresh daemon or Linux app run.

## Images in the cache, and an image that does not load

1. Open a sent image in a long session and record the network requests. Scroll until its row leaves
   the window, then scroll back. The image shows again, and no second download of its bytes occurs.
2. Request the bytes address with the `ETag` of the first response in `If-None-Match`. The daemon
   answers 304 without a body.
3. Block the bytes address in the browser and reload the session. A frame of the same size shows the
   file name, "Couldn't load the image" and **Retry**. The conversation does not move.
4. Remove the block and press **Retry** with the keyboard. The image loads, and the focus is on it.
5. Repeat step 3 in Portuguese and in a 320px window. The text stays inside the frame.

## Unsent attachments across session switches — #922

In session A, type text, paste two images, and attach a text file. Switch the same
window to session B from the sessions sidebar and back. Session A's composer must show
the text and all three tiles in their original order, ready, with image previews; the
switch must not upload the files again or delete them. Remove one tile, switch away and
back: it stays removed. Send the draft: the prompt carries the original attachment refs
and no new upload; switching away and back afterwards shows an empty composer. Session B
never shows session A's files. A full page reload starts from the text draft only;
unsent files are retained in browser memory for the app run, not across reloads.

Walked 2026-10-23 against an isolated daemon with the Vite app (provider-free acpmock
agent): before the fix the text returned and every tile was gone
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-922/before-03-after-switch-back.png);
after it the draft returned whole
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-922/03-session-a-draft-restored.png)
with three uploads total, and the removal and send checks above held.

QA impact 2026-10-23 (merge train): deleting a session after switching away must release its
retained unsent files and upload handles. Verify the deleted draft cannot restore attachments;
other sessions' drafts remain available. Covered in the existing session deletion hook suite.

## Same image pasted twice while it loads — #1798

The daemon names uploads by content, so pasting one screenshot twice gives both tiles
the same `att_<sha256>` reference. In a session composer, paste one image, paste it again
before the first preview finishes loading, and send once both tiles are ready. The
session window must not fall into the window error boundary, and the console must not
log `Duplicate key att_… in useResources`. The composer keeps one tile per paste, as for
any repeated file, and empties after the send. The sent message shows both images, and
the prompt carries the reference once per tile. A single paste sends one attachment that
opens in the preview.

Walked 2026-11-17 against an isolated daemon serving the built web bundle (acpmock agent,
attachment uploads delayed 2.5 s in the browser). The mock agent does not accept images, so the
send was walked with one text file pasted twice; the duplicate `att_` id and the crash path are
the same for images. Before the fix the send threw `Duplicate key att_… in useResources` and the
window fell to "Session couldn't open"; after it the prompt carried both references, the composer
emptied, and the agent answered. Before: two image tiles loading
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1798/425f620ed08a/01-before-image-01-pasted-loading.png) and the crashed window
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1798/425f620ed08a/02-before-file-03-after-send.png). After: two tiles loading
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1798/425f620ed08a/03-after-file-01-pasted-loading.png) and the answered send
(https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1798/425f620ed08a/04-after-file-03-after-send.png). An image send still needs a walk with an image-capable
provider.

On a touch device inspect the filename over a pasted image without hovering. With a keyboard, focus the image and verify the same name appears before opening the preview.

## Text and files in one clipboard

A clipboard can hold text and files together. Paste each of these into a session composer that
already has text, and into the draft of a new side chat:

1. Cells of a spreadsheet, or a paragraph of a text document. The text arrives. No picture tile appears.
2. A chat message or a web page selection with a picture. The text and the picture both arrive.
3. An image from **Copy image** in a browser. Only the picture arrives, without its address.
4. Two files copied in the file manager. Both files arrive, without their names as text.

Component coverage: `session-thread.test.tsx`, the paste cases of the attachments suite. The
clipboards of real applications still need a walk.

## Attachment size and recovery

1. Reload a transcript with a large image. Check its space before the download completes.
2. Load an image without size information. Check that its frame adopts the natural proportions.
3. Upload a document. Check that the spinner replaces the file extension.
4. Interrupt the upload. Read the file name and status. Use the retry button with the keyboard.
