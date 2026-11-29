---
id: APP-desktop-unsaved-unload-prompt
area: APP
title: Ask natively before a close or reload drops unsaved editor changes
persona: Dora
journey: J-desktop-attach-daily
expected: When the product page blocks its unload (a dirty agent editor or a retained draft), closing the desktop window or reloading it shows a native "Leave with unsaved changes?" prompt. Stay, Escape, or a dismissed prompt keeps the page and its edits. Leave closes or reloads the window.
entry_points: native desktop main window close button, Command or Control plus R
qa_status: pending
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: APP-desktop-settings-restart-in-place
---

Introduced for umbrella #1546. Before this change, a page `beforeunload` veto cancelled the Electron window close or reload without a word.

The Electron walk must open an agent editor, make an unsaved edit, and then close the window. The walk must prove that the native prompt shows, that Stay keeps the window with the edit, and that Leave closes it. Repeat with Command-R: Stay keeps the page, Leave reloads it. With no unsaved edit, close and reload must not show the prompt.

A reload the app starts itself (a runtime reconnect that serves a new web bundle, or a deep link) also shows the prompt while an edit is unsaved. Stay keeps the current page and its edits, and the app does not ask again for that reconnect or deep link. Quit (Command-Q, the app menu or the tray) does not prompt: it closes the window without `beforeunload`. Umbrella #1546 tracks that as a separate item.
