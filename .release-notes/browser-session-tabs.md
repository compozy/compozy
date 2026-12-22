---
title: Each session shares one Browser with its subagents
type: feature
---

Select **Browser** in a session to see its tabs and those of its subagents. Each agent has a group
in the tab strip. Open **Browser** from the dock for pages that belong to the workspace.

**Close tab** now closes the page immediately, even during an agent action or a sign-in.
Previously, some tabs stayed open or required confirmation. Select **Reopen** to recover a page.
To reopen the last eligible tab in this Browser, press
Cmd+Shift+T, or Ctrl+Shift+T on Windows and Linux. The tab keeps its ID, group and address.
The page loads again without form entries.

You can recover eligible tabs among the last 50 closed in each Browser for up to seven days.
Incognito tabs and tabs from cleared or deleted browser profiles cannot return.
Restore an archived session before you try to reopen its tabs.

Your CompozyOS shortcuts now work while a streamed page has the focus. Cmd+T opens a page in the same
Browser. Shortcuts such as Cmd+K go to the page first, and to CompozyOS only if the page does not use them.

## Migration notes

- **Saved windows.** Earlier layouts could have one window per page. The upgrade combines ordinary
  windows for the same Browser on each desktop. Pinned and split windows stay in place.
  Use the tab strip to select a page. Journal keeps its own window.
- **Idle tabs.** In `[browser]`, `idle_tab_timeout` keeps its default of `"30m"`. It now puts unused
  persistent tabs to sleep. Previously, it closed them. Select a sleeping tab to load the page again.
  If your client waited for an `idle` close, check for `state: "dormant"`.
  Close a tab explicitly to remove it from the list. Incognito tabs still close after the timeout.
- **New settings.** Set `finished_tab_timeout` to change the delay before eligible tabs sleep after
  the session that opened them ends. The default is `"2m"`. Set `human_control_timeout` to change
  how long you keep control without input. The default is `"30s"`. Both keys are optional.
- **Agent requests.** A request to show a page could previously open a window outside the conversation.
  Agent pages now open in the background by default. Use `reveal: true` only when the operator needs
  to see the page. The session must be visible on the active desktop. The request never takes keyboard
  focus. It expires after ten seconds. The page stays in the background while you control the
  current page or use the keyboard in Browser. A window you closed during that turn stays closed.
  The workspace Browser receives only a signal.
  Select **Browser** in the session to view a page that stayed in the background.
- **API clients.** Tab snapshots keep `origin.background` until v0.10.0. This field does not tell
  you which page is visible. Use `origin.creator_kind` to identify the creator type and
  `home_session_id` to find the Browser.
