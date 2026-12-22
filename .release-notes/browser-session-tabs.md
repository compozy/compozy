---
title: Each session shares one Browser with its subagents
type: feature
---

A top-level session and its subagents share one Browser in each workspace.
The tab strip groups their pages by the session that opened them.
Open **Browser** from the dock for workspace pages. Type in the address field to find tabs, development servers and recent addresses.

Pages on **This computer** and streamed pages now share the same right-click menu.
Right-click a link and select **Open in new tab** to open it in the background.
Cmd-click on macOS, Ctrl-click on Windows and Linux, and middle-click now open links in a background tab next to the source tab.
Use the icon in the address field to review blocked pop-ups.
A download from your click on a persistent streamed page can save directly on your computer without another prompt.
Downloads from agent actions wait for **Save** in **Downloads**. The desktop app also holds files it cannot link to your action.
Save these files before you close the app window or the Incognito tab.

**Close tab** now closes the page immediately, even during an agent action or a sign-in.
Previously, some tabs stayed open or required confirmation. Closing the window alone leaves the tabs open.
Right-click a tab and select **Reopen closed tab** to recover the last eligible tab in this Browser.
You can also press Cmd+Shift+T on macOS or Ctrl+Shift+T on Windows and Linux.
The tab keeps its ID, group and address. Selecting it loads the page again without form entries.

You can recover eligible tabs among the last 50 closed in each Browser for up to seven days.
Incognito tabs and tabs from cleared or deleted browser profiles cannot return.
Restore an archived session before you try to reopen its tabs.

Your CompozyOS shortcuts now work on **This computer** and on streamed pages. Cmd+T opens a page in the same Browser.
The page receives shortcuts such as Cmd+K first. CompozyOS runs the command only if the page does not use the shortcut.

A double click or a triple click now selects text in a streamed page.
The click that gives you control of a streamed page now keeps your next keys, and your first drag is complete.
A window that a streamed page opens, such as a sign-in window, now stays open when control of the tab changes during its start.

When a subagent asks you to sign in, you now get a notification with its name and the reason.
Select the notification to open the parent session. You do not get it while you are in the
conversation of the parent or of that subagent. Previously, the request was only listed in **Needs you**.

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
  Select the page in its group to see it.
- **Agent sign-ins on desktop.** If you use the desktop app, sign in again once for each site your agents need.
  Agents now open pages in headless Chromium. Their separate **Agents** browser profile (`compozy_agents`) starts without your cookies.
  Ask the agent to call `compozy__browser_request_login`. Select **Open tab**, sign in and select **Done signing in**.
  On a host with a cookie import adapter, you can instead import cookies into **Agents** in **Settings → Browser**.
  Agents keep that sign-in after you quit the app. Your browser profile keeps its own sign-ins.
  Installations that never used the desktop app still use `default` for agents.
  If an agent receives `browser_desktop_unavailable` with `cause: "background_unsupported"`, open the URL without `browser_profile` or `runtime`.
- **Desktop apps.** An older desktop app can still ask whether to allow a pop-up or omit the sound indicator.
  A desktop tab you open in the background loads when you select it.
  If no window can show the page, the CLI and HTTP API can return a tab with `state: "dormant"`.
- **API clients.** Tab snapshots keep `origin.background` until v0.10.0. This field does not tell
  you which page is visible. Use `origin.creator_kind` to identify the creator type and
  `home_session_id` to find the Browser. Older clients can still close a tab by ID alone.
  Send the listed `life` with each close to prevent a retry from closing a reopened tab.
  Reopen returns the same ID with a new `life` and `state: "dormant"`.
