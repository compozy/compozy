---
id: APP-desktop-unsaved-unload-prompt
area: APP
title: Ask natively before a close, reload or Quit drops unsaved editor changes
persona: Dora
journey: J-desktop-attach-daily
expected: When the product page blocks its unload (a dirty agent editor or a retained draft), closing the desktop window, reloading it, or quitting the app shows a native "Leave with unsaved changes?" prompt. Stay, Escape, or a dismissed prompt keeps the page and its edits, and a cancelled Quit keeps the app open. Leave closes or reloads the window, or quits the app.
entry_points: native desktop main window close button, Command or Control plus R, Command-Q, macOS app menu Quit, boot window Quit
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

A reload the app starts itself (a runtime reconnect that serves a new web bundle, or a deep link) also shows the prompt while an edit is unsaved. Stay keeps the current page and its edits, and the app does not ask again for that reconnect or deep link.

Quit (#2205) uses the same prompt. Repeat the walk with Command-Q and with the macOS app menu Quit. Stay keeps the app, the product window, the edit and the runtime connection. Leave quits the app. With no unsaved edit, Quit must stay immediate, with no prompt. The desktop app has no tray menu. A runtime recovery that replaces the window does not ask: it reopens the same route. An app update restart does not ask either. The desktop E2E `E2E-007: Quit asks before it drops unsaved edits` covers Stay and Leave on Quit with a page-armed veto.
