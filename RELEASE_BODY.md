## 0.8.15 - 2026-12-22

### Bug Fixes

- Keep Swarm members out of Needs you between messages (#2421)
- Make Swarm coordination reliable across daemon restarts (#2429)
- Use the shared session title helper in the browser
- Return keyboard focus to the desktop when a browser page becomes inactive
- Route the first browser click to the active frame

### Features

- Share unchanged files with Swarm member checkouts (#2434)
- Generate a one-page overview for every spec (#2448)
- Add the CompozyOS mobile app (#2470)
- Keep agent browser pages in the background, grouped by session (#2439)

### Performance Improvements

- Cut the boot upgrade time of large session histories (#2405)
- Cut daemon, web and desktop resource use (#2408)

### Refactoring

- Separate CLI response handling from API error parsing

### Testing

- Complete one remote job while the controller is stopped
- Format the remote automation run assertion
- Cover the combined hook catalog and display recovery after an alert
- Follow keyboard input from the cross-site frame to the address field
- Separate shared desktop sizing from agent control in the browser fixture
- Wait for pointer delivery before the first browser frame and dock menu clicks

### Release Notes

#### Features

##### Each session shares one Browser with its subagents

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

##### CompozyOS installs, updates and rolls back provider adapters

Claude, Codex, Qwen Code and the providers that use Pi need an adapter package from npm. CompozyOS
now installs that adapter itself and starts it directly, so a new session no longer runs `npx`
first. The first install is the version that this release was tested with. If an install fails, the
session still starts with `npx`.

The provider details in **Settings → Providers** show the installed version and any available
update.

- **Updates.** The daemon now reads npm about every 6 hours. It installs a release that is at least
  24 hours old, and uses it only after the adapter answers a test start. Running sessions keep their
  version. If the active version does not start, CompozyOS uses the previous one.
- **Turn off automatic updates.** Turn off **Update adapters automatically** in Settings →
  Providers, or run `compozy config set provider_adapters.auto_update false`. The daemon still reads
  npm to show available updates, and the first session start still installs the adapter.
- **Roll back.** Select **Roll back to** the previous version in the provider details, or run
  `compozy provider adapter rollback claude`. Automatic updates then wait for a newer release or for
  your next manual update.

A provider with your own command, a pinned version or extra arguments runs unchanged. The adapters
use disk space in `$COMPOZY_HOME/tools/acp`.

## Migration notes

The upgrade needs no action. If you restore a pre-upgrade backup to run an older release but keep
the current `config.toml`, remove its `[provider_adapters]` section first. An older release refuses
a file with that section.

##### Added a one-page overview to every new spec

A spec from the bundled Spec Cycle extension has many long files. A new spec now also gets
`_overview.html`, one page of about 2,000 words that explains what you approve: the problem, what
changes, the rules, the decisions, what stays out and the delivery order. Read it before you approve
the spec. It opens in the Files app or in a browser with no network.

The agent writes a short `_overview.md` with the new `cy-spec-page` skill, in the language of your
chat. The new `ext__spec_cycle__render_overview` tool checks it, adds counts, slices, tests and
decisions from the spec files, and writes the page. It reports every problem at once with its line
number and changes nothing until the text is correct. The page is a static file. When a spec file
changes after the page text, the next render adds a notice with the changed files.

`cy-create-spec` makes the page before it asks for approval. For an existing spec, ask any session
to use `cy-spec-page`. The spec files stay the authority. No action is required.

##### Swarm members share unchanged files with the lead's checkout

A Swarm member with its own working copy can now share the disk blocks of unchanged files with the
checkout of the session that added it. Before, each member added a full copy of the tracked files to
the disk.

- **Where it works.** macOS with APFS, and Linux with btrfs or XFS with reflink. Linux sharing was not
  measured. Other systems keep the plain Git checkout.
- **What the member gets.** The same content as a normal checkout of the commit. Uncommitted changes
  and untracked files of the caller never reach the member. Other worktrees do not change.
- **Disk use.** `du` still counts the full size of each checkout, because it does not detect shared
  blocks.
- **Off switch.** Set `worktrees.clone_child_checkouts` to `false`. The key applies live to later
  creations only.
- **Diagnosis.** The log event `worktree child checkout ready` gives the `method` and, for plain Git,
  the `reason`.

**Before a downgrade:** an older daemon rejects a config file that contains
`worktrees.clone_child_checkouts`. If you set the key, run
`compozy config unset worktrees.clone_child_checkouts` for each scope that contains it.

#### Fixes

##### Built CompozyOS with the Go 1.27.5 security release

Release binaries and the container image now build with Go 1.27.5. This picks up the upstream
security fixes in `encoding/json`, `mime/multipart`, `net/http`, `crypto/x509`, cgo, the `go`
command, the compiler and the linker from Go 1.27.4 and Go 1.27.5. Source builds require Go 1.27.5.
No operator action is required.

##### Made Swarm coordination reliable across daemon restarts and cheaper to follow

Swarm no longer loses a wake when the daemon starts or stops. The wake waits and Swarm sends it when
the daemon accepts work. An interrupted `ext__swarm__add` returns a retry instruction, accepts
`runtime: null` and shortens a long assignment label with a warning.

A new member reads the feed from its brief instead of the full history. `ext__swarm__read` accepts
`view: "focus"` to cut messages that do not address the reader. `ext__swarm__status` reports the last
turn, provider error, unread messages and outstanding wake of each member, and `compact: true`
returns a shorter roster.

The lead receives one notice when a member ends its turn without a report. Swarm repeats a quiet
notice only after new activity. No operator action is required.

##### Swarm members no longer appear in Needs you after they report

A Swarm member that finished its work could return to **Needs you** as "Stopped before delivering".
This happened when an old monitor fired or another member sent it a message. Members and helpers now
settle normally, and the lead receives no extra warning for those turns. Swarm still tells the lead
when the whole swarm goes quiet. Continued, forked and side sessions no longer get the warning
either. Questions, permission requests and failures still appear in **Needs you**.

#### Highlights

##### Less repeated work in the daemon, the web app and commands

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
