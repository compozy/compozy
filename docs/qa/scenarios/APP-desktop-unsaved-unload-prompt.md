---
id: APP-desktop-unsaved-unload-prompt
area: APP
title: Ask natively before a close, reload, restart or Quit drops unsaved editor changes
persona: Dora
journey: J-desktop-attach-daily
expected: When the product page blocks its unload (a dirty agent editor or a retained draft), closing the desktop window, reloading it, quitting the app, or restarting for an update shows a native "Leave with unsaved changes?" prompt. Stay, Escape, or a dismissed prompt keeps the page and its edits, and a cancelled Quit keeps the app open. Leave closes or reloads the window, or quits the app.
entry_points: native desktop main window close button, Command or Control plus R, Command-Q, macOS app menu Quit, boot window Quit, app update restart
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

A reload the app starts itself (a runtime reconnect that serves a new web bundle) also shows the prompt while an edit is unsaved. Stay keeps the current page and its edits, and the app does not ask again for that reconnect.

An app link (`compozy app open`, a `compozyos://` link, or a menu bar action) opens in the current page and does not reload it. Keep an unsaved edit in an agent editor, then open a link to Settings. No native prompt shows, the edit stays in its window, and a Browser page keeps its scroll position and form text. A link that replaces the edited agent in its own window asks "Discard unsaved changes?" in the page. An older runtime serves a shell without this support: the app then loads the link as a new page, and the native prompt shows.

Quit (#2205) uses the same prompt. Repeat the walk with Command-Q and with the macOS app menu Quit. Stay keeps the app, the product window, the edit and the runtime connection. Leave quits the app. With no unsaved edit, Quit must stay immediate, with no prompt. The desktop app has no tray menu. A runtime recovery that replaces the window does not ask: it reopens the same route. The desktop E2E `E2E-007: Quit asks before it drops unsaved edits` covers Stay and Leave on Quit with a page-armed veto.

## App update restart

1. Keep an unsaved edit in the agent editor and start an app update.
2. Leave the prompt open for more than five minutes. Select Stay.
3. Check that the edit and daemon connection remain. The journal records a deferred restart with no extra installer failure.
4. Retry the update. Wait six minutes. Select Leave. Check the new five-minute restart deadline and the app version.
5. Repeat with a clean editor. The app must restart without a prompt.

The desktop E2E suite covers both answers with a staged app update. The consumer test checks a 365-second decision and a second journal read.
