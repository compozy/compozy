## 0.8.24 - 2027-01-02

### Bug Fixes

- Publish CompozyOS packages after the Windows install check
- Start Antigravity through the CompozyOS provider proxy and read its full quota (#2718)
- Settle sessions interrupted before their agent process was recorded (#2711)
- Keep raw ConPTY terminal input visible on Windows (#2719)

### Features

- Group the CompozyOS Pinned and Always-on shelves like Archived (#2713)
- Bring the CompozyOS phone sessions in line with the desktop (#2722)
- Share files between CompozyOS worktrees with copy-on-write checkouts (#2729)

### Testing

- Close the Sessions dialog before the always-on shelf test narrows scope (#2723)

### Release Notes

#### Features

##### New worktrees share unchanged files with a checkout you already have

Every new worktree can now share the disk blocks of unchanged files with an existing checkout of the same repository.
Before, only Swarm members with their own working copy did this. Each other worktree added a full copy of the tracked files to the disk.

- **Where it applies.** Worktrees from the CLI, the app, native tools, sessions, forks, runs, isolated subagents and moved sessions.
  Existing and adopted worktrees do not change.
- **Where it works.** macOS with APFS, and Linux with btrfs or XFS with reflink. Linux sharing was not measured. Other systems keep the plain
  Git checkout.
- **What you get.** The same paths, content and file modes as a plain Git checkout. Sharing never brings uncommitted changes,
  untracked files or ignored files from the other checkout. `copy_list` can still copy ignored files from the workspace root.
- **Builds.** All shared files get the start time of the new checkout, not the time of the other checkout.
- **Disk use.** `du` and Finder count the full size of each worktree. Compare the free space of the volume instead.
- **Off switch.** Run `compozy config set worktrees.clone_checkouts false --scope user`. The key applies live to later creations only.

**Migration notes**

- **The config key has a new name.** `worktrees.clone_checkouts` replaces `worktrees.clone_child_checkouts` and controls every new worktree.
  If you saved the older key as `false`, no new worktree shares files.
  - A saved `config.toml` can keep the older key. No release removes it.
  - `compozy config get`, `set` and `unset` and the native config tools accept the older name until v0.10.0. Change your scripts before that release.
- **The log event has a new name.** `worktree checkout ready` replaces `worktree child checkout ready`. Each creation writes one event with the
  `method` and, for plain Git, the `reason`.
- **A Git `post-checkout` hook can receive `GIT_DIR`.** `git worktree add` does not set it. If your hook runs Git in another repository, unset
  `GIT_DIR` first.

**Before a downgrade:** an older daemon rejects a config file that contains `worktrees.clone_checkouts`. Unset the key in each file that has it.
If you need the value, write it down first. Run the workspace command in each workspace that has the key.

```bash
compozy config unset worktrees.clone_checkouts --scope user
compozy config unset worktrees.clone_checkouts --scope workspace
# For each named profile that has the key:
compozy --profile <name> config unset worktrees.clone_checkouts --scope profile
```

No command writes the profile file inside a workspace. If you added the key there, remove it in an editor.
After the downgrade, you can set `worktrees.clone_child_checkouts` in v0.8.15 or later. CompozyOS never adds either key by itself.

See [Share unchanged files between worktrees](https://compozy.com/docs/worktrees/configuration#share-unchanged-files-between-worktrees).

## 0.8.23 - 2026-12-31

### Bug Fixes

- Prevent duplicate Codex starts in CompozyOS before the first prompt (#2680)
- Prevent unsupported native Antigravity launches for CompozyOS background roles (#2681)
- Deliver queued messages to CompozyOS always-on children after shutdown (#2682)
- Stop delivery checks from reading as check-in changes (#2692)
- Let CompozyOS check-in source scripts read agent instances again (#2689)
- Keep checkpoint process scans independent of database writes (#2699)
- Keep CompozyOS permission decisions when no turn is active (#2701)
- Preserve token labels in MCP tool descriptions and saved catalogs (#2704)
- Keep remote sessions open while a linked computer starts (#2703)
- Block releases when production Cloud cannot accept phone notification expiry (#2702)
- Keep confirmed session and list changes on screen in CompozyOS (#2690)
- Bound case ledger writes for pull request updates and prevent writer starvation (#2696)
- Send local prompts from CompozyOS sessions as the calling session

### Features

- Optimize CompozyOS website SEO across technical, schema, AI search, and content surfaces (#2678)
- Show one place for each team on the CompozyOS sessions map (#2691)
- Show agent messages beside the conversation (#2679)
- Let deb and pacman installs of the CompozyOS desktop update in place (#2687)
- Distribute CompozyOS packages for Arch Linux (#2685)
- Connect a provider proxy and show remaining quota in Usage (#2705)

### Testing

- Use the production shutdown grace for queued child continuation (#2707)

### Release Notes

#### Breaking Changes

##### Local prompts from a managed session identify the session

In a managed session, `compozy session prompt` now sends as that session. The receiver sees who wrote the message and can answer it.
This is the change that v0.8.21 announced with a warning. The warning is gone.

**Migration notes.** To send as the operator from an agent script, use `--from-session none`.
Messages from a session follow the session rules: a session cannot send a message to itself, and the hop and rate limits apply.
A person at a terminal still sends as the operator. `--steer` on the same computer still sends operator input.

#### Features

##### See each team in one place on the sessions map

The sessions map now gives each leader and its team one place. Numbers beside the leader count the team by state.
A session that needs you stands beside its leader, so you can answer without a search. Up to three failed sessions can stand there too.

Select a team to enter its room and see each child session with its activity. Press Esc to return to the map.

Finished and idle work keeps its place for 10 minutes. It then joins one finished group for each computer.
Always-on agents at rest share another group. Offices, City and Islands all work this way.

##### Use several accounts for each provider and see what quota is left

**Usage has a new view for everyone.** It now shows how much quota is left, not how much you used. The menu bar item shows your lowest limit.
Click it to see each account with its next reset. **Show reset windows** puts the accounts on a time line.
Pin an account to keep it in the menu bar, or hide the account names before you share your screen.

These items moved:

- The percentage in the app is now the remaining quota. `12%` means that 12% is left. The CLI, the API and the agent tools still report the used percentage.
- **Refresh** and **Usage settings** are at the top of the panel. **Usage settings** is in **Usage options**.
- **Allow** and **Try again** are now on the row itself. You do not need to open the row.

**Connect a CLIProxyAPI server.** If you run one with several accounts, connect it in **Settings → Providers → Provider proxy** or with
`compozy provider proxy connect`. Claude Code, Codex and Google Antigravity then use its accounts. Your sessions, agents and models stay the same.
The agents do not receive the key of the server.

**Sessions wait for quota.** When all the accounts of a provider in the proxy are at their limit, the session shows **Waiting for quota**.
It continues by itself when an account returns, also after CompozyOS or the computer restarts.

The provider proxy is experimental. See the [Provider proxy guide](https://compozy.com/docs/agents/provider-proxy).

## 0.8.22 - 2026-12-30

### Bug Fixes

- Bound boot wake recovery and cache redacted MCP descriptors (#2659)
- Keep MCP projections stable for catalogs with masked text (#2665)
- Include causes in monitor and subagent failure logs (#2661)
- Remove verified partial worktree checkouts (#2662)
- Recover checkpoint shadows after interrupted initialization (#2660)
- Accept ended process groups on macOS (#2671)
- Retry closing checkout writer records (#2668)
- Keep session wait blocked while a turn is active (#2674)
- Bound automatic flight recorder memory (#2672)

### Features

- Let always-on agents act, wait and remember (#2652)

### Performance Improvements

- Restore fast CompozyOS sessions with large MCP tool catalogs (#2670)
- Bound CompozyOS held-input counts to the sessions of one instance (#2675)
- Reduce CompozyOS case maintenance replay and refresh cost (#2677)

### Release Notes

#### Features

##### Let your agent continue while one action waits for you

New always-on agents start with **Auto-review**. Existing agents keep their permissions.
The reviewer can allow a send when your request names the recipient and the content.
Open **Activity** to see what ran. Choose **Always ask** to review that tool or command yourself.

**Needs you** shows actions that still need a decision. You can edit supported fields and approve the revised action once.
Your agent continues independent work. One answer closes the request on your other devices.
If a send has no confirmed result, check the destination before you record the outcome. Recording it does not repeat the send.

New schedules in Web and chat start in **Act** mode. The agent performs the task with its current permissions.
Choose **Check** for a check-in. Existing schedules keep their mode.

Agents can remember preferences and track promises from your conversations. You can edit or forget notes, snooze follow-ups or disable either feature.
Set a monthly limit for an agent or for all agents. The default has no monthly limit.
Configure reminders and quiet hours for the CompozyOS app in Settings.

**Migration notes.** [Make a backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
The upgrade preserves your agents, schedules and open requests. Older binaries cannot open the upgraded databases.
API clients that omit `delivery_mode` still get `check` and a warning. Send the mode explicitly.
Update triage responses to include `kind`, `fact` and `next_step`. Both compatibility paths end in v0.10.0.

## 0.8.21 - 2026-12-29

### Bug Fixes

- Keep daemon logs current in the local observability stack (#2605)
- Stop child sessions with their parent and clear alerts from every surface (#2608)
- Enforce daily budgets for Global always-on instances (#2614)
- Require repository formatting in preflight (#2619)
- Bind stopped subagent settlement and audit cached web shards (#2624)
- Publish project hooks before approval returns (#2628)
- Send sign-in clicks to the prompt above a desktop page (#2629)
- Preserve the session runtime when its save fails (#2631)
- Keep the confirmed worktree binding after mobile recovery (#2633)
- Keep a running turn when Escape is pressed in the composer (#2641)
- Mark failed delegations as seen (#2635)
- Classify canceled credential requests and log store errors (#2646)
- Isolate CompozyOS daemon shutdown failures (#2649)
- Keep issued account grants polling during unrelated backoff (#2650)
- Recover session cleanup when the local store is slow (#2648)
- Preserve hosted tools during Codex proxy replacement (#2636)
- Release the database writer between case recovery rows (#2647)

### Features

- Restart a Swarm member with a fresh context (#2609)
- Deliver specs through Swarm and preserve stopped turn outcomes (#2623)
- Show agents on a map and let them work on any computer (#2637)
- Make the session message forwarding limit configurable (#2651)

### Performance Improvements

- Reduce session catalog, transcript and panel overhead (#2606)
- Bound concurrent agent starts and reduce ACP session overhead

### Refactoring

- Remove expired v0.8.21 compatibility shims

### Testing

- Measure the page area again in E2E-005 and cover 1 px picture bounds (#2626)
- Take the transcript position again before each diagram scroll in E2E (#2630)
- Measure agent input on a hidden page of the desktop app (#2627)
- Return an empty patch from the SDK describe hook fixture

### Release Notes

#### Breaking Changes

##### Update notification relays, window clients and extensions

- Use a notification relay that accepts `expires_at`. The daemon no longer retries a rejected notification without its deadline.
- Remove `deprecations` from parsers for window command previews and results. HTTP and UDS now omit this field.
- Register each SDK hook with `extension.Hook` in Go or `extension.hook` in TypeScript.
  The build rejects declarations without a handler.
- By default, `sessions/events` returns the latest 200 matching events.
  For the full history, start with `forward: true`, `limit: 200` and `offset: 0`.
  Use the last sequence on each page as the next `offset`.

#### Features

##### See your agents on a map and send work to another computer

**Full access now includes every project, profile and connected computer.**
An agent at this level can send messages, run commands and manage other always-on agents without asking you first.
Explicit folder limits, tool restrictions and device permissions still apply.

To require a question for each new destination, choose **Approve reads**, **Accept edits** or **Auto-review**.
**Allow for this session** covers that destination. A later action can still need approval.
**Deny all** keeps the agent in its starting project or User scope.
If you previously granted wider access, remove it too. That grant permits access even at **Deny all**.

Open **Sessions → Map** and choose **Offices**, **City** or **Islands**.
Follow a line to see who started a session or sent a recent message. Select a character to open its session.
Choose a head in the agent editor. For an always-on agent, you can also choose the body that the map shows.

**Migration notes.** [Make a backup](https://compozy.com/docs/operations/backup-and-restore/) before the upgrade.
Older versions cannot open the upgraded databases. Review your agents after the upgrade.
Update both computers for sender attribution. A new sender blocks writes to an older computer.
An older sender can still appear as the operator.
Use `compozy__session_link` and `compozy__session_unlink` only on the local computer.

##### Follow spec delivery in Swarm

The spec conductor now leads one Swarm for implementation and review. Enable Swarm before you start delivery.
Open **Swarm** in the conductor session to follow assignments, questions and results.

This replaces the experimental Spec Cycle panel and removes its attach and panel read tools.
Spec authoring and the approval page remain available without Swarm.

Back up the complete CompozyOS home before the upgrade. The first write upgrades each Swarm store to schema 26.
A schema 24 binary cannot open that store after migration 25 commits.
Use a schema 26 binary to recover the current store. An earlier backup lacks later worktree selections and pending stops.

##### Restart a Swarm member without losing its work

A Swarm member can now start again with a fresh context. It keeps its name, working copy, branch, commits
and uncommitted files. The lead writes a new brief, and `ext__swarm__restart` opens a new session for the member.

- The lead restarts a member for an unrelated task, or when the member repeats small variants without a result.
  Swarm never restarts a member without a call.
- The earlier session stays archived and readable. Open the member in the panel to see **Earlier sessions**.
- The token totals and the spend limit include all sessions of the member.
- If CompozyOS stops during a restart, Swarm completes or cancels it after the next start. The files stay.
- An extension can pass `worktree_id` to `sessions/children/create` to start a child on a checkout that it created.

The upgrade changes the Swarm database, and an older release cannot open it.
Make a [backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
See the [Swarm guide](https://compozy.com/docs/extensions/swarm/#restart-a-member).

#### Fixes

##### A new session accepts its first prompt after a crash

If CompozyOS ended without a clean stop, a session that had no prompt yet refused its first prompt with
`session_not_active`. The next prompt now starts it. An agent, an extension or an automation can also stop it.

##### The HTTP sign-in form of a desktop page accepts the first click

On **This computer**, a click on **Sign in** sometimes went to the page below the form. The form stayed open,
and the site got no credentials. While a page shows a sign-in form, a dialog or a file chooser, the page below
it now gets no input. The click goes to the form.

##### Identify the session that sends a prompt to another computer

With `--computer`, `compozy session prompt` now identifies the managed session that runs the command.
Previously, the receiver could see the operator as the sender.
The CLI rejects `--from-session none` and other session IDs in this case.
The native tool resolves attachment paths on the selected computer.
A person at a terminal still sends as the operator.

**Migration notes.** Without `--computer`, a managed session still sends as the operator by default.
The CLI prints a warning on standard error.
Use `--from-session auto` now to send as the current session.
In v0.8.22, the CLI removes the local operator default for managed sessions.
Use `--from-session none` to request local operator input explicitly.

## 0.8.20 - 2026-12-27

### Bug Fixes

- Preserve installer settings and make release and cloud checks reliable (#2572)
- Recover Loop events, bind project approvals and drain extension requests (#2571)
- Preserve process results, transcript updates and checkpoint history (#2574)
- Defer idle migrations, bound activity storage and retire expired API aliases (#2576)
- Keep session drafts, remote controls and navigation consistent across clients (#2573)
- Preserve catalog releases and reconcile extension, Git and operator workflows (#2575)
- Close the gaps of the case tracking view (#2569)
- Compile the case ledger tests and refresh generated clients (#2584)
- List Dia profiles in the order that Dia shows (#2583)
- Send side chat questions at once and keep the ones the agent did not get (#2586)
- Keep the session list filters of the phone app between visits and restarts (#2597)
- Continue a session from the phone after its worktree was removed (#2596)
- Approve project changes in Settings and ask only for sensitive home edits (#2587)
- Reuse Browser windows and reduce delays when opening and closing pages (#2585)
- Inherit effective native tools in spawned sessions (#2603)
- Register the v0.9.0 compatibility removals
- Reuse the session attention summary for desktop tray activity

### Features

- Hide a terminal window without stopping its command (#2590)
- Open an empty session from the phone and choose the runtime before the first message (#2598)
- Expose performance data across the daemon, Web and desktop (#2589)
- Approve 1Password credentials from any confirmed device (#2600)
- Bridge macOS updates between Apple teams (#2602)
- Preview CompozyOS mobile routes in Proto with Expo fixtures (#2604)

### Release Notes

#### Breaking Changes

##### Update scripts that still use retired inputs

- Send `wait: true` for a verified stop or `wait: false` for immediate acceptance on HTTP, UDS, and `compozy__session_stop`.
  HTTP and UDS reject a missing body, an omitted `wait`, or `wait: null` with status 400.
- Use `--expected-turn` with `session prompt` and `session input steer`. The rewind command still uses `--expected-turn-id`.
- A tool that requires a caller session returns `tool_denied` with reason `session_required`. Pass `--session` when you invoke it.
- Use the current project name or ID after a reserved name migration. Old project names no longer resolve.
- In new extension manifests, replace each resource path string with a declaration such as `{ "path": "skills" }`.
  Existing installations keep their files and checksums. The daemon converts saved paths when it loads the extension.
- Request a new first page for subagents in urgency order. Cursors from the previous urgency order no longer work.
- Remove `/workspaces/{workspace_id}` from Browser profile, vault policy, and recent visit URLs. Keep the `/api` prefix.
- Omit `--workspace` for Browser profiles and vault policies. Omit `workspace_id` from `browser/profiles/list` in extensions.
- Browser stream clients must handle `page_info` for page metadata. A new document still sends `navigation`.
- Replace `window float`, `window zoom`, and `window group` with `window move --placement tab`. Add `--target` to choose the previous tab.
- Replace `compozy__window_float`, `compozy__window_zoom`, and `compozy__window_group` with `compozy__window_move` and `placement: "tab"`.
- Replace `window resize` and `layout frame-resize` with `layout resize`. Use `compozy__layout_resize` for `compozy__window_resize` and `compozy__layout_frame_resize`.
- Use `window.tab.reorder` and `window.tab.activate` for `window.stack.reorder` and `window.stack.set_active`. Replace `window.stack.group` with `window.move`.
- Update `window_manager.stack.grouped`, `window_manager.stack.ungrouped`, and `window_manager.stack.activated` hooks to `window_manager.tab.split`, `window_manager.tab.unsplit`, and `window_manager.tab.activated`.
- Use `automations` for `jobs` and `triggers`. Update palette IDs to `app.open.automations` and `palette.view.automations`.
- Change `/jobs/<id>` and `/triggers/<id>` links to `/automations/jobs/<id>` and `/automations/triggers/<id>`.
- Jobs and Triggers shortcuts now open Automations. Each command keeps one global shortcut.
  Additional shortcuts work inside the app if their keys are free. An explicit empty Automations binding stays empty.
  The daemon warns when a global shortcut has no free slot. The saved keys stay in the original settings file.
- Saved layouts and config files still load. The loader maps the old floating policy to `tab` and keeps retired shortcuts inactive.

##### Check the telemetry limit before you upgrade

`observability.max_global_bytes` now limits new activity summaries. The default remains 1 GiB.
If occupied telemetry pages already reach the limit, recording of these summaries stops immediately.
The daemon preserves existing records. It does not recreate skipped summaries.

Raise `max_global_bytes` in the user `config.toml` and restart the daemon to retain all history.
With `retention_days = 0`, automatic cleanup stays off. A positive value allows cleanup to delete older rows.
See the [migration guide](https://compozy.com/docs/migration/#activity-recording-after-the-upgrade).

#### Features

##### Approve 1Password passwords from any device

An agent on your home Mac needs a password, and you have only your phone.
The phone now shows the item and the exact command. You approve with Face ID, and the agent continues.

- Approve on an iPhone, an Android phone, a PC with Windows Hello, or a supported browser on a Mac or PC.
  The Mac app cannot approve in this release.
- Allow one use, or allow the session to use the fields for up to 8 hours. You can revoke this access before it ends.
- Give a password or a one-time code to a command or to a hidden prompt in Terminal. Terminal masks the exact value in its output.
- Review each use of the last 90 days in **Vault → 1Password**.

To start, open **Vault → 1Password** and connect a read-only service account for one vault.
Then set up each device. The phone needs the Compozy Pro plan and the hosted route.
Update the phone app to open password requests from notifications.
The daemon checks the deadline and eligible phones again before it retries a notification with the v0.8.19 relay.
That relay limits offline delivery to 10 minutes. Version v0.8.21 removes this retry.
The daemon stops reminder retries 23 hours after the first reminder was due. The request stays open until its own deadline.
An approved program can still disclose the value. Put only the items that your agents need in that vault.

The upgrade changes the global database, and an older release cannot open it.
Make a [backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
See the [setup guide](https://compozy.com/docs/guides/approve-1password-passwords/).

#### Fixes

##### Find the correct Dia profile in a login import

- The Dia profiles now follow the order that Dia saves. Dia can show a different name for a profile, and the list now tells you so.

#### Highlights

##### Review project changes in Settings

Open **Settings → General → Project approvals** to inspect each change and its source.
Allow or revoke it without a restart. **Settings → Hooks** also shows which commands need approval.

Existing projects keep working. The first upgrade approves their current declarations once.
New clones need review. Saving a declaration in CompozyOS approves the change you made.
CompozyOS records each approval only for the current profile and requests it again in profiles you create later.

Waiting hooks cannot run. Other waiting values for agents, permissions, providers and roles stay active for this release.
**From v0.9.0, those values also need approval before they take effect.**

In User scope, Accept edits and Auto-review allow routine home folder edits.
CompozyOS asks before changes to sensitive locations unless an explicit rule applies. It blocks direct ACP writes there.

##### Read compact terminal lists and continue large history pages

By default, `compozy__terminal_list` returns running terminals in the caller's session.
For the previous project list, pass `scope: "project"`, `state: "all"`, and `result_view: "full"`.
The `omitted` object counts rows that each filter excluded.

`compozy__session_history` also limits the encoded size of each page.
If a turn spans pages, pass `page.partial_turn.turn_id` and `page.partial_turn.after_sequence` to `compozy__session_events`.
Keep the same filters, including when the sequence is zero.

The daemon now enforces `terminal.recording_retention_days` for saved command output and recordings.
Save a separate copy of any files you need before they expire. Maintenance removes expired files after startup and every hour.

## 0.8.19 - 2026-12-25

### Bug Fixes

- Make the CompozyOS daemon, apps, web and docs production ready (#2560)
- Keep the transcript prototypes away from the network layer (#2565)
- Let the headless browser save its cookie changes before it stops (#2567)

### Features

- Import browser logins from Dia (#2562)

### Testing

- Correct two tests that failed on main after the sweep (#2568)

### Release Notes

#### Breaking Changes

##### Check your scripts for these CLI and config changes

- An unknown subcommand or an extra argument now fails with exit code `2`. Before, the command printed the help and ended with `0`.
- A request without an answer in time ends with exit code `69`. With `-o json`, errors are JSON objects.
- `compozy session prompt` prints the answer of the agent in human output.
- `compozy config`, `compozy doctor` and other repair commands work when the configuration is broken or the daemon is stopped.
- `compozy daemon stop` also stops the user service, so the daemon does not come back before the next login or the next `compozy daemon start`.
- `limits.max_concurrent_agents` now applies. Earlier releases showed `20` and did not apply it. CompozyOS changes a stored `20` into a comment at the first load, so your agents have no limit until you set one.
- `daemon.reload_timeouts`, `observability.transcripts` and `session.limits.timeout` have no effect. They still load, and v0.10.0 removes them.
- Delete commands in an interactive terminal now ask for confirmation. Use `--yes` to skip the question.
- A project `.env` file no longer changes `COMPOZY_HOME` of the daemon. Set the variable in the environment that starts CompozyOS.
- A new dynamic job pauses after 5 failed runs in a row. Set `--failure-limit 0` to keep the earlier behavior. Existing jobs do not change.

#### Features

##### Import logins from Dia

- On a Mac, **Browser** can now import your logins from Dia, in addition to Chrome. If you have both browsers, select **Chrome** or **Dia** before the import.
- Each CompozyOS profile keeps one import. If you choose a different browser, the sync follows the new one. The logins that you imported before stay.
- macOS asks for access to the Dia key once. On macOS 27, also turn on **Dia** for **CompozyOS** in **Files & Folders** if macOS blocks the folder.
- In **Settings → Browser**, **Chrome logins** is now **Browser logins**.

#### Fixes

##### A daemon that starts and keeps its work

- One damaged session, project, agent, Loop or attachment no longer stops the daemon start. CompozyOS holds the item back, and `compozy doctor` names it with the next step.
- An archived profile with an unfinished Loop run no longer stops the next start. The run stays frozen.
- A pasted image stays in the conversation. The limit of the attachment store changes from 200 to 5,000 files.
- A command of an agent no longer stops when the terminal limit is full. A limit refuses new terminals only. The defaults are now 32 terminals for each project and 128 in total.
- Commit, push, pull request and update commands no longer stop after 30 seconds. A new worktree starts from the current default branch of the remote, and **Changes** no longer lists the commits of other people.
- An MCP tool call can run for 5 minutes by default. Set `mcp.tool_call_timeout` to change the limit.
- A message that the daemon accepted is not lost when the window or the phone app closes the connection.
- The daemon starts faster, opens long sessions with less data, and writes much less telemetry to disk.
- A headless browser writes its last cookie changes before it stops. Earlier releases could leave a login that you imported in the cookie file on disk.

#### Highlights

##### A clearer and faster interface

- Long conversations scroll without a stutter, and a stopped or failed turn shows its correct state.
- Errors from the daemon appear in the language of the interface, with the next step.
- Automations show their next runs in the time zone of the schedule.
- Focus rings, contrast, spacing and dialog sizes are correct in light and dark themes. You can use the file and diff viewers with the keyboard.
- The phone app sends a reply, an approval or a photo also when you leave the app at once.
- The desktop app starts faster on Windows, because it no longer rewrites the permissions of the complete CompozyOS folder.

## 0.8.18 - 2026-12-25

### Bug Fixes

- Import Chrome logins on macOS 27 through the desktop app (#2555)
- Open the English changelog and restore the config reference on compozy.com (#2558)

### Performance Improvements

- Make the compozy.com docs light and send the security headers (#2559)

### Testing

- Match the login proof kit to macOS and Chrome behavior

### Release Notes

#### Fixes

##### Import Chrome logins on macOS 27

- **Import from Chrome** now works when macOS 27 blocks the Chrome folder. Before, the import stopped with no cause and no action.
- If macOS blocks the folder, the message has **Open System Settings**. In **Files & Folders**, find **CompozyOS** and turn on **Google Chrome**. Then return to CompozyOS and try again.
- The CompozyOS app reads the folder, so your agents do not receive this access. If you gave Full Disk Access to `compozy` only for this import, you can turn it off after the update.
- On macOS 27, the sync needs the open app. If the app is closed, the sync waits and continues after you open it.

## 0.8.17 - 2026-12-24

### Bug Fixes

- Build the documentation site without the Go toolchain (#2491)
- Start the live demo without a provider sign-in (#2495)
- Read the Android bridge sources as UTF-8 on EAS (#2496)
- Show an end date for complimentary Pro in the phone app (#2502)
- Open the card of a notification after Android ended the app (#2503)
- Open the queue from a group of Android notifications (#2501)
- Keep a busy browser page open and its links in the snapshot (#2507)
- Stop retrying deleted-session windows every five seconds (#2512)
- Render the browser control prototype without raw markup (#2534)
- Answer clarification questions in User-scope sessions (#2403)
- Repair the main checks that failed after the always-on placement change (#2541)
- Keep the focus in repeated browser prompts and update the page after a sign-in pop-up (#2535)
- Correct the browser defects from the manual QA walk (#2539)
- Keep the images of an open swarm message and the cursors of a session trace
- Correct the browser findings from the review and the QA walk (#2548)
- Retry the saved scroll position of a browser tab after a failed attempt
- Keep the keyboard focus on the line of a split beside a native page
- Correct the seven open browser bugs from the QA walk (#2550)
- Keep the failed page in the history when a new address opens
- Open the phone app after a purchase and show the plans after a subscription ends (#2552)

### Features

- Make the integrated terminal usable beside agents (#2505)
- Overhaul the Files app (#2504)
- Sharpen the integrated browser and complete its navigation and dialogs (#2511)
- Choose how always-on agents appear in the CompozyOS Session List (#2474)
- Search every session by what was said in it (#2509)
- Redesign the Swarm panel around the result, the open items and the run (#2510)
- Import Chrome logins into the integrated browser (#2508)
- Follow one alert through every agent that worked on it (#2506)

### Performance Improvements

- Check the bundled runtime once per desktop start (#2513)
- Apply the live transcript once per paint on the phone (#2516)
- Parse only the open block of a streaming reply on the phone (#2520)
- Stop repainting live status text on every frame (#2522)
- Highlight only the new text of a streaming code block (#2519)
- Write drafts once per pause and render only changed board cards (#2514)
- Halve the telemetry index that orders events by time (#2517)
- Poll hosted tool lists less and stop their fallback bursts (#2526)
- Start fewer Git processes for a changes summary (#2530)
- Load only the payloads that a resume or side chat can carry (#2525)
- Read Goal results and the newest usage without the full ledger (#2523)
- Release an idle agent while its terminal keeps running (#2518)
- Read message trail previews without tool output (#2515)
- Keep composer text out of the thread root (#2524)
- Label event pages from part headers and send transcripts without a copy (#2529)
- Store tool output once per session database (#2521)
- Shrink old session databases in the background (#2527)

### Refactoring

- Split the metadata step of a committed browser page
- Keep the browser login queries with the other browser queries

### Testing

- Run the push seal test before the synctest bubbles (#2494)
- Give the certificate test page the stream hub of a real page

### Release Notes

#### Features

##### Choose where always-on agents appear in the Session List

Set `shell.sessions.always_on` to `inline` (default), `strip` or `drawer` to choose how windows show
always-on agents until a window picks its own placement. Manage it with
`compozy config get|set|unset shell.sessions.always_on`, `compozy__config_set` or
`PATCH /api/settings/shell`. Other values fail with
`shell.sessions.always_on: must be inline, strip or drawer`.

`GET /api/sessions` and the session facets read accept `instance_threads=include|exclude|only`.
`exclude` removes every always-on agent's thread (its main session and the sessions nested under it)
from the page, total and facets; `only` returns just those threads. Responses echo the applied value.

##### Import your Chrome logins

- On a Mac with Google Chrome, **Browser** can import your Chrome logins. Select **Import from Chrome** on the start view. The logins go to **Default** and **Agents**, and your agents can use these accounts.
- **Keep in sync** copies later changes from Chrome. **Choose sites** limits the import. **Remove imported logins** takes the logins back from every browser profile that received them.
- When an agent requests a sign-in, you can answer with **Import from Chrome** on the request card.
- The import needs the CompozyOS desktop app and the daemon that comes with it. See [Chrome logins](https://compozy.com/docs/browser/chrome-logins) for the requirements and the limits of the protection.

## Migration notes

- `browser.cookie_import_enabled` is now `true` by default. CompozyOS reads nothing from Chrome before you start an import. An explicit `false` stays.
- On a Mac, the desktop app now encrypts its cookies. Do not go back to an earlier version of the app. An earlier version cannot read the encrypted cookies and can damage its cookie store.
- `compozy browser profiles import`, `compozy browser profiles import-sources` and their API routes are deprecated. They name the replacement and leave in v0.10.0. No release could complete an import with them.

##### Browser pages stay sharp and usable while they move and load

Streamed Browser pages are now sharp on high-density displays, also while you scroll. The picture
stays in place during a resize, and only a viewer on a slow link gets a lower quality for a time.
A slow viewer no longer slows the other viewers of the same page.

**Remote viewers now get up to 30 pictures each second.** The previous default limit was 12, so the
stream can use more network traffic. To return to that limit, edit the user `config.toml` on the
computer that runs the page. Set `max_fps = 12` under `[browser.remote]`, then run
`compozy config reload`.

You can use a page as soon as it appears. Browser no longer covers it until every image loads:

- **Slow pages.** After 10 seconds, the toolbar shows **Still loading** and **Stop**.
- **New tab.** A new tab opens immediately and shows its address, also when the server is slow.
- **New address.** An address that you enter during a load replaces the load.
- **Control.** The toolbar now shows who has control, so the page does not move when control changes.
- **Address field.** Enter opens a complete address or searches for your text. The field completes
  the name of a site that you visited. An open tab with a similar title is no longer the first choice.

Keys in a streamed page now work as on your computer. A key that you hold repeats, the numeric keypad
works, and shortcuts such as Option+Left on a Mac follow your system, also when the page runs on
Linux. A hover menu closes when the pointer leaves the page.

A page that does not load now shows the cause:

- **Local server.** Browser shows **Waiting for** and the address, then opens the page when the
  server starts. It waits for 10 minutes or until you select **Stop**.
- **Certificate.** A page with an untrusted certificate shows its fingerprint and **Trust and open**.
  On **This computer**, this replaces the message box, except in a sign-in pop-up. Your decision also
  covers images and data from the same origin. A streamed page can trust only local addresses, such
  as `localhost`. Browser asks again when the certificate changes or after you clear the browser
  profile. Agents cannot trust a certificate.
- **Blocked page.** When a Browser rule or a hook blocks a link, **Go back** returns to the page that
  had the link.

A tab now keeps up to 50 history entries and its scroll position when it sleeps or when CompozyOS
restarts. Incognito tabs do not. **Back** and **Forward** open saved addresses again. They never send
a form again.

In the desktop app, two tabs of the same site keep their own zoom. A page without a background is
white. A site can copy text, enter full screen or lock the pointer immediately after your click or
key press, without a prompt. An agent cannot cause these actions.

Questions from a page and HTTP sign-in on **This computer** now open in Browser, above the page. You
can sign in without a streamed tab, so **Open streamed** is gone. If you select **Leave** after a
link or a form, Browser can ask you to repeat your last action. It never sends a form again for you.
When you close a tab with unsaved changes, its page can now ask first. **Stay** keeps the tab.

**Reload** on a page of **This computer** now loads only that page. Before, it loaded the CompozyOS
window again. `prompt()` also works on these pages.

On both runtimes, **Reload** opens a POST result with GET. It does not send the form again.
This also applies to `compozy browser navigate --reload` and `compozy__browser_navigate` with
`reload: true`. A site that accepts only POST at that address can return an error.

The find bar, notices, agent controls and annotation marks now show above a page of **This
computer**. Before, the page covered them.

You can now see where an agent acts. A pointer with the session title shows each hover, click, drag and
scroll. **Find on page** also marks the match on a streamed page.

A new streamed tab no longer has an empty page behind its first page, so **Back** is unavailable there.

Pages of **This computer** keep more of your work:

- **Sign-ins.** Browser saves cookies before the app closes. Before, a sign-in from the last seconds
  could be lost.
- **Custom socket.** The app connects when `daemon.socket` has a custom path. If the connection fails,
  Browser shows the cause.
- **Failed pages.** The error and **Retry** stay after the CompozyOS window loads again.

While you type in the desktop app, an agent action on a page of **This computer** waits for a pause of
two seconds. Your keys stay in the app.

Agents get more precise answers. An uncaught exception or a rejected promise now appears in the
console log with its position. A covered target names the element that covers it.

## Migration notes

- **New settings.** In `[browser]` of the user `config.toml`, `stream_max_fps` sets the limit for
  viewers on this computer, from 1 to 60. The default is 30. `render_density` accepts 1 or 2. The
  default is 2. Set it to 1 to use less memory and CPU. It applies when Chromium starts next.
- **Remote limit.** An explicit `browser.remote.max_fps` stays, and it now takes effect up to 30.
  Previously, no value above 12 had an effect. Quality and width limits do not change.
- **Pixel ratio.** Streamed pages now report `devicePixelRatio` 2 and can load larger images.
- **User agent.** Pages in Browser now see a Chromium user agent without `HeadlessChrome`, CompozyOS or
  Electron. Update a page or server rule that finds Browser by one of these names.
- **Agent actions while you type.** An action on a page of **This computer** can now fail with
  `browser_operator_typing`. If `retryable` is true, try again after the pause. If not, inspect the
  page first.
- **Open a slow page.** `compozy browser open` and `compozy__browser_open` still wait for the page to
  load. If the wait reaches 30 seconds, they now return the open tab with `loading: true`. Before,
  they failed and removed the tab. The new `readiness` option sets the end of the wait, and `none`
  returns the tab before the server answers. An older remote computer refuses this option.
- **Console watches.** A `console_error` watch and the `browser.console_error` hook now also start for
  uncaught exceptions, rejected promises and browser errors. A watch can end earlier than before.
- **Key names.** A `press` action with a key name that is not in the documentation still works in
  this release and returns a `warning`. The next release refuses it.
- **Stream clients.** If you wrote a client for the Browser stream, send `page_info` in
  `display.features` and read `page_info` messages. Older clients get `navigation` messages for title
  and address changes until v0.8.18 removes them.
- **Database.** The upgrade adds one column and one table. Open tabs and browser profiles stay. An
  older release refuses the upgraded databases. Restore a complete pre-upgrade backup before you run
  an older release.

#### Highlights

##### Old session files become smaller in the background

CompozyOS now stores each long tool input or output one time in a session database. Earlier releases
often stored the same text more than one time.

**The local background process (daemon) also converts the databases of your stopped sessions.** Their
files become smaller, and the content of the sessions does not change. There is no setting, and you do not
have to do anything. A file that has little space to return keeps its size.

- **Start.** The conversion starts two minutes after the daemon is ready. It converts one database at a
  time, and the largest is first. A restart does not repeat finished sessions.
- **CPU.** The conversion uses up to 25% of one CPU core on average while old databases remain. One step can
  use a full core for a short time.
- **Disk space.** For a short time, the disk holds a second copy of one database. The conversion of a
  database needs free space of its file size plus 256 MiB. Without that space, the daemon tries again later.
- **Your work is first.** If you open a session during its conversion, the conversion stops and continues
  later. For a very large database, the session can take longer to open.

## Migration notes

- **First start.** The first start after the upgrade opens each session database one time to update it. With
  many sessions, this start can take longer than usual.
- **Earlier releases.** An earlier release refuses the upgraded databases. Restore a complete pre-upgrade
  backup before you run an earlier release.

## 0.8.16 - 2026-12-23

### Bug Fixes

- Keep session images in memory and behind the app lock (#2477)
- Align phone request limits and sign-in quotas (#2478)
- Omit the bytes of tool images from phone reads (#2476)
- Accept only our links in the phone app and turn remote updates off (#2487)
- Stop the crash and the blank screen of the phone app after a sign-out (#2488)
- Keep the keyboard and the pointer in the correct place in desktop Browser pages (#2483)
- Remove the daemon configuration race and stabilize cloud integration tests (#2486)

### Features

- Add view options and filters to the phone session list (#2475)

### Performance Improvements

- Keep the mobile app responsive in live sessions (#2479)
- Reduce the size of the session reads that serve a phone (#2480)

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

## 0.8.14 - 2026-12-21

### Bug Fixes

- Replace rail language menu with country flags and custom combobox (#2386)
- Normalize vertical spacing across agent session messages (#2387)
- Stop notification storm, stack toasts, and add parent escalation (#2383)
- Recover interrupted Antigravity swarm setup (#2391)
- Report session label manage denial as workspace access denied (#2381)
- Resolve @user scope for subagent routes (#2377)
- Align integrated browser flows with current prototype states
- Keep prototypes and drafts free of data hooks
- Keep API adapters out of prototype imports
- Import API error classes from their new modules
- Keep the session message receiver free of hosted native tools
- Format the API error class imports
- Stop Cobra completion callbacks from retaining CLI command trees
- Keep CompozyOS tools reachable above the Codex 2,048-tool limit (#2395)
- Reconcile terminal input and preserve idle close safety
- Preserve terminal preview sources and recover hidden output safely
- Resolve terminal lint findings, activity query typing, and exit frame seq
- Format terminal appearance setting keys
- Replace CSI strip regex with parser and fix Uint8Array assertion

### Features

- Make the session spawn max_children default configurable (#2378)
- Scope browser data to the CompozyOS profile and unpin All Projects (#2384)
- Unified cross-harness tool calls, inspectors, and quiet permission audit (#2388)
- Mark assistant answers sent to other sessions (#2392)
- Close idle terminals safely and improve navigation, recovery and agent handoff (#2394)

### Testing

- Drive the language perf census through the rail combobox
- Isolate checkpoint tests from global git excludes and macOS temp symlinks
- Stabilize desktop zoom refit and dismiss close-conflict toast in terminal e2e

## 0.8.13 - 2026-12-20

### Bug Fixes

- Keep composer tools beside the runtime selector (#2369)
- Overhaul the integrated browser UX, sharpness, control and restore (#2366)
- Close the remaining integrated browser defects after the overhaul (#2372)
- Keep subagents read-only and send write work to child sessions
- Close integrated browser popups once when their opener tab closes (#2376)

### Features

- Localize CompozyOS in English and Brazilian Portuguese (#2359)

## 0.8.12 - 2026-12-19

### Bug Fixes

- Keep sandboxed same-user processes from blocking rewind file restore
- Reread pending clarifications after a session rewind
- Format the opaque process attribution test
- Format the Needs you thread container change
- Let a background MCP summary refresh pass the idle rewind fence
- Keep rewind preview pages stable across background MCP summaries
- Restore Browser tabs and keep desktop pages attached (#2358)

### Features

- Deliver side chat v2 with multiple chats, full composer, delete and promote (#2354)
- Ship the CompozyOS integrated browser across daemon, desktop, and web (#2356)

## 0.8.11 - 2026-12-18

### Bug Fixes

- Keep the label picker next to a regrouped session row (#2338)
- Inject deterministic host load in IT-091 placement test (#2324)
- Stabilize archived session lists and honor label group controls (#2346)
- Finish large session history upgrades at CompozyOS boot (#2334)
- Preserve session messages and report failed Swarm wakes (#2347)
- Recover sign-in after sleep and stabilize Windows providers and sessions (#2351)
- Classify standard extension RPC errors as deterministic tool failures (#2331)
- List checkout rewind recovery in the User-scope migration inventory
- Render each session row once beside the Needs you and Pinned tabs
- Keep rewind file restore and checkpoint search selection usable
- Resume crashed sessions beside unverified checkout writers
- Split the Sessions API reference page under the Vercel size limit
- Keep title children from blocking rewind and restore Needs you root context
- Keep the sessions sheet closed when a window becomes phone width
- Keep a root thread when the Needs you tab shows all its children
- Type the Needs you dedupe test threads as SessionThreadModel

### Features

- Show session labels on the CompozyOS landing page (#2341)
- Group sessions by multiple labels in List and Kanban (#2348)
- Unify always-on agents, scheduled responsibilities, and read-only previews (#2352)
- Add CompozyOS session checkpoint rewind and shadow Git file restore (#2350)
- Answer clarification questions with multiple choices (#2238)
- Simplify the session header (#2353)

### Testing

- Expect unpicked always-on proposals to need the operator
- Keep unrelated IT-006 cases on their own Needs you fixtures
- Wait for the session actions menu to close after an item click

## 0.8.10 - 2026-12-17

### Bug Fixes

- Keep streamed transcript text continuous across session.mcp_changed (#2320)
- Mock process inspection in CLI integration daemon harness (#2321)
- Avoid the child wake race in session label transport tests
- Keep one session facets read per catalog wake with labels
- Refresh label rows in every workspace on label catalog wakes

### Features

- Add session labels with filter, sort and grouping (#2330)

### Performance Improvements

- Optimize CI verification, E2E sharding, flakes, and release pipeline (#2318)

## 0.8.9 - 2026-12-16

### Bug Fixes

- Publish computer signing keys in the CompozyOS Cloud directory (#2291)
- Show only operator messages in the session message trail (#2290)
- Prevent stale Swarm wakes and clarify notification outcomes (#2305)
- Gate provider usage settings on active profile and wait for upgrade stream effect (#2310)
- Eliminate globaldb migration semaphore starvation and split monolithic reopen test (#2309)
- Eliminate Playwright E2E races in Loops Suspense, rail resize, upgrade toast, and runtime slider (#2312)
- Revalidate remote host commit checks across benign epoch advances (#2311)
- Prevent MCP catalog poll lockout and stale hosted list cache (#2307)
- Ignore non-ACP lifecycle events in Goal terminal proof and isolate restart subtest (#2315)

### Features

- Pause for required decisions and collect session questionnaires (#2302)

### Performance Improvements

- Resolve daemon CPU saturation, heap retention, telemetry DB bloat, and UI fetch storms (#2299)
- Defer secondary Loop views when opening the catalog in a split (#2304)
- Share Storybook dev servers across pure-Storybook E2E specs (#2317)
- Fast-path at-head sqlite migration and globaldb opens (#2316)

### Testing

- Speed up slowest web and desktop Vitest suites without dropping coverage (#2314)

## 0.8.8 - 2026-12-13

### Bug Fixes

- Wait for remote prompts that start an agent and stop calling a live computer offline (#2268)
- Switch the CompozyOS focus indicator from cyan to a quiet grey (#2270)
- Keep agent cards compact and separate activity from descriptions (#2273)
- Show extension panels on CompozyOS remote computer sessions (#2277)
- Align session metadata and keep computer headers on one line (#2274)
- Keep the live transcript steady across grouped tools and incoming messages (#2276)
- Carry extra workspace dirs across computers instead of refusing (#2266)
- Reset message hop budget on operator steer and preserve swarm delivery (#2279)
- Keep dictated speech after edits and stop early when the model cannot load (#2283)
- Keep failed tool row status glyph next to the text (#2282)
- Give the Windows ACL PowerShell script enough time to cold start (#2284)
- Restore automatic session titles under approve-all permissions (#2286)
- Recover blocked session moves between computers (#2287)

### Features

- Add session ACP command invocation (#2241)

### Testing

- Separate remote panel ownership from palette scope in IT-032 (#2281)
- Cover the 390px menubar fit with narrow-layout regression checks (#2269)
- Assert the context rail commands section and Send /compact anyway fallback

### Release Notes

#### Fixes

##### Extension panels on remote computer sessions

- A session on a remote computer now shows its extension panels, such as the Swarm panel. The head toggles, sidebar group icons, panel content, actions and panel images come from the remote computer through the computer bridge.
- Both computers need this release. An older remote daemon refuses a bridged panel open and the panel shows its unavailable state.

##### Voice dictation keeps what you said

- Undo after you discard a dictation and edit the draft now brings back all the dictated text, after your edit. Before, the text already shown was lost.
- After you edit the draft during a recording, finished parts keep showing up after your text. Before, they stayed hidden until you finished.
- When the graphics card cannot load the on-device model, dictation pauses and shows the reason at once. What you said is kept, and recording goes on after a successful retry.
- A dictation stays on the engine it started on. Configuring `session.voice.endpoint` during an on-device dictation no longer sends the rest of its audio to that endpoint.
- The on-device model no longer counts as ready when one of its files is missing or cut short. Downloading again fetches only those files.

## 0.8.7 - 2026-12-12

### Bug Fixes

- Discover remote MCP catalogs whose tools/list exceeds 1 MiB (#2254)
- Preserve message authorship and queue delivery across sessions and subagents (#2258)
- Report session-scoped tools as session_required (#2225)
- Settle adapter-started async clarify resume turns (#2220)
- Expose goal tools to the bound prompt projection (#2224)
- Regenerate Go SDK client types split after voice dictation (#2264)
- Keep native approval receipts inside session tool groups (#2265)
- Keep transcripts visible when OpenUI blocks fail (#2263)

### Features

- Add native monitor waits to loop control (#2228)
- Redesign the Swarm panel for live debugging (#2256)
- Improve form feedback, navigation and responsive layouts across CompozyOS (#2257)
- Expose subagent usage and task labels on the settled hook (#2131)
- Add composer voice dictation, on this device or through a speech-to-text endpoint (#2215)

### Performance Improvements

- Reduce session catalog, workspace, tool and transcript processing costs (#2255)

### Testing

- Seed orphaned loop executions with the canonical store timestamp

### Release Notes

#### Features

##### Composer voice dictation, on this device or through a speech-to-text endpoint

The session composer gains a microphone button that works without setup where the browser supports WebGPU (current Chrome, Edge and the desktop app). The first click asks before downloading anything; once you agree, the daemon downloads Whisper large-v3 turbo and its WebAssembly runtime (about 590 MB, once), checks every file against a SHA-256 digest built into CompozyOS, and the browser runs the model on the GPU from then on. Audio never leaves the browser. An operator who runs a speech-to-text server can instead set `session.voice.endpoint` to an OpenAI-compatible `/v1/audio/transcriptions` endpoint (for example whisper.cpp on the same machine); the daemon then forwards each recording there. Either way the transcript lands in the draft for review, nothing is sent to the agent until the operator presses send, no provider tokens are used, and the recording is never stored. Settings > General > Voice dictation shows the downloaded model and removes it.

While recording, every control sits in one outlined pill: discard on the left, a recording dot with a live level meter and the timer, pause, and a primary check that finishes and transcribes. Long dictation is cut into parts at natural pauses (under 30 seconds each) and every part is transcribed while you keep talking, so finishing waits only for the last part. Each part's text joins the draft as soon as it is transcribed; the part being recorded is never sent early, so text already in the draft is final and never changes. Pause holds the recording and resumes where it stopped. The recording dot names the microphone in use and opens a menu to switch to another one without stopping, which helps when the browser picked a webcam or laptop microphone instead of a headset; the choice is remembered in that browser. Enter finishes instead of sending, P pauses or resumes, and Esc or the discard button drops the recording with an Undo toast for 8 seconds. Recordings under a second are dropped without a request, parts that never hear speech are skipped, and an unplugged microphone transcribes what was already captured. At 30 minutes the recording pauses on its own, transcribes everything said up to there and waits for you to finish. Nothing you said is dropped when the speech-to-text service fails: the part keeps its audio, is tried again, and the dictation stays open with Retry, keep the text so far, or discard with Undo. The language is detected per recording unless `session.voice.language` pins one.

To use a server instead of the on-device model, set `session.voice.endpoint` in Settings > General > Voice dictation or with `compozy config set` (plus the optional `model`, `language`, `timeout` and `max_bytes`) and restart the daemon. The web page's Content Security Policy now allows WebAssembly (`'wasm-unsafe-eval'`), which the on-device engine needs; `eval` stays blocked. The microphone works in the desktop app and in a browser on `localhost` or HTTPS. `session.voice.endpoint` is an operator-only trust root, so agents cannot redirect the audio; the other keys stay agent-mutable. Through a remote computer, the bridge waits for a transcription reply up to the 5 minute `session.voice.timeout` ceiling instead of its usual 6 seconds.

QA: `docs/qa/scenarios/ET-session-composer-voice-dictation.md`.

#### Fixes

##### Identify extension notices and session messages in the queue and history

Swarm notices now show their extension sender. The session outline keeps every retained sent message and adds optional `origin` metadata. Existing history keeps its recorded attribution.

**Migration notes.** In v0.9.0, Host API `sessions/prompt` calls without an invocation receive an extension header and use the automated queue tier. Those rows wait behind operator and session input, respect instance pauses and cannot be edited or promoted. Pass the active `invocation_id` when forwarding the caller's own message. Prompts, queue operations and event reads enforce profile and workspace ownership.

For an interrupted Swarm send with an older operator receipt, read `sessions/prompt/status` with the original key. Retrying as an extension would conflict. The v4 and unmarked v5 receipt compatibility paths retire in v0.10.0.

Global database migration `00251` records the parent event that resumed a native subagent. On restart, the daemon checks tasks interrupted in the past 24 hours for a recorded resume that it had yet to process. Older results, pending progress and late launch receipts no longer replace the resumed task’s updates. The migration runs automatically and preserves existing rows. No manual steps are required.

##### Session tools explain a missing caller session

- Session-scoped monitor, notification, and agent memory tools now explain a missing caller session in their operator cause and recovery. Discovery reports their availability for the current session scope.
- Compatibility transition: invocation keeps HTTP 400 and `tool_invalid_input` / `schema_invalid` in v0.8.7. In v0.8.8 these change to `tool_denied` / `session_required`; update clients to handle the replacement. Pass `--session` or invoke from a session.

## 0.8.6 - 2026-12-11

### Bug Fixes

- Link the computer from Remote access and session moves (#2245)
- Reopen Swarm panels across desktop partitions (#2247)
- Load the spec cycle panel states JSON with an import attribute
- Keep the bundled spec cycle floor that dev and test daemons satisfy
- Label spec cycle path spans with their part codes

### Features

- Teach CompozyOS swarm leads and members how to coordinate (#2236)
- Add a live Swarm walkthrough to the demo seed (#2235)
- Filter the session list and keep archived threads nested (#2237)
- Seed a laptop-to-VM remote development demo (#2248)
- Add a live spec cycle panel to CompozyOS sessions (#2246)

### Testing

- Match the visualization panel E2E to the spec cycle producer tree

## 0.8.5 - 2026-12-10

### Bug Fixes

- Replace session list pagination with accumulating load more (#2167)
- Port the T3 Code Antigravity ACP fixes (#2168)
- Show sign-in state for MCP servers that need OAuth (#2180)
- Run SSH setup commands through /bin/sh and report failure causes (#2179)
- Read Antigravity usage from the daily Code Assist backend (#2184)
- List every daemon Vault namespace in the Web filter (#2174)
- Ignore auth/status_update notifications without method-not-found (#2175)
- Shape Windows .cmd launches through cmd.exe (#2187)
- Enable runtime selection for User-scope sessions (#2183)
- Preserve Windows batch launch arguments (#2189)
- Remove empty strings from builtin tool enums (#2193)
- Skip disabled providers in live model discovery (#2204)
- Ask before a desktop Quit drops unsaved editor changes (#2206)
- Keep sensitive words out of the MCP sign-in notice chunk name
- Clear Go lint findings on main after the swarm and handoff merges
- Add the operator header to extension prompts with operator origin
- Scope the session annotation identity to the profile
- Keep session describe tool grants an array when empty
- Keep a live session's command catalog after its agent is unpublished
- Record no turn for a queued swarm wake so pause can take it back
- Format two files for golines after the lint fix
- Pick a free worktree name when a session move returns home
- Show the ignored-files note in the move dialog
- Offer Continue on another computer in the palette for remote windows
- Follow an agent-proposed move to the new computer
- Name the default model in the move fallback note
- Log why a moved pull request monitor was not recreated
- Clear Go lint findings in the panel SDK
- Keep a move-sealed session window open until it follows the move
- Draw the move divider for a message that holds only the move marker
- Serve tools granted by a prompt before the projection stream applies them
- Serialize built-in OpenUI schemas with a stable key order
- Share session move admission between session operations
- Let session owner proofs find a prepared move target
- Refuse a session move start when its writer list changed
- Keep a repeated session move marker idempotent
- Give native post-stop observers the stopped session's classification
- Let v0.8.5 run transcript component extensions

### Features

- Run isolated verdict sessions for extensions (#2123)
- Filter GitHub check-in issues by assignee (#2194)
- Add bounded session reads and preserve message hook boundaries (#2195)
- Show the open attention count on the CompozyOS desktop app icon (#2211)
- Expose drain status and guard updates on idle (#2196)
- Notify once when an MCP OAuth sign-in ends (#2197)
- Switch agents in place, also on remote computers (#2216)
- Add CompozyOS loop execution substrate and remove tasks (#2182)
- Add transcript components to CompozyOS sessions (#2219)
- Add the CompozyOS swarm extension and session panels (#2227)
- Continue a session on another computer (#2217)

### Refactoring

- Port our own scripts off the TypeScript 6 compiler API (#2210)

### Testing

- Give extension Host API fixtures a valid supervision and runtime status
- Align globaldb session fixtures with the new session columns
- Finish an interrupted swarm start through a start retry
- Confirm the fork of a moved copy with the dialog's Fork session button
- Stop shadowing the column map in the side lineage migration helper
- Check the session rebuild indexes at migration 00244
- Find the forked child in the shown session window
- Give the forked moved copy an earlier conversation to inherit
- Wait for the moved pull request monitor and log the monitors seen
- Give the delegated grant child a valid runtime status
- Align session move fixtures with the runtime contracts
- Stop the fake session notifier from blocking its publisher
- Report the settled session move journal when a wait fails
- Align two session move fixtures with the move contract
- Wait for the monitor wake turn before the source writable check
- Scroll the live sessions rail in the issue 1923 journey

## 0.8.4 - 2026-12-06

### Bug Fixes

- Keep session workers nested after unpin (#2160)
- Clarify the heartbeat triage action field (#2155)
- Repair main CI after the compozy-upgrader catalog entry (#2163)
- Honor full access for native Antigravity files (#2166)
- Resolve 12 open outside-collaborator bug issues (#2165)

### Features

- Add compozy-upgrader extension to community catalog (#2156)
- Give subagents the same lifecycle and bulk actions as child sessions (#2161)
- Switch agents from the session composer (#2164)

## 0.8.3 - 2026-12-04

### Bug Fixes

- Stop retrying ended MCP OAuth grants and show why sign-in ended

### Features

- Offer a free-text answer on clarification choices
- Add aggregated loop run usage to the host API
- Pin subagent runtime selection with an explicit policy
- Admit native clients to the terminal stream
- Await host-mediated subagents in run-agent nodes
- Show where pinned sessions live and add a Pinned shelf
- Add a CompozyOS time zone setting and give agents a local clock

### Performance Improvements

- Reduce workspace, MCP, and Sessions board overhead (#2143)
- Accelerate sqlite, mcp dispatch, transcript redaction, and sessions board (#2149)

### Testing

- Align the workspace stub and worktree E2E with #2143 and #2149 (#2152)

## 0.8.2 - 2026-12-01

### Bug Fixes

- Route remote session views to their owning computer (#2109)
- Deduplicate ACP config option values (#2115)
- Skip periodic replies for senders awaiting resume (#2113)
- Skip redundant daemon restart during update recovery (#2112)
- Accept Lucide agent icons on Windows (#2114)
- Release stale Windows process group registrations (#2116)
- Support heartbeat status in user scope (#2120)

### Features

- Show runtime recovery as a menubar status pill (#2107)
- Rename account devices and computers on CompozyOS Cloud (#2106)
- Collect Antigravity usage on Linux and Windows (#2118)

### Refactoring

- Split settings MCP exports into a sibling barrel (#2117)

### Release Notes

#### Features

##### Rename devices and computers

You can now rename the devices signed in to your account and the computers linked to it. Run
`compozy account devices list` and `compozy account devices rename <device-id> <name>` for
devices. A member device can rename only itself, and an admin device can rename any device.

Run `compozy computer rename <name|id> <new-name>` for a computer you added. The new name is
saved on your account first, so the account's computer list and the hosted browser on your
phone show it too. Run `compozy computer rename local <new-name>` to rename this computer. It
keeps the name across restarts, and the hosted route address stays the same.

In the Web, Settings → Account → Devices gets a **Rename** action, and Settings → Computers →
This computer gets a **Computer name** row once this computer is linked.

Agents can do the same with `compozy__account_device_list`, `compozy__account_device_rename` and
`compozy__computer_rename`. `GET /api/remote` and `PATCH /api/remote` now include `name`.
Renaming a device never renames a computer.

## 0.8.1 - 2026-11-29

### Bug Fixes

- Accept workspaces on a different Windows drive (#2074)
- Preserve deleted subagent state and clarify PR selectors (#2082)
- Title untitled agent sessions by the agent display label (#2077)
- Reap verified orphaned ACP processes (#2081)
- Reuse hosted MCP projection inputs under load (#2080)
- Ask natively before a desktop close or reload drops unsaved edits (#2084)
- Honor workspace additional dirs in ACP worktree sessions (#2076)
- Reconnect remote computers with a single route (#2099)
- Preserve daemon service supervision across restarts (#2078)
- Renew expired MCP OAuth tokens without sign-in (#2093)
- Collect OpenCode Go provider usage (#2079)
- Verify SSH daemon service ownership (#2101)
- Restart the daemon from the installed runtime (#2102)

### Features

- Choose the worktree when opening a terminal in a single project (#2083)
- Start a new session with the same setup (#2094)

### Testing

- Repair OTLP privacy and ACP stop CI regressions (#2096)

### Release Notes

#### Features

##### New session with same setup

Start a clean session for the same work in one step. **New session with same setup** creates a new,
empty session with this session's project, worktree, agent, folder, and profile. It also keeps the
model, reasoning effort, and speed that the composer shows. No conversation carries over, and the
new session has no parent.

- Open a session's `…` menu or right-click it, then choose **New from this → New session with same
  setup**.
- In the command palette, with a session window focused, search for "same setup", "new", "clean", or
  "fresh" in the **This session** group.

From a session window, the new session opens in that window. From a list outside a session window,
it opens in its own window. The action is available on live local sessions. Archived, subagent, system, and remote sessions do
not offer it. If
CompozyOS cannot keep the model, the new session starts with the agent's default model and a message
tells you.

##### Choose a worktree when you open a terminal

In a single project, you can now choose where a new terminal starts. Before, the Terminal app always
started in the project root, unless you switched to **All projects**.

- **Dock.** When the project has a ready worktree, the Terminal item opens the terminal launcher for
  that project. It lists the project root, its worktrees, and the project's running terminals. The
  root is selected, so Enter still opens a terminal there.
- **New in a Terminal window.** When the project has ready worktrees, **New** opens a menu with
  **Project root** and each worktree. If a worktree is no longer available, the next terminal from
  that window starts in the project root.
- **Worktree label.** A terminal that runs in a worktree shows the worktree name in its head, so you
  can tell terminals apart.

Projects without worktrees work as before.

#### Fixes

##### The daemon service survives restarts, SSH setup finds a second daemon, and Restart daemon after an update

- **Restarts keep the service in charge.** A restart from Settings or a runtime update now hands the
  new daemon to `systemd --user` or `launchd`. Before, the new daemon could run outside the service,
  so the service manager no longer supervised it. `compozy service install` now replaces an existing
  service file in place and names the file when it cannot write it. If the service stopped during an
  update from an earlier release, run `compozy service install` with the updated binary.
- **One daemon per computer over SSH.** On a host where the desktop app already runs a daemon, the
  user service used to restart again and again while it tried to start a second one. The service now
  stops on that conflict. SSH setup checks that the service owns the running daemon. If it does not,
  setup stops at the service step with `service_daemon_conflict` and recovery steps. Quit the desktop
  app on the host, or run `compozy daemon stop` there, and add the computer again.
- **The desktop app uses the user service.** When the user service is on for the same CompozyOS home,
  the desktop app starts it or attaches to its daemon instead of starting its own. Desktop upgrades
  restart the service daemon and keep active turns. After a runtime-only upgrade on macOS, run
  `compozy service install` to refresh an older LaunchAgent.
- **Restart daemon after an update.** An update can replace the installed runtime while the old
  daemon keeps running. The app then kept offering the same update, and a prompt could fail with a
  generic server error. The desktop now shows a notice with **Restart daemon**, warns you about active
  sessions, and reconnects when the new daemon is ready. When the requested version is already
  installed, **Update** restarts the daemon instead of downloading it again. A failed prompt shows
  restart guidance while the restart is pending.

##### Expired MCP sign-ins renew in the background

An MCP server whose OAuth access token expired could show **Sign in** in the composer, even when
CompozyOS could renew the token itself. The composer now uses the same rule as Settings. A server
with callable tools stays ready while renewal is possible.

The daemon checks stored sign-ins once after startup and renews expired tokens in the background.
Reading a server's sign-in status can also start a renewal. If the daemon shuts down during a
renewal, it waits for that renewal to save the new token first.

You still need to sign in again when the server has no usable refresh token or rejects the renewal.

##### Remote computers reconnect on their only route, Windows projects on other drives, and Additional Dirs in worktrees

- **Reconnect with a single route.** Two connection drops within ten minutes could hold a remote
  computer's only working route for five minutes. CompozyOS still prefers other routes. When none
  connects, it now retries the held route five seconds after the last drop. When a second route
  works, the five-minute hold still protects against switching back and forth. The controller log
  now records why an active route dropped.
- **Projects on another Windows drive.** On Windows, adding a project on a different drive from the
  CompozyOS home failed with a server error. Desktop onboarding, **Add project**, and
  `compozy workspace add` now accept it.
- **Additional Dirs in worktree sessions.** A session bound to a worktree ignored the project's
  Additional Dirs, so the agent could not read files there, even with `approve-all`. Worktree
  sessions now get the same Additional Dirs as sessions in the main checkout. This applies when you
  create or resume a session and to the first prompt of a fork or continuation. The session's
  permission mode applies to every directory.

##### OpenCode Go usage, agent names in session titles, unsaved edit prompts, and more fixes

- **OpenCode Go usage.** Provider usage now shows the rolling, weekly, and monthly OpenCode Go limits,
  with reset times and the Console workspace name. Install OpenCode 2.4.2 or later, use
  `opencode acp` as the provider command, and sign in to a Console workspace with OpenCode Go. For an
  alias, set `runtime_provider = "opencode"` and give each alias its own absolute `XDG_DATA_HOME` (or
  `OPENCODE_DB`) in its command. See the provider usage guide.
- **Agent display names in session titles.** An untitled session that an agent, an always-on agent,
  or an automation started now shows the agent's display name in its tab, head, list row, card,
  palette, and dialogs, instead of the agent's ID. Sessions that you started still read "New session".
- **Ask before losing unsaved edits.** When a page has unsaved edits, closing the desktop window or
  reloading with Cmd+R used to do nothing, without a word. The desktop app now asks "Leave with
  unsaved changes?". **Stay** is the default, so Escape keeps your edits. Only **Leave** closes or
  reloads.
- **Orphaned agent processes are stopped.** On Linux and macOS, agent processes could keep running
  after their launcher exited. When CompozyOS stops or recovers such a session, it now checks that
  those processes belong to the session and stops them.
- **Deleted subagents stay settled.** A late activity update could count a deleted subagent as
  resumed and rank it above settled work. Activity updates now apply only to linked subagents.
- **Clearer pull request selector errors.** An invalid fork selector for a pull request monitor now
  explains the `owner:branch` format, the account name rule, and that spaces are not allowed.
- **MCP tools under load.** On a busy daemon, MCP tool lists for sessions are rebuilt less often, which
  reduces work while many sessions run.

## 0.8.0 - 2026-11-28

### Bug Fixes

- Accept workspace_id matcher for subagent hooks (#1950)
- Coerce --input by declared Loop input type
- Show needs-you on collapsed session folders (#1997)
- Pass cloud environment secrets to the staging deploy (#1998)
- Run cloud migrations as a non-superuser role (#1999)
- Copy every cloud dependency into the cloud image (#2000)
- Isolate tool provider failures from unrelated CompozyOS tools (#2003)
- Accept boolean JSON subschemas and tuples in MCP tool schemas (#2001)
- Launch the GitHub MCP server with its stdio subcommand (#2005)
- Request resource-advertised offline_access and accept narrower MCP OAuth grants (#2008)
- Route managed delegation through CompozyOS subagents (#2014)
- Balance daemon integration shards using CI timings
- Give daemon integration shards more headroom
- Accept ACP speed options in the "speed" category (#2028)
- Honor the target agent runtime in subagent delegation (#2038)
- Reopen persisted vault keys on Windows (#2034)
- Report malformed extension manifest errors (#2037)
- Settle child turns watched by their creator (#2035)
- Keep cloud deploy tags out of release version bumps (#2050)
- Let the cloud sign-in form run Turnstile with a deferred api.js (#2047)
- Keep starved task runs with their owner session (#2041)
- Stabilize the session delete confirmation (#2031)
- Honor authored Loop iteration caps (#1949)
- Resume sessions after late clarification answers (#2039)
- Refresh the session MCP catalog after a settings check (#2040)
- Keep Sessions open after deleting a session (#2049)
- Reuse workspace inputs when re-enabling extensions (#2045)
- Show one chevron in the session environment picker (#2053)
- Show only live session work on the dashboard (#2048)
- Address Remote Computers launch findings (#2052)
- **BREAKING:** Official CompozyOS builds require signing in with a Compozy Cloud account, and the legacy Remote Gateway with its gateway, connect, pair and device commands is removed. See MIGRATION_GUIDE.md.
- Harden cloud sign-in and Stripe billing (#2051)
- Preserve unbounded ACP clarification waits (#2026)
- Wait for ACP reasoning config_option_update before failing (#2016)
- Classify session rebind load timeouts and repair the replay fallback (#2030)
- Resume always-on mains after a restart when their last turn was a peer reply (#2033)
- Guard nil worktree service and order worktree boot before task recovery (#2054)
- Verify public TLS before marking hosted routes ready
- Handle hosted edge propagation and test certificates
- Verify hosted route readiness after renewal
- Recover hosted readiness from cached negative DNS
- Authorize hosted browsers with the route's Cloud
- Restore sessions by computer on main
- Stabilize session folder moves and board preferences
- Bind computer scope picker to its session window
- Isolate native windows update and teardown
- Preserve Windows bootstrap home resolution
- Format Windows desktop release changes
- Preserve historical desktop publication retries
- Shut down the Windows daemon gracefully on restart
- Include Windows desktop in the E2E gate
- Authenticate the Windows desktop release smoke

### Features

- Let extensions declare min_compozy_version (#1952)
- Offer spec_conductor delivery when cy-create-spec closes (#1937)
- Allow fallback_chain in CompozyOS agent overrides (#1941)
- Mark the open always-on agent on its row, seat and +N crew (#1938)
- Support structured handoff and prior subagent linkage on delegation
- Resolve loop inputs at fire time
- Authored terminal status for gates and contract
- Put running activity in the sidebar's leading column
- Archive stopped session threads in one action
- Let extension inputs reach the extension process and add setup
- Require evidence-backed lessons on CompozyOS skill proposals
- Let extensions declare and install experimental dependencies
- Add Remote Computers, cloud hosting, and required sign-in (#1994)
- Install CompozyOS skills through a crash-safe transaction (#1966)
- Complete CLI identifier values from the daemon (#2029)
- Show Antigravity (agy) provider usage on macOS (#2042)
- Propose edits to CompozyOS skills and revert approvals (#2044)
- Opt in to automatic approvals for evidence-backed skill lessons (#2060)
- Show sessions by computer in the List and Kanban (#2065)
- Add Windows desktop distribution for CompozyOS (#1279)

### Testing

- Align computer error assertions with product copy

### Release Notes

#### Breaking Changes

##### Remote Computers, one-time sign-in, and Compozy Pro

CompozyOS 0.8.0 introduces **Remote Computers**, **Compozy Pro**, and one-time account sign-in for
official release builds, and removes the legacy Remote Gateway.

Read the launch post: [CompozyOS 0.8: your agents on all your computers](https://compozy.com/blog/compozy-0-8-remote-computers).

## Highlights

- **Remote Computers:** add Linux or macOS machines over OpenSSH with verified release installs and
  managed user services (`systemd --user` / `launchd`), pick where each session runs with
  **Run on**, merge sessions across computers in the sidebar, Kanban, and Search, and use remote
  terminals, files, Changes, worktrees, tasks, and provider sign-in.
- **Auto load balancing:** score connected computers with the repository by live free CPU and
  memory, or disable local agent execution on thin controllers.
- **Hosted routes and phone access (Pro):** turn on a hosted route (`compozy.run`) on up to 10
  computers at once with no router or VPN setup, open your computers from a phone browser PWA, and
  route hosted webhooks to your existing trigger paths.
- **Compozy Pro:** Free includes every local feature and 1 remote computer over LAN or SSH; Pro
  adds unlimited remote computers, hosted routes, phone/browser access, and hosted webhooks at
  USD 9.99/month or USD 79.99/year (save 33%, plus applicable taxes calculated at checkout). See
  [compozy.com/pricing](https://compozy.com/pricing).

## Migration notes

### Mandatory sign-in on release builds

Official CompozyOS 0.8.0 release builds ask you to sign in once with Google or GitHub on first run
(`compozy account login` or the desktop app's sign-in screen).

- **Existing installations keep all data:** sessions, workspaces, agents, Loops, settings, and
  scheduled jobs remain intact after updating and signing in.
- **First sign-in needs the internet; later local use works offline.** Temporary cloud outages
  never sign an enrolled installation out.
- **What stays on your computers:** prompts, transcripts, source code, files, and model API keys
  never leave your machines. See [Why CompozyOS asks you to sign in](https://compozy.com/docs/account/sign-in).
- **CI and headless environments:** create a local-only account token with
  `compozy account token create --name ci` and pass it in `COMPOZY_ACCOUNT_TOKEN`. See
  [Account tokens](https://compozy.com/docs/account/tokens).

Sign in on unattended machines before relying on scheduled work. Running turns and claimed leases
finish during sign-out. Recurring jobs skip occurrences until sign-in, and each held one-shot job
runs once when work resumes. Webhooks ask the sender to retry. For SSH provisioning, the controller
can link the host with a setup token before its first sign-in.

### Remote Gateway removed

The legacy Remote Gateway (`internal/gateway`, the bundled Tailscale provider, pairing codes, and
`[gateway]` in `config.toml`) has been removed and replaced by Remote Computers.

| Removed command   | Replacement                                             |
| ----------------- | ------------------------------------------------------- |
| `compozy connect` | `compozy computer`                                      |
| `compozy gateway` | `compozy remote`                                        |
| `compozy pair`    | `compozy remote link` / `compozy account login`         |
| `compozy device`  | `compozy remote devices` / Settings → Account → Devices |

- Removed commands and `--confirm-gateway-requirement` print a migration pointer and exit 2 in 0.8.x.
  The pointers expire in 0.9.0.
- Paired devices, CLI connection profiles and their credentials, and connectivity providers and
  their scaffolds are removed. Add your computers again from **Settings → Computers** or with
  `compozy computer`.
- App tokens (with allowed origins) and webhook triggers are preserved automatically. Webhook
  triggers whose public base address changed show **Needs confirmation**. Confirm them and update the
  sender's URL. Update scripts to use `/api/ingress/bindings` and remove references to other Gateway
  routes and `compozy__gateway`. For public webhook delivery, use a hosted route or set
  `remote.ingress.public_url` for your HTTPS tunnel. [Remote Computers setup](https://compozy.com/docs/computers)
- Former Gateway users see a promotion code in the one-time notice in Settings → Computers. Enter
  it at Pro checkout by January 27, 2027 for **3 months of Compozy Pro free** on your first purchase.

### Official install methods

`go install` is no longer an official install method. Use the desktop app, the verified installer
(`curl -fsSL https://compozy.com/install.sh | sh`), Homebrew, npm, or Linux release packages from
[compozy.com/download](https://compozy.com/download). Source builds have optional sign-in. Run
`compozy account login` to use Compozy Cloud features. See the [contributor guide](https://github.com/compozy/compozy/blob/main/.github/CONTRIBUTING.md#building-from-source)
for source build instructions and how to connect to staging.

#### Features

##### View sessions by computer

List now shows a section for each computer by default. Kanban shows a band for each computer.
Use **View options → Computers → Together** to combine computers in one view.
Use the picker beside **List | Kanban** to limit a window to one computer.
Each window remembers its choices.

Set `shell.sessions.computers` to `together` or `separate` to choose the default for windows
without a layout choice.

#### Fixes

##### Loops honor authored iteration caps

New Loop runs use a positive `contract.iteration_cap` from their definition ahead of the
delivery or watch defaults. A run that needs another generation after reaching its cap
ends as `exhausted`. An omitted or zero contract cap uses the configured fallback.

## Migration notes

Review existing definitions with a positive cap if they relied on a higher delivery limit or
on an unbounded watch run. Set a different cap with
`compozy loop configure --name <name> --set iteration_cap=<n>` or set `n` to `0` to make
the Loop unbounded. Previously admitted runs keep the cap pinned at admission.

#### Highlights

##### Windows desktop app

CompozyOS v0.8.0 adds a signed desktop installer for Windows x64. The installer includes the runtime and installs the app for your user account. Download it from the release assets.

## 0.7.8 - 2026-11-22

### Bug Fixes

- Apply the quiet watchdog to silent ACP prompts (#1895)
- Keep session lists available when side ancestry is missing (#1901)
- Boot with unavailable workspace roots (#1905)
- Install the recorded app release while the channel feed is stale (#1904)
- Bound hosted MCP calls without caller deadlines (#1908)
- Document local sockets for stdio MCP servers (#1907)
- Accept Unicode separator schema digests (#1909)
- Exclude always-on mains from session group totals (#1911)
- Show Global always-on agents once, in the Global row (#1896)
- Show the inherited conversation in a derived child (#1910)
- Reject whitespace in pull request monitor branches (#1918)
- Keep children of deleted side chats hidden (#1919)
- Explain authorization-filtered peer lists (#1920)
- Reuse the Session window for notification jumps (#1929)
- Keep the session rail's scroll when switching sessions (#1930)
- Restore the session rail scroll once its list finishes loading (#1931)
- Return a waiting terminal window to the cap dialog when its Close is refused (#1932)
- Show usage for the current native subagent run (#1936)
- Page session list folders independently (#1935)
- Keep the loading frame's sessions rail out of reach (#1942)

### Features

- Run Google Antigravity through the official agy acp CLI (#1913)

### Performance Improvements

- Skip redundant metadata and SQL work in child-session supervision (#1893)
- Persist streamed transcript parts incrementally (#1912)
- Start desktop settings reads when the client registers (#1915)
- Bound page-cache traffic on Linux SQLite readers (#1914)
- Scope Linux busy-tick process scans (#1916)
- Drop shell-route router scroll bookkeeping and share one ancestor walk per transcript scroll (#1934)

### Refactoring

- Compose attention toasts in the components layer (#1921)

### Testing

- Leave the composer before E2E-016 presses the sidebar chord (#1894)
- Provide a profile for the peer note command (#1922)
- Assert pinned subtree session order (#1933)

### Release Notes

#### Features

##### Google Antigravity runs the official CLI

The `agy` built-in now launches the official **Antigravity CLI** as `agy acp` instead of requiring a separately installed standalone ACP server. Install the CLI with Google's instructions and confirm `agy acp --help` succeeds; an interactive `agy` sign-in is reused, so the previous server archive, its login, and its separate model catalog are no longer involved. The provider ID, display name, authentication mode, permission mode, and session records are unchanged.

Model and effort now come from the CLI's live catalog. On the verified CLI 1.5.9, seven logical models are advertised and each carries its own `thought_level` option: Hydrogen offers `low`, `medium`, `high`, and `xhigh`, while Argon offers three levels; `max` is unsupported. CompozyOS selects the model first, then applies the advertised effort and confirms the provider's acknowledgement before the first prompt. Effort is never silently lowered to a value the model does not offer. Availability depends on your Google account, CLI version, and client identity, so the observed list is not a fixed built-in catalog.

Under **Full access**, Antigravity now selects a mode its CLI actually advertises (`auto` on the verified version) instead of the previous injected `yolo`. Host permission decisions are unchanged, and no permission-bypass flag is added.

A live rewalk showed that the CLI runs its own `write_file` without asking the host even in its `plan` mode: an `approve-reads` session acknowledged `mode=plan`, `gemini-4-hydrogen`, and `xhigh`, then created a file with no permission request. Because CompozyOS cannot mediate that boundary, a native `agy acp` start is refused before any prompt under every policy below **Full access** — `deny-all`, `approve-reads`, `approve-edits`, and `auto`. The refusal never widens the policy and is never worked around by an agent raising its own level: choose **Full access** for a native Antigravity session, or keep the narrower policy on a runtime or authored route whose tool calls return through CompozyOS. An authored standalone or custom command keeps its route and its own approval behavior. For the same reason, a native `agy acp` start under **Full access** is refused when `permission_rules` contains a `deny` entry; `allow` entries are accepted because they never narrow what runs. The check recognizes the CLI under both executable names Google ships, `agy` and `antigravity`.

Antigravity sends its questions as permission requests whose options are the possible answers. CompozyOS now routes those questions to the operator as a choice prompt under every policy, including **Full access**, and cancels the request when no operator can answer instead of approving the first answer. Every Antigravity session also disables the CLI's `run_workflow` tool, which otherwise writes `skills/system/run-workflow/SKILL.md` into the workspace.

Migration notes:

- **Install and login:** install Antigravity CLI, then run `compozy provider auth login agy` and `compozy provider auth status agy --remote`. A standalone-only installation reports `missing_cli`; a standalone-server login alone reports `needs_login`. CompozyOS never copies or deletes either Google token store, and the remote probe never starts consent. For headless or SSH setup, Google's `agy acp --login` is the operator alternative and is never run as a background probe.
- **Existing overrides:** an authored provider/agent/fallback command and any explicit provider-private ACP options keep their exact bytes and precedence. An option the CLI no longer offers fails with the existing actionable validation error; CompozyOS does not silently rename or convert it. Remove an obsolete standalone command override yourself when you want the new built-in route.
- **Upgrades and continuity:** a session whose executable route changed continues the same logical session from its retained transcript through the existing replay path. This is not native-history import: Google's own history is untouched and CompozyOS does not claim provider-private context was transferred. A session without verifiable accepted-route metadata also replays rather than assuming an old native ID belongs to the CLI store. Sessions recorded by earlier releases can carry an effective provider mode without a separately recorded selection intent — for example, the old injected `yolo` — so CompozyOS cannot distinguish an automatic mode from an explicit one. It preserves that ambiguous mode instead of deleting or remapping it; if the new CLI does not offer it, the start fails with the existing unsupported-option repair guidance and keeps the session and transcript, rather than silently dropping it. To establish current intent, select the session's provider, model, and effort again with `compozy session runtime set <id> --provider agy --model <advertised-model> --reasoning-effort <offered-effort>`; that writes a complete next-prompt snapshot without the obsolete raw mode, and the same logical session then replays on a fresh native ACP session ID. `compozy session runtime clear <id>` returns to the effective/agent default and is not that confirmation. A session whose accepted route still matches an authored standalone command keeps that route; only a mismatched route replays. After the new native bind, later restarts restore that session natively when the provider supports it.
- **MCP:** the default hosted-tool transport stays stdio. If you author an HTTP MCP configuration for Antigravity, Google requires its `--process-per-session` option; CompozyOS does not enable HTTP or a different worker mode implicitly.

#### Fixes

##### The daemon boots with a missing project, stops silent turns on time, and installs updates right after a release

- **Boot with a renamed or removed project folder.** If a registered project's folder was renamed,
  removed or became unreadable, the daemon could fail to start after a restart or an update, which
  locked you out. It now starts, logs a warning naming the affected project and profile, and leaves
  that project's saved layout as it was. Other projects load normally.
- **Silent agent turns are stopped on schedule.** An ACP agent can report a failed tool call and then
  never answer the prompt. The quiet watchdog now starts measuring silence right away, so it warns at
  `session.supervision.quiet_after` (30 minutes by default) and stops the turn after
  `session.supervision.stop_grace` (10 minutes by default). Before, it waited extra watchdog intervals while the turn still
  looked active. Any new update from the agent clears the warning, and after the stop you can use
  **Resume** to retry.
- **Hosted MCP calls no longer hang forever.** A tool call made without its own deadline could wait
  indefinitely if the daemon stopped answering. Such a call now has a time budget built from the
  longest tool wait (24 hours), the longest approval wait (10 minutes) and `client.request_timeout`
  (30 seconds by default). When it runs out, the call ends with a tool error. Clarifications without
  a timeout and long extension calls keep running as long as the daemon reports progress. Calls with
  their own deadline behave as before.
- **App updates right after a release.** For a few minutes after a release was published, every
  **Update** or **Retry update** click could fail with "The app update could not be installed."
  because the update feed still named the previous version. The desktop app now installs the
  version the daemon planned, straight from its GitHub release, and still checks its digest against
  the release checksums.

##### Forked and continued sessions show the conversation they came from

A forked or continued session used to show only a divider and "Nothing said here yet", so it looked
as if its messages were lost. It now shows a collapsed, read-only **Earlier conversation** row above
the divider, with the number of messages it carried. Nothing loads until you expand it. Expanding it
shows the newest 50 messages from the source up to the fork or continue point, and **Show earlier
messages** loads older ones. The row is hidden when nothing was carried over.

These messages belong to the source. You can't edit them or fork from them, and they are not part
of the session's search, outline, message counts or find results. The expanded panel says what the
agent received, that is, how many of the carried messages it gets, or that the agent continues
from its own copy of the conversation. If the source was deleted, archived, moved, or rewound or
cleared past that point, the panel says the source is no longer available and that the agent's
carried context is unaffected.

Nothing is copied into the new session, so forking and continuing cost the same as before.
`compozy session history` and `compozy__session_history` still return only the session's own
messages.

##### Session lists load again after a parent is deleted, and the rail keeps its place

- **Workspace session lists after a deleted parent.** On v0.7.7, deleting or cleaning up a session
  whose children were still around could make every workspace-scoped session read fail with
  `session_not_found`. That broke `compozy session list --workspace`, `compozy worktree list`,
  `compozy worktree create` and `compozy session new --workspace`, and such children silently
  dropped out of the sidebar. These reads work again, and those children show in the sidebar.
- **Children of deleted side chats stay hidden.** When you delete a side chat while a child it
  started, such as a subagent, keeps running, that child no longer shows up as a top-level session
  in the session list, the catalog or `compozy__session_list`. You can still read it by ID.
- **The rail keeps its scroll when you switch sessions.** Clicking a row below the fold in a
  Session window's rail no longer sends the list back to the top. The rail also returns to where you
  were when its list finishes loading after the switch, until you scroll it yourself. While the
  picked session loads, the real rail stays beside the loading conversation instead of placeholder
  rows. A reload still starts at the top.
- **Notifications reuse your Session window.** Clicking a toast, an OS notification, or a session or
  notice row in the attention bell no longer opens a new Session tab for every session. It lands in
  your Session window by the same rule that new sessions use, and a session that already has a window
  is focused there. The rail scrolls the session into view.
- **Folders no longer push other sessions off the first page.** A folder with many newer sessions
  could take the whole first page of the list and hide the sessions outside folders. The sessions
  outside folders and each folder now page on their own, each with its own Previous and Next
  controls and its own total. Archived and Later keep their Manual order. Over HTTP and UDS, the
  sessions list accepts an optional `folder=<id>` or `folder=@root` selector, which needs one
  project and one profile; leaving it out returns the whole list as before.
- **Global always-on agents appear once.** When the session list or the Kanban board is grouped by
  project, Global always-on agents now show only in the **Global** row, not again in the **User**
  group.
- **Group totals leave out always-on main sessions.** A quiet Global always-on agent could make the
  User group read one session with no rows, and project totals counted agent main sessions too.
  Requests that send `exclude_instance_main=true`, as the List and Kanban views do, now leave those
  sessions out of the counts as well. Requests without the flag count as before.

##### Current subagent usage, terminal cap recovery and more fixes

- **Usage for resumed Claude subagents.** When Claude runs a finished background subagent again, its
  token and tool counts now show the current run instead of the highest figure from any earlier run.
  This applies to the subagent drawer, the CLI, HTTP and UDS, and the native subagent status tool.
  Existing subagents keep their recorded usage on upgrade.
- **Terminal cap dialog after a refused Close.** A Terminal window waiting behind the terminal limit
  dialog used to stay on "Opening a terminal" when the daemon refused the Close you chose there. The
  limit dialog now opens again, and dismissing it leaves the window on its empty state.
- **Empty peer lists explain themselves.** When an always-on agent's peer list is empty because
  every peer was hidden by authorization, `GET /api/agent-instances?peers=true`, the CLI and
  `compozy__agent_instance_list` now return a `peers_note` saying so, instead of looking like there
  are no peers. The note names no agents, IDs or projects.
- **Pull request monitors reject branches with spaces.** `compozy__monitor_create` with
  `kind=pull_request` now refuses a branch selector that contains whitespace anywhere, including
  leading or trailing spaces, instead of waiting for a pull request that can't exist.
- **Extension tools with line separator characters.** A TypeScript extension tool whose schema
  contained U+2028 or U+2029 in a property name or string value could fail to build or become
  unavailable. Those tools now work, and published schema digests and Loop pins are unchanged.
- **Local sockets for stdio MCP servers.** Stdio MCP servers run with their own isolated home folder,
  so a server that finds a local service's socket through your home folder can't see it. The MCP
  documentation now shows how to pass the absolute socket path through the server's own argument or
  environment variable.

## 0.7.7 - 2026-11-20

### Bug Fixes

- Resolve always-on Loop worker creation identity (#1855)
- Identify missing skills in native tool responses (#1866)
- Make table-rebuild migrations crash-safe (#1877)
- Bring the session barrel back under the source-size limit (#1879)
- Stop the MCP stdio crash helper from running the daemon test bootstrap (#1884)
- Refresh daemon provider readiness after CLI login (#1883)
- Keep session reply watches alive through follow-up work (#1878)
- Speed up session derivation and expose inherited transcripts (#1892)
- Make Fork and Continue fast to leave and show what the child inherited (#1888)
- Complete Antigravity file tool calls as they finish (#1889)
- Enforce queued daily budgets and repair release checks
- Preserve session derive and usage contracts

### Features

- Redesign the MCP OAuth callback page (#1860)
- Carry pinned subtrees and order Pinned manually (#1861)
- Add an opt-in budget for hosted MCP tool listings (#1870)
- Add side chats to CompozyOS sessions (#1867)
- Add permanent removal and restore for built-in extensions (#1862)
- Focus the composer when a session is opened (#1876)
- Add daily spend guardrails for always-on instances (#1849)

### Performance Improvements

- Stop rebuilding MCP projections on idle refresh ticks (#1871)
- Reduce repeated daemon session work (#1875)

### Testing

- Include pin_position in the sessions schema contract (#1863)
- Age the work-log triage instance after the shared DB clock stamps it

### Release Notes

#### Features

##### Remove built-in extensions permanently and restore them

Removing a built-in extension, such as `spec-cycle`, used to last only until the next daemon start,
when CompozyOS enrolled it again. You can now remove a built-in permanently, and it stays removed
across restarts until you restore it. Use **Remove permanently** in the remove dialog, or run
`compozy extension remove <name> --permanent`. Over HTTP and UDS, send
`DELETE /api/extensions/<name>?permanent=true`. Permanent removal needs operator access. Plain
`remove` works as before, and the built-in returns at the next start.

A permanent removal deletes the same things a plain removal does. Specs and workspace files are not
touched, and the extension's MCP overrides and input values are kept.

To bring a built-in back, use **Restore** in the **Removed built-ins** section of the installed
list, which appears while at least one built-in is permanently removed. From the command line,
`compozy extension restore <name>` restores it and `compozy extension removed [-o json]` lists the
removed built-ins. The HTTP and UDS routes are `POST /api/extensions/<name>/restore` and
`GET /api/extensions/removed-builtins`. Agents can list and restore removed built-ins with
`compozy__extensions_removed_list` and `compozy__extensions_restore`, but no tool removes a built-in
permanently.

If a restore fails, the built-in stays removed and the call returns `extension_restore_failed`. An
install that conflicts with an existing extension still returns 409 and now carries the
`extension_exists` code.

##### The prompt is ready to type in when you open a session

Opening a session now puts the caret in its prompt, so you can start typing without clicking first.
This happens when you open a session on purpose: clicking its row or pressing Enter on it, choosing
it in the command palette, the dock, a notification, or the attention dock, opening a board card, a
session you just created, and following a link or going Back or Forward to a session. It happens
only when the session can take a prompt.

Focus stays where it is when you step through sessions with Previous and Next session, when a
dialog, menu, or another text field such as a terminal or the Files editor has focus, while you edit
a message inline, when the session window is not the focused window, and when you click somewhere
else right after opening the session.

##### Pinned sessions keep their children and your order

Pinning a session now carries its child sessions with it. In **Pinned**, the children sit nested
under the pinned session at every depth, and they leave their project group and folder while the
pin lasts, so nothing shows twice and group and folder counts leave them out. **Unpin** returns the
session and its children to the places they held. Forks, and continuations of the pinned session
itself, are new top-level work and stay where they are.

You can now order Pinned yourself. A new pin goes on top; drag a pin up or down, or use **Move up**
and **Move down** in its **Move** menu. The order is the same after a reload and in every window.
Reordering works where the list shows one project and profile, and is off while you search. From
the command line, `compozy session reorder <id>... --pinned` sets the order and
`compozy__session_reorder` takes `pinned: true`.

`compozy session list --pinned only|exclude`, the sessions API `pinned` filter, and
`compozy__session_list` now include or leave out the sessions a pin carries along with the pin.
`sort=pinned` follows your Pinned order and pages by pin: each page holds whole subtrees, and its
total counts pins.

## Migration notes

Existing pins keep their order on upgrade: the oldest pin stays first, and new pins go above them.
A `sort=pinned` cursor from a previous version is refused once; read the first page again.

##### Ask about a running session in a side chat

You can now ask a question about a session's work while the session keeps going. Type
`/side <question>` in the composer, press ⌘⌥S (Ctrl+Alt+S off macOS), or use the **Side chats**
toggle in the session head. The side chat opens in a resizable panel in the session window, in the
same place as the subagent drawer, and nothing is added to the main thread. A bare `/side` opens an
empty side chat.

A side chat is a separate session that starts from its source's conversation. When the source is
idle, the side chat starts as a copy of it. When the source is working, it starts from a bounded
replay of the history that includes the turn in progress. Its first prompt tells the agent to answer
questions and not to continue the main task. It uses the source's runtime and permissions, and its
composer has its own runtime picker. Nothing flows back to the source: no message, no wake, and no
input event.

Side chats are listed only under their source, never in the session list, board, search, or
palette. The panel header has a switcher for the session's side chats, a chip that shows whether the
main session is still working or finished, and **Close side chat** and **Hide side chats**. The
toggle shows how many side chats are open and an attention dot when one needs you.

A side chat follows its source. When you stop the source, its side chats stop too, and archiving,
unarchiving, or deleting the source does the same to them. The delete dialog says so. History
cleanup removes a source's side chats with it, and moving a session to another profile archives its
side chats instead of moving them. Closing a side chat archives it; side chats do not expire. A side
chat can't be forked, continued, moved, reparented, bound to a worktree, or put in Later. It can't
run Goals, spawn or delegate to agents, or open its own side chats. Each refusal returns its own
error code.

From the command line, `compozy session side open <id> <message...>` opens a side chat and
`compozy session side list <id> [--archived]` lists them. Over HTTP and UDS, use
`POST /api/workspaces/{workspace_id}/sessions/{session_id}/sides` and `GET .../sides`, with
`?archived=true` to include closed ones. Agents use `compozy__session_side_open` and
`compozy__session_side_list`. The catalog stream sends `session_side_changed`, hook
`SessionContext` gains the optional `lineage_kind` and `parent_session_id` fields, and the shortcut
action is `session.side.toggle`.

The composer's busy row now shows only **Stop**, which cancels the turn, in the main session and
in side chats. The **Queue**, **Steer**, and **Interrupt** buttons are gone. Enter still steers or
queues by default, and ⌘⏎ (Ctrl+⏎ off macOS) does the other. Interrupt is no longer a web action; it
remains available as `compozy session prompt --interrupt`, over HTTP and UDS, and in the native
tools.

#### Fixes

##### SQLite upgrades resume safely after an interruption

If CompozyOS stops while rebuilding SQLite tables during an upgrade, restarting it retries the
interrupted migration with your session catalog and derivation history intact.

## 0.7.6 - 2026-11-19

### Bug Fixes

- Wake pull request monitors for later check rounds (#1812)
- Exclude bot-maintained tracking issues from issue intake
- Restore unprompted always-on mains after restart (#1818)
- Accept slash-terminated MCP OAuth root resources (#1825)
- Renew MCP OAuth tokens for CIMD clients (#1833)
- Answer a pending clarification from the session composer (#1835)
- Return retryable refusals for hosted MCP binds (#1843)
- Accept the Claude Code plugin schema in Marketplace (#1842)
- Renew MCP OAuth grants before expiry (#1847)
- Keep Marketplace installs responsive during refresh (#1841)
- Support pre-registered OAuth MCP discovery (#1844)
- Keep hosted MCP sessions responsive with large catalogs (#1854)
- Restore release integration and E2E coverage (#1856)

### Features

- Add six-digit gateway pairing codes and device removal (#1819)
- Surface offline notices and automation failures in the attention bell (#1820)
- Add keyboard-first navigation to the desktop shell (#1832)
- Pin sessions above the session list (#1834)
- Choose session sidebar expansion depth (#1853)
- Turn configured MCP servers off and on (#1852)

### Release Notes

#### Features

##### See missed notices and failed automations in the attention bell

A notice sent with `compozy notify` or `compozy__notify` while no CompozyOS window is open is no
longer lost. The daemon stores it, and the sending profile sees it in the attention bell after it
reconnects, even after a daemon restart. Such a notice still reports `no-client`. Muted and
rate-limited notices are not stored.

Failed job and trigger runs now appear under **Needs you** in the attention bell, across profiles,
for User and registered projects. Select a failure to open its job or trigger without switching the
selected profile. Marking it as read records the acknowledgement for the current profile and
operator and leaves the run history unchanged.

##### Pair remote devices with a six-digit code and remove old devices

Pairing a device for remote access now leads with a six-digit code. **Settings → Gateway → Pair a
device** shows the code grouped for reading, such as `123 456`, and copies it as six digits. The QR
code, the pairing link and the long pairing artifact are still available as secondary options. The
dialog now fits narrow phone screens without scrolling sideways.

At the pairing gate on the new device, type the six-digit code, with or without spaces or dashes, or
paste the pairing link or artifact. `compozy pair mint` prints the six-digit code next to the path
of the private artifact file, and `compozy pair redeem` accepts either one. The code is single-use,
shares the artifact's five-minute expiry, and redeeming either form uses up both. Repeated wrong
codes are rate limited per source address.

You can now remove a paired device instead of leaving it in the list forever. Use **Remove** on the
device's row in Settings → Gateway, or run `compozy device remove <device-id>`. Removing an active
device revokes it first and closes its live streams. Removing a revoked device deletes only its
record. Each removal appends a `gateway.device.removed` event before the record is deleted, so the
audit history remains. Revoke works as before. Agents can remove a device through the
`device_remove` action of `compozy__gateway`, and the HTTP and UDS route is
`DELETE /api/gateway/devices/{id}/record`.

##### Drive the desktop shell from the keyboard

The default keymap now covers everyday navigation without leaving the home row. Option+H/J/K/L move
focus between windows and Option+O returns to the last one. Option+; splits the focused window to
the right and Option+Shift+; splits it down; each split opens a New tab pane ready for you to pick
what it shows. Option+W closes a window and Option+T opens a tab. Control+Option+H/L step through
tabs, and Control+Option+↑/↓ or Control+Option+K/J step through sessions. The previous defaults stay
as alternates: Control+arrows, Control+Option+O, Control+Shift+↑/↓, and Control+Tab.

Previous and Next session now walk the open session list in the order you see it, project and
folder headers included. A header takes focus, → expands it and ← collapses it, and a session row
opens its session.

Shortcuts keep working while you type. A chord with Command, Control, or Option fires from a text
field, the composer, or a terminal. Plain keys and Shift-only chords such as `?` stay typing. Text
fields keep undo, redo, select all, clipboard, formatting, and caret moves. In a macOS terminal,
Control chords that are not bound reach the shell, including ⌃K, ⌃V, and ⌃0. On Linux and Windows,
a chord whose only modifier is Control stays with the shell, except the palette, paste, copy with a
selection, and zoom. On macOS, an Option chord your keyboard layout turns into a character, such as
⌥L for `@` on a German layout, stays typing; a letter outside ASCII, such as `ł` on a Polish layout,
still runs the bound chord. On Linux and Windows, bound Alt chords leave the terminal, so shell Alt
bindings on those keys need a rebind. Holding a bound chord runs it once instead of typing the
character.

Shortcuts have their own Settings page, Settings › Shortcuts, with the keymap table, aliases,
conflicts, and global hotkeys. The Layouts page keeps window behavior and saved layouts.

`compozy window open --tiled --edge bottom`, the `insert_edge` field of `window.open` on HTTP/UDS,
and `compozy__window_open` choose which side of the focused window a tiled open lands on. The field
is optional and defaults to the right.

## Migration notes

- **Default chords.** Control+Option+↑/↓ now cycle sessions instead of moving a window to the top or
  bottom edge of its tab; `window.tile.top` and `window.tile.bottom` are unbound by default. Bind
  them again in Settings › Shortcuts or under `[window_manager.shortcuts]`.
- **Your bindings are kept.** `[window_manager.shortcuts]`, every command id, and your overrides are
  unchanged. A stored binding that uses a chord the new defaults also use keeps it; the default
  gives that chord up. An extension's default chord that a new default now uses stops working until
  you bind it.
- **Terminal preset removed.** Its window, tab, and session chords are now the defaults, so Settings
  no longer offers the preset. Its attention (⌥I), tab-jump (⌃⌥1–9), workspace, and desktop chords did not
  become defaults. Values you applied earlier stay in your config and keep working. If you applied
  it, your stored Previous and Next session bindings replace the new defaults, so ⌃⌥↑/↓ do not walk
  sessions; reset those two rows in Settings › Shortcuts to get them.
- **Zoom on macOS.** Zoom in, out, and reset use ⌘ only; ⌃=, ⌃-, and ⌃0 no longer zoom.
- **Moved page.** Shortcuts moved from Settings › Layouts to Settings › Shortcuts
  (`/settings/shortcuts`). An old `/settings/layouts?command=<id>` link opens the Shortcuts page
  focused on that command until v0.9.0.

##### Pin sessions above the session list and choose how far to expand it

You can pin a session to keep it above everything else in the session list. Hover or focus a row
and use the pin button beside `…`, or choose **Pin to top** from the row's `…` menu or context menu.
Pinned sessions appear in a **Pinned** section at the top of the list, below search and above every
project group and folder. The oldest pin comes first. In All projects the section holds pins from
every project; a project's own list shows only its pins.

A pin moves only the session you chose. Its parent, children, siblings and folder stay where they
are, and folder and project counts drop the pinned row. A project whose only visible session is
pinned leaves the list until you unpin it. **Unpin** returns the session to the place it held,
including its spot in a manually ordered folder, and pinning does not change the session's last
activity time. A pin survives stop, archive, Later, reload and daemon restart. Archived and Later
sessions keep a pin mark with **Unpin** and return to Pinned when restored. Subagent sessions and
always-on agent main sessions cannot be pinned. Kanban is unchanged.

From the CLI, `compozy session pin <id>` and `compozy session unpin <id>` set and clear a pin, and
`compozy session list --pinned` lists pinned sessions. `compozy__session_list` gains a `pinned`
filter and returns `pinned_at`. Over HTTP and UDS, `POST` and `DELETE`
`/api/workspaces/{workspace_id}/sessions/{session_id}/pin` pin and unpin a session.

The expand button in the session-list header now opens a menu with three choices:

- **Expand groups** opens folders and project groups and keeps child-session lists folded, so no
  subagent list opens.
- **Expand all** opens everything, as the button did before.
- **Collapse all** folds everything.

The button's label and tooltip show the current choice. A child list you open by hand stays open
under Expand groups, and a search still shows matching child sessions. The Pinned section folds
under Collapse all and opens under both expand choices. The Kanban header keeps its single Collapse
all / Expand all button.

#### Fixes

##### Keep sessions responsive with large MCP catalogs and turn MCP servers off

Sessions stay responsive when your MCP servers expose large tool catalogs. Starting a session no
longer spends its launch budget discovering upstream catalogs: it binds to the catalog CompozyOS
already holds, and a background worker refreshes servers on its own. Idle sessions no longer list
tools again just to renew a cache, and sessions that see the same tools share one copy of the
catalog instead of each keeping its own. A server whose discovery fails keeps its last successful
tools and reports why it failed.

A server with a live `tools/list_changed` subscription refreshes when it reports a change. For a
server without one, CompozyOS runs one shared refresh per server and credential binding while an
authorized session is bound. The interval is at least 60 seconds, or the server's `ttlMs` hint if
that is longer, and two minutes when the server gives no hint. A failed refresh waits the same
interval and keeps the last good catalog. Refreshing stops when the last session using the server
ends. **Check again** still contacts the server immediately.

A stdio server is no longer treated as failing, and restarted, when the caller's own deadline ran
out. CompozyOS now times the server's response after it accepts the call. When a session bind is
slow, the daemon log shows how long each phase took.

You can now turn a configured MCP server off without deleting it. Use the switch on the server's
row in **Settings → MCP servers**, or the CLI:

```bash
compozy mcp disable example --scope workspace --workspace my-project
compozy mcp enable example --scope workspace --workspace my-project
```

The verbs take the same scope selectors as the other `compozy mcp` commands. For a server an
extension provides, pass `--owner extension:<installed-name>`. You can also set `disabled = true` in
a `[[mcp_servers]]` entry in `config.toml`, or `"disabled": true` in an `mcp.json` server object.
Over HTTP and UDS the operation is `PUT /api/settings/mcp-servers/{name}/enabled` with a body such as
`{"enabled":false}`.

An off server keeps its definition, credentials and approval. It contributes no tools, and
CompozyOS skips connecting to it, discovering its tools, checking it and renewing its credentials.
The session's **MCP servers** control lists it as **Off**. Open sessions pick up a change on their
next message. An off server declared in a narrower scope still takes precedence over a server with
the same name in a broader scope, so turning it off does not fall back to the broader one. Servers
with no configured value stay on, so existing configuration keeps working unchanged.

##### Keep MCP OAuth sign-ins working longer

MCP servers that use OAuth stay signed in more reliably.

- **Renewal for client metadata document sign-ins.** After you signed in to a remote MCP server that
  identifies CompozyOS with a client ID metadata document, an expired access token could not be
  renewed even though a refresh token was stored, and the server's tools disappeared. CompozyOS now
  renews these tokens. Existing sign-ins renew in place, with no new login, and Settings no longer
  asks you to sign in again for an expired token that can still renew.
- **Longer-lived grants.** When the authorization server advertises `offline_access` and the client
  allows it, CompozyOS now requests it at sign-in so the server can issue a refresh token. A
  response without a refresh token still signs you in.
- **Renewal before expiry.** CompozyOS renews a token during the last 10% of its lifetime, at most 30
  seconds early, instead of waiting until it expires. During a temporary network or server error it
  keeps using the current token until it actually expires.
- **No endless retries.** When the stored client registration can no longer work, for example an
  expired or missing client secret, CompozyOS stops retrying and asks you to sign in again. Temporary
  network, metadata and storage errors still retry with backoff.
- **Pre-registered OAuth clients.** Some servers that use a pre-registered OAuth client finished
  sign-in but never loaded their tools. CompozyOS now accepts granted scopes separated by commas as
  well as spaces, and accepts the `2025-06-18` protocol revision those servers negotiate over
  Streamable HTTP. When a server rejects the current token, the next check renews it if it can and
  otherwise asks you to sign in.
- **Clearer failures.** A server that cannot be reached now reports the HTTP status, JSON-RPC error
  or network failure in its status instead of a generic message, with credentials redacted. A
  stored credential that cannot be used now shows an authentication reason.

##### Composer answers to clarifications, faster Marketplace installs and more fixes

- **Answer an agent's question from the composer.** When an agent is waiting on a clarification,
  a message typed in the session composer now answers that question and the turn continues. Before,
  the turn stayed waiting until the question timed out. While a question is pending, the composer
  reads "Type here to answer the agent's question". A message with attached files is refused and
  your draft is kept. A question that only accepts one of its listed choices refuses a typed answer
  with a reason instead of dropping it, and you can still answer it by choosing an option.
- **Marketplace installs during refresh.** Opening an install preview no longer waits behind a
  catalog source refresh. Previously a preview could take minutes while sources refreshed.
- **Claude Code plugins in Marketplace.** Marketplace now installs plugins whose
  `.claude-plugin/plugin.json` uses the official Claude Code schema; the installer used to reject
  them. A package with an invalid manifest is now marked as not installable, and its detail page and
  install preview show why.
- **Retryable refusal when MCP tools fail to load.** If a session's MCP tools time out or fail to
  load while a message starts or restarts its runtime, the message is refused as not sent instead of
  failing with a server error. The composer restores your draft and shows "Message not sent", so you
  can send it again.

## 0.7.5 - 2026-11-18

### Bug Fixes

- Make maestro dispatch monitors mandatory and checkable
- Wake always-on mains when provenance children settle (#1786)
- Retain MCP tools through refreshable OAuth expiry (#1789)
- Archive executor children during post-merge cleanup
- Resolve supported defaults for Cursor reasoning (#1793)
- Archive every session bound to a merged worktree during cleanup
- Prevent session window crash when the same image is pasted twice (#1805)
- Normalize remote MCP tool names (#1806)
- Enable Agent Plugin MCP sign-in and secret bindings (#1810)
- Leave an emptied desktop without tabs instead of seeding a New Tab (#1804)
- Restore daemon boot and session authority reads (#1811)

### Performance Improvements

- Stop shell-wide re-renders that pushed tab switches over budget (#1792)
- Reduce steady-state daemon policy and MCP CPU (#1802)

### Testing

- Enforce deterministic tests with landmines lint rules (#1808)

## 0.7.4 - 2026-11-17

### Bug Fixes

- Authorize session orchestration through workspace policy (#1782)
- Resume spawned workers and idle mains after daemon restart (#1783)

### Features

- Redesign MCP connection popovers, panels and dialogs (#1773)

## 0.7.3 - 2026-11-16

### Bug Fixes

- Show reload failures on the closed composer MCP control (#1759)
- Exempt PR-covered issues from the intake watchdog
- Load trusted MCP sidecars before daemon validation (#1768)
- Pass CA trust variables to extension, MCP and hook subprocesses (#1764)
- Settle CompozyOS Loop joins behind an untaken gate route and explain contract failures (#1763)
- Escape only fence characters in check-in source items (#1767)
- Honor runtime providers for read-only triage (#1771)

### Performance Improvements

- Reduce retained-window and dock work on tab switches (#1742)
- Reduce hosted MCP projection and status read overhead (#1774)

## 0.7.2 - 2026-11-15

### Bug Fixes

- Reuse profile scope without loop stream lookups (#1740)
- Retain managed subprocess stdout after exit (#1748)
- Preserve session authority and accepted lifecycle changes (#1745)
- Preserve long Loop gate leases and clean owned processes (#1746)
- Settle deleted subagent children and deliver parent wakes (#1744)
- Make the composer MCP control an icon-only neutral last control (#1757)
- Open Settings when runtime MCP servers have no env or headers (#1756)
- Authenticate daemon GitHub requests and honor rate limits (#1751)

### Performance Improvements

- Stop per-string secret encoding and per-session MCP discovery (#1755)

### Release Notes

#### Fixes

##### Reuse existing GitHub credentials and honor quota deadlines

GitHub update checks, marketplace sources and extension discovery use `GITHUB_TOKEN` from the
daemon environment, then the daemon user's `gh auth token` login for `https://api.github.com`,
then anonymous access. Custom API origins never receive the CLI's github.com credential.
Credentials require HTTPS, with existing local HTTP registries preserved on `127.0.0.1`, `::1`,
or `localhost` at the exact configured origin and port, including publishing. Other HTTP GitHub
API endpoints fail before sending a request and explain how to switch to HTTPS.

Quota failures honor GitHub's retry deadlines, preserve the last good plugin catalog, and explain
how to authenticate or retry. A new login takes effect after the retry deadline or a daemon restart.

##### Reuse the current profile when opening Loop streams

Loop run streams reuse the active or window-pinned profile without starting extra profile lookups when they open or close.

##### Preserve session authority and finish accepted cleanup and layout changes

Legacy sessions belonging to delegated always-on instances again retain their own tool and MCP
server restrictions after upgrading. Corrected catalog permission intent also applies when a
development build wrote stale intent markers into a session's metadata.

Deleting stopped history whose metadata is missing now removes its event database and attachments,
with the same owner checks and recoverable staging as normal deletion. Subagent cancellation finishes
its accepted settlement after a client disconnects. Failed roster removal leaves a terminal row that
can be deleted again even after its removal deadline expires. Archived cleanup bounds individual
deletions, including lifecycle-lock admission, and stops cached child
activity atomically. Raw session streams end on a replayed stop and fall back to polling after a failed
gap read.

Accepted layout replacements, migration actions, layout profile writes and client changes now survive
client disconnection within a bounded lifetime. Workspace checks and revision/version conflicts still
apply. Automation detail stays in its loading state while its window acquires live data, subagent
pages avoid duplicate rows, and removing an inspected subagent elsewhere closes its drawer after
confirmation for the current selection.
`compozy daemon stop` recognizes recycled process IDs. Automation waits and batch worktree removal
honor the configured client request budget.

### Migration

Migration 00204 appends a permission-intent correction; shipped 00202 and 00203 remain unchanged.
Stored lists and ancestor ceilings are retained. The original second-resolution 00202 cutoff is
preserved: rows in its ambiguous fractional second are not widened automatically. An affected user
can explicitly re-grant tool or MCP access to that session. Malformed historical permission JSON still
requires diagnosis rather than silently skipping shipped integrity failures.

## 0.7.1 - 2026-11-15

### Bug Fixes

- Re-check a stale needs_login provider after a verified usage collection (#1697)
- Cap reasoning effort levels to the model profile (#1704)
- Stop reporting a deleted child session as working (#1693)
- Keep the Archived and Later session list views when opening a session (#1707)
- Show the session's agent avatar on session tabs (#1710)
- Stop E2E leak checks from matching Vite asset hashes (#1714)
- List unfoldered sessions beside folders in Archived and Later (#1718)
- Stop counting deleted subagent children as working (#1711)
- Open transcript terminals bound to their project and never trap their window (#1719)
- Keep session paging below the last row in folder lists (#1731)
- Bound automation initialization retries without orphan sessions (#1730)
- Bound session query quiescence before deletion
- Show active child sessions and subagents first in the session list
- Retry an unconfirmed ACP reasoning effort before failing the bind (#1681)
- Preserve concurrent ACP configuration confirmations
- Resolve live User MCP policy without a project lookup
- Let daemon boot with archived sessions missing from disk
- Wait for the model catalog before rejecting a model pin (#1689)
- Ignore redundant ACP mode notifications
- Settle failed subagent delegations and reconcile orphans at boot (#1686)
- Preserve parent wakes after recovery cancellation
- Preserve the final ACP confirmation window
- Stop the child session when a subagent is canceled (#1688)
- Wait for daemon process exit before cleaning SSH homes (#1726)
- Cancel descendants below terminal delegated sessions
- Host the rail delete confirmation at the shell (#1703)
- Preserve same-workspace instance permission intent
- Finish subagent roster deletion after caller disconnects
- Close the deleted subagent drawer after confirmation
- Avoid authority warnings for canceled session reads
- Complete subagent deletion test payloads
- Format hosted protocol fixture
- Target pending focus in window layout commands
- Preserve native tools for provenance sessions
- Retain live streams across reordered event publication
- Prevent project configuration from granting MCP consent
- Authorize extension replacement across attachment profiles
- Retry automation startup failures before provider acceptance
- Preserve session tool access when upgrading from v0.7.0
- Settle empty subagent wakes after deleting results
- Delete retained sessions with missing history files
- Preserve released subagent CLI error exits
- Narrow default spawn tools to parent authority
- Keep session deletion within source conventions
- Format subagent CLI compatibility coverage
- Correct formatting in release fixes
- Preserve stricter workspace tool policies
- Retain valid lineage in deletion identity fixture
- Retain legacy delegated instance permission ceilings
- Prepare catalog executable before timed E2E journeys
- Keep E2E lane preparation within function size limits
- Preserve unknown agent errors for stale derive previews
- Finish accepted layout changes after client disconnects

### Features

- Clean up archived session history in bulk (#1717) (#1721)
- Make MCP servers and extensions usable in open CompozyOS sessions on the next message (#1725)
- Make the client request budget configurable (#1687)
- Delete delegated subagents from their row menu (#1705)
- Replace an installed extension on install (#1692)

### Performance Improvements

- Remove idle shell subscriptions from tab switching (#1701)
- Settle the retained-window live-data lease so tab switches stop rewiring apps (#1729)
- Avoid forced layout in the Tasks toolbar

### Refactoring

- Load session dialogs through the public barrel

### Testing

- Assert Markdown Preview default in Files E2E-002 (#1699)
- Cover automation startup discard policy per attempt
- Cover CLI timeout rejection through the default loader
- Compose MCP authority and consent in integration fixtures
- Use typed external policy values in User resolver contract
- Include deleted subagents in queued wake fixtures
- Give hosted protocol scenarios one MCP client owner
- Cover active subagents and settled branch paging
- Settle MCP summary before derivation source fences
- Align CLI timeout coverage with Go conventions
- Complete MCP authority integration fixture wiring
- Bind focus intent to the controller fixture
- Capture peer convergence CPU profiles for release diagnosis
- Isolate remaining MCP integration fixtures
- Capture remaining switch CPU work in CI
- Retain provider configuration and resumed MCP launches
- Establish restored automation tab selection
- Expose consent projection failures in CI
- Persist daemon policy integration agents
- Retain switch profiles from passing CI samples
- Preserve hosted client cleanup and stopped session recovery
- Isolate the closed bridge port probe
- Remove temporary release CPU profiling
- Subscribe the consent client to catalog changes
- Profile remaining peer convergence work
- Remove temporary peer convergence profiling
- Format session upgrade regression coverage
- Wrap upgrade migration fixture queries
- Upgrade permission intent fixtures through the migration stream
- Align peer convergence profiles with long tasks
- Start peer profiling before convergence warmup
- Reuse permission intent migration prefix fixture
- Wait for persisted terminal approval decisions

### Release Notes

#### Features

##### MCP servers and extensions work in open sessions from the next message

Adding, enabling or signing in to an MCP server, or installing or enabling an extension, now makes
its tools callable in the sessions you already have open, from your next message. You no longer stop,
resume or fork a session to pick up a server, and forks, continued sessions and child sessions follow
the current server set too. Removing, disabling or signing out withdraws the tools on the next call.
When a runtime can't refresh its tool list by itself, CompozyOS reloads it once before your message,
keeps the conversation, and records one quiet "MCP servers updated" line in the transcript. If the
runtime can't start, the message is not sent and goes back to the composer; send it again to retry.

Each session shows which servers it can use. The new **MCP** control in the composer, `compozy
session mcp <id>` and the `compozy__session_mcp_list` native tool list every configured server with
its state (Ready, Applies on your next message, Needs sign-in, Waiting for approval, Couldn't connect,
Not available in this session) and the action that fixes it.

**Runtime MCP servers.** Settings → MCP servers and Marketplace → MCPs now also list, read-only, the MCP
servers each coding agent CLI loads from its own files (Claude Code, Codex, Gemini CLI, OpenCode, Kimi
CLI, Qwen Code, GitHub Copilot CLI, Cursor Agent, Antigravity and Pi), grouped by runtime. CompozyOS
only reads those files: it never edits them, runs the runtime, connects to the servers or reads a
keychain. **Copy to CompozyOS** (`compozy mcp import <runtime>/<server>`) turns a runtime server into a
CompozyOS server, storing its values as Vault secrets. The new `[providers.<id>] runtime_mcp = "off"`
setting, also a switch in Settings, stops Claude Code, GitHub Copilot CLI or Qwen Code from loading
their own servers in CompozyOS sessions, from each session's next message.

New CLI verbs `compozy mcp list`, `compozy mcp allow`, `compozy mcp import` and `compozy session mcp`,
native tools `compozy__mcp_list`, `compozy__mcp_allow`, `compozy__mcp_import` and
`compozy__session_mcp_list`, and the matching HTTP/UDS routes are additive.

## Migration notes

- **Project MCP servers need approval.** A server declared in a project's files
  (`.compozy/mcp.json`, the project's `config.toml`, `.compozy/profiles/<name>/…`, or an agent or skill
  folder inside the project) now waits for your approval, bound to its exact definition, before any
  session can call it. Allow it with **Allow** in Settings or the session's MCP control, or
  `compozy mcp allow <server> --workspace <project>`. Editing the definition asks again. Servers you
  add through CompozyOS, servers in your own `~/.compozy` files and servers of enabled extensions need
  no approval.
- **Unapproved project servers no longer start.** Before this release, CompozyOS could start an
  unapproved project stdio server during tool discovery or a Settings status probe. A server waiting
  for approval is now never started, connected to or signed in to.
- **`external_default = "ask"` is stricter for project servers.** `tools.policy.external_default` keeps
  its values and default, but now applies only to servers without your consent. With `ask`, an
  unapproved project server used to be callable after a per-call prompt; it now waits for approval and
  is never started. Servers with consent still prompt on each call under `ask`. `enabled` still admits
  project servers without approval.
- **`external_default = "disabled"` no longer blocks servers you set up yourself.** With `disabled`
  (the default), only project servers waiting for approval stay blocked. Servers you add through
  CompozyOS, servers in your own `~/.compozy` files, servers of enabled extensions and project servers
  you allowed are now callable. If you relied on `disabled` to block every external MCP server,
  disable or remove the servers you don't want sessions to use.
- **Spawned sessions inherit the parent's MCP servers and tools by default.** A child session or
  subagent spawned without an explicit MCP server or tool list now follows its parent's current
  servers and tools instead of starting with none. It never gets more than its parent. To keep a child
  narrower, name its MCP servers and tools when you spawn it.
- **Session MCP limits are stored as intent.** Stored sessions and always-on instance ceilings are
  upgraded in place by an automatic database migration that records whether each one follows the
  current server set or keeps an explicit list. Nothing is lost, and archived sessions and stopped
  instances are covered. Rows written by an older binary during a downgrade window are still read
  correctly by a compatibility decoder in this release and the next one; that decoder is removed in
  the release after next. Upgrade through this release (or the next) before skipping further ahead
  with a database an older binary wrote to after this upgrade.
- **Existing v0.7.0 sessions keep their access.** The corrective migration also covers databases that
  already applied the initial intent backfill in a development build. Empty provenance policies and
  older root budgets without materialization flags follow the current native, extension and MCP
  catalog. Forks, continued sessions and recovery sessions refresh their native tools too. Spawned
  and coordinator limits, explicit `allowed_tools` profiles, ancestor ceilings and lists authored
  after the intent upgrade remain enforced. After upgrade, legacy descendants without a spawn
  marker may gain access to additional tools and servers within their always-on instance's ceiling.
  Delegated sessions never exceed their instance ceiling.
- The public lineage `permission_policy.mcp_servers` now reports the session's effective server list.

#### Fixes

##### Automation backoff retries unaccepted provider startup failures

`retry.strategy = "backoff"` again retries ACP startup, process-exit, handshake, and protocol
failures before session acceptance, including a crash at spawn, package preparation failure, or
`session/new` error. The existing retry count and delay apply, including to repeated typed startup
configuration failures. A provider that already accepted the session is never started again by a
startup retry. Cancellation, authentication failures, errors without an ACP startup classification
(such as agent-definition validation), and cleanup that retains ownership stay terminal. Exhausted
retries preserve the final failed session and diagnostics.

##### Delete archived history whose session files are missing

Archived sessions retained after their files disappear can now be deleted explicitly or through archived history cleanup. Cleanup reports a deletion only when the catalog entry was removed or confirmed already gone.

##### Extension replacement respects profile ownership before publication

An agent can replace a local extension only when every installation belongs to its workspace and
its own profile or all profiles. An attachment in another profile requires operator authority.
Replacement also resolves the selected installation before staging, so a denied or missing target
never temporarily publishes candidate code to another installation.

##### Keep layout changes when the page reloads

Tab pins and other accepted layout changes now finish saving when the page reloads immediately after the change.

##### Project configuration cannot grant MCP consent to itself

Security change: workspace and workspace-profile configuration can only restrict inherited external
tool policy. `tools.policy.external_default` keeps the stricter value (`disabled` before `ask` before
`enabled`), and `trusted_sources` retains only entries already trusted by the preceding layer.
Omitting the trust list inherits it; an empty list removes all trust. Attempted project grants are
ignored with one warning per daemon process. Put intentional grants in user or personal profile
config. Project files and existing explicit server approvals are preserved.

##### Narrow inherited child tools to the parent agent's permissions

Spawning a less restricted child agent with default inheritance now narrows any broader effective tool set to the parent's permissions. Explicit requests for tools outside the parent's permissions are still refused.

##### Preserve subagent CLI error compatibility

`compozy session subagents` list, show and cancel keep the v0.7.0 exit code 1 for daemon errors and print each error once, including when a workspace is selected explicitly.

##### Keep subagent completion wakes flowing after deletion

Deleting the only result in a queued subagent completion now cancels the empty wake completely, so later subagents can still wake their parent.

## 0.7.0 - 2026-11-14

### Bug Fixes

- Download the recorded desktop release when the update feed is unreachable (#1643)
- Keep continued child sessions in their parent's session tree (#1647)
- Read the Claude Keychain login past a stale macOS credential file (#1648)
- Promote synthetic wakes with live ACP defaults (#1650)
- Count only closing PR references as issue-triage coverage
- Repair the three web unit tests red on main after tabs and splits (#1672)
- Reopen a window beside its former nested split branch (#1670)
- Bound the composer terminal quote with inner scroll and collapse (#1684)
- Acknowledge layout upgrade notices atomically and toast them once (#1671)
- Make worktree removal responsive and recoverable (#1668)
- Keep pane scroll positions across more tab and split moves (#1674)
- Keep unsaved agent edits when a window command takes the editor away (#1676)
- Resolve native tool supervision follow-ups (#1679)
- Coalesce seam key repeat, admit tab-wide balance by fit, keep drags through own commands (#1675)
- Settle the window-manager follow-ups from the tabs-and-splits delivery (#1677)
- Keep one history entry per open-or-focus and carry the keyboard with own focus changes (#1678)

### Features

- Add a Move under parent picker for session organization (#1646)
- Group CompozyOS menus into submenus with List and Kanban parity (#1652)
- Replace floating windows with tabs and splits in the CompozyOS window manager (#1640)
- **BREAKING:** replace floating windows with tabs and splits in the CompozyOS window manager (#1640)
- Swap split windows from the Window menu, the palette, and shortcuts (#1673)
- Preview Markdown, tables, HTML, notebooks, PDF and media in the CompozyOS Files viewer (#1694)

### Performance Improvements

- Reuse the session writer's transcript encode buffer across appends (#1634)
- Read only triage rows in the periodic triage session sweep (#1636)
- Reload skill watcher config only after its files change (#1627)
- Share hosted MCP projection discovery across session streams (#1629)
- Keep tab clicks outside drag geometry and isolate retained tabs (#1685)

### Testing

- Isolate the telemetry benchmark receiver process (#1639)
- Assert exact agent terminal window identity in E2E and fix helper fallback (#1669)
- Synchronize flaky runtime and browser assertions (#1662)
- Drive the webhook Copy submenu from the keyboard (#1683)
- Assert the unsaved guard dialog contract after Keep editing cancels a Discard (#1691)

### Release Notes

#### Breaking Changes

##### Windows are now tabs and splits

The CompozyOS window manager is now as simple as a browser. Each desktop has one tab bar, a tab holds one window or several windows split side by side, and a window only opens or closes. Floating windows, minimize, zoom, snapping and tabs inside a pane are gone, and with them the windows that could get hidden, overlap or end up off-screen.

- **Tab bar.** Open, close, reorder, pin and reopen tabs the way you do in a browser. Tabs shrink to fit, then scroll with a list of the ones that do not fit. The bar is one keyboard stop: Left, Right, Home and End move between tabs. Right-click a tab for **Pin tab**, **Move left** / **Move right**, **Split with ▸**, **Arrange ▸**, **Move to desktop ▸** and the close set (**Close tab**, **Close other tabs**, **Close tabs to the right**, **Close tabs to the left**, **Close all tabs**), which skips pinned tabs.
- **Splits by drag.** Drag a tab down onto a window and drop it on the side you want. Near the outer edge of the work area the drop covers the whole edge. Drag a window by its header to move it inside the tab, or hold Shift to swap two windows.
- **Resize at the seams only.** Drag the line between two windows, or focus it and use the arrow keys; double-click it to make both sides equal. **Arrange ▸** offers **Main and stack**, **Columns**, **Grid** and **Balance sizes**.
- **Move to new tab replaces maximize.** A window in a split has **Move to new tab** in its header and in the Window menu, or you can drag its header up onto the tab bar.
- **Desktops.** The desktops overview lists each desktop's tabs, reorders desktops by drag, takes tabs dropped on a card and closes a desktop in place after you choose where its tabs go. The desktop dots in the top bar have a menu (**Rename**, **Move left**, **Move right**, **Close desktop**, **New desktop**) and accept a dragged tab. Moving a tab to another desktop leaves you on the desktop you are on. A desktop that holds only New tab placeholders counts as empty, so `compozy desktop delete` removes it without `--destination`.
- **Each screen keeps its own active tab.** Two browsers or app windows on one workspace each have their own active tab, so switching tabs in one never moves the other.
- **Settings › Layouts** edits a saved layout as desktops, their tabs and the splits inside each tab, and imports layouts saved by earlier versions.
- **Agents and scripts** split, unsplit and move with `compozy window move` and `compozy__window_move` (new `--placement tab` and `--tab` / `target_tab_id`), reorder tabs with the new `compozy window reorder`, close with the new scopes `left` and `all`, balance a whole tab with `layout balance --tab`, and get the hook events `window_manager.tab.split`, `window_manager.tab.unsplit` and `window_manager.tab.activated`.

## Migration notes

**Your layout is converted once, on the first start of v0.7.0.** No window, route, navigation history or desktop is lost:

- Tiled windows keep their splits and become tabs. Windows that shared one pane as tabs become adjacent tabs, with the active one in place.
- Floating windows, floating tab groups and minimized windows become tabs after the tiled ones.
- Windows snapped side by side become one split tab when they line up; otherwise each becomes its own tab.
- A window that was zoomed onto its own desktop returns, as its own tab, to the desktop it came from.

**What the upgrade discards:** the positions and sizes of floating windows, island frames, the minimized and zoomed state, the saved spot a minimized or zoomed window would have returned to, the grouping of several tabs inside one pane, the pin of a window that ends up inside a split (a pinned window that becomes its own tab stays pinned), the desktops that zoom created, and undo/redo history.

The notification bell tells you what happened with **Your windows are now tabs** and the number of floating and minimized windows that became tabs, and a toast shows it once. Marking it read once clears it in every window. Agents and scripts read the same status with `compozy layout migration status` (or `migration` in `compozy layout get` and `compozy__layout_get`) and dismiss it with `compozy layout migration ack`.

**If the conversion fails, nothing is lost.** CompozyOS keeps your previous layout exactly as it was stored, opens the workspace on a desktop with one New tab window so you can keep working, and shows **We could not move your layout to tabs** with **Retry** and **Dismiss** (dismissing keeps the saved copy). `compozy layout migration retry` runs the conversion again; it is refused when you changed the layout after the failure, and `--replace` replaces your current layout with the converted one. In the app the notice then offers **Replace current layout**, which asks you to confirm and does the same. The saved copy is kept until a retry succeeds. After a successful conversion the saved copy is removed when you first start v0.8.0. Earlier saved copies set aside by a later upgrade (see below) follow the conversion they belonged to: a copy from a successful conversion is also removed when you first start v0.8.0, and a copy from a failed conversion is kept until you delete its workspace or profile.

**Saved layout profiles and extension layouts** are converted too. Saved profiles are rewritten to layout document version 6 at the first start. Layout documents of version 4 and 5 keep loading everywhere (`compozy layout apply`, `layout validate`, `layout-profile put`, extension `window_layouts`) for good; `compozy layout export` always writes version 6.

**Do not downgrade to v0.6 after upgrading.** v0.6 cannot read a converted layout: it deletes it and opens the workspace on a default desktop, and it rejects saved profiles of version 6 as an unsupported version. The original v0.6 layout is still stored, but v0.6 does not restore it, and upgrading again converts whatever layout you used on v0.6 instead. Nothing stored is lost on the way back up, even when the first conversion failed: if the layout you used on v0.6 differs from the saved copy, the earlier copy is set aside, unchanged, in the same write that saves the new one, and the migration status counts the copies kept in `superseded_backups`. **Retry**, **Dismiss** and `compozy layout migration retry [--replace]` then act on the newest saved copy. If keeping the extra copy would exceed the workspace's storage quota, nothing is changed: every stored layout and copy stays as it was, that workspace's layout answers `window_manager_unavailable` with the diagnostic `snapshot_key_quota`, and CompozyOS keeps serving the other workspaces. If you must go back, export your layouts first with `compozy layout export`.

A layout saved by a newer CompozyOS (layout version 7 or later) is left untouched and is not converted: that workspace's layout answers `window_manager_unavailable` until you run the newer version again. CompozyOS still starts, logs the skipped workspace (`window_manager.partition_reconciliation_skipped`), and serves every other workspace. The same holds for a layout whose upgrade was refused by the storage quota: it is retried on every load, changes nothing while the quota is exceeded, and answers `window_manager_unavailable` with the diagnostic `snapshot_key_quota`. Two cleanups that touch every stored layout clean every layout CompozyOS can use but cannot finish while a layout it cannot read or cannot write (either case) is stored: deleting a session succeeds and removes its windows from every usable layout, and the rest is retried in the background (logged as `session: retained deletion tombstone for window reconciliation retry`); removing a workspace deletes that workspace's own layouts first, whatever their state, then cleans every other usable layout and fails with an internal error (HTTP 500) naming the unusable layout of another workspace, and completes when you repeat it once that layout is usable again.

**Retired surfaces keep working until v0.8.0** and say what to use instead where they are used. Retired commands, command IDs and command fields answer with a `deprecations` entry (`code`, `surface`, `replacement`, `removal_release: "v0.8.0"`, `message`) in the result, which the CLI prints as one `warning:` line on stderr. Retired `config.toml` keys warn once when the configuration loads, retired shortcut bindings are logged as deprecated and marked retired in Settings, and `compozy hooks list` warns about hooks on retired events. Settings API fields and result fields that are now always empty carry no warning in the response; the OpenAPI document marks them deprecated.

| Retired                                                                                                                                                                                                                  | Until v0.8.0                                                                                     | Use instead                                                                                                |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| `compozy window float`, `compozy__window_float`, command `window.toggle_floating`                                                                                                                                        | Does nothing                                                                                     | `window move --placement tab`                                                                              |
| `compozy window zoom`, `compozy__window_zoom`, `window.zoom`                                                                                                                                                             | Does nothing                                                                                     | `window move --placement tab`                                                                              |
| `compozy window resize`, `compozy__window_resize`, `window.resize`                                                                                                                                                       | Does nothing                                                                                     | `layout resize`                                                                                            |
| `compozy layout frame-resize`, `compozy__layout_frame_resize`, `layout.frame_resize`                                                                                                                                     | Does nothing                                                                                     | `layout resize`                                                                                            |
| `compozy window group`, `compozy__window_group`, `window.stack.group`                                                                                                                                                    | Each window becomes a tab after the target                                                       | `window move --placement tab`                                                                              |
| Command IDs `window.stack.reorder`, `window.stack.set_active`                                                                                                                                                            | Aliases                                                                                          | `window.tab.reorder`, `window.tab.activate`                                                                |
| `window open --floating`, `--rect`, `--restore` (`floating`, `floating_rect`, `restore_window_id`)                                                                                                                       | Opens a tab; ignored; activates that window's tab                                                | `window open`, `window activate`                                                                           |
| `window close --minimize` (`minimize`)                                                                                                                                                                                   | Does nothing: the window stays open                                                              | `window close`                                                                                             |
| `window move --placement floating`, `--rect`                                                                                                                                                                             | Treated as `--placement tab`; ignored                                                            | `window move --placement tab`                                                                              |
| `layout arrange --arrangement stack`, `--frame`, `--group`, `--keep-frames`                                                                                                                                              | Adjacent tabs; ignored                                                                           | `layout arrange`                                                                                           |
| `layout balance --group` (`group_id`)                                                                                                                                                                                    | Alias of `--tab`                                                                                 | `layout balance --tab`                                                                                     |
| `window group --insert-index` (`insert_index`)                                                                                                                                                                           | Ignored, with no deprecation of its own: the command reports only its `window.stack.group` entry | `window move --placement tab` (the entry's replacement), then `window reorder --index` to position the tab |
| `window.move` with an empty or missing `placement` over HTTP/UDS or `compozy__window_move`                                                                                                                               | Treated as `tab`, with the deprecation `window.move.placement=empty`                             | `"placement": "tab"`                                                                                       |
| Palette command IDs `window.minimize`, `window.zoom`, `window.toggle_floating`, `window.merge_all`, `window.tab.detach`, `window.resize`, `layout.frame_resize`, `window.stack.group`                                    | Still invocable as no-ops (`applied: false` with a deprecation); no longer listed                | The live command for the action                                                                            |
| Settings API `GET`/`PATCH /api/settings/window-manager` fields `raise_on_focus`, `drag_away_policy`, `group_move_modifier`, `snap`, `bindings`, and `new_window_policy: "floating"`                                      | Returned with fixed values; ignored on save                                                      | Omit them                                                                                                  |
| `compozy__window_list` `include_minimized`                                                                                                                                                                               | Ignored: every window is listed                                                                  | —                                                                                                          |
| `changes.group_ids`, `stack_grouped`, `stack_ungrouped`; client `stack_active`; `palette_context.window_floating`, `window_stacked`                                                                                      | Always empty or `false`; `window_stacked` mirrors `window_in_split`                              | `tab_ids`, `tab_split`, `tab_unsplit`, `active_tab`, `window_in_split`                                     |
| Hook `window_manager.stack.activated`                                                                                                                                                                                    | Fires together with `tab.activated`                                                              | `window_manager.tab.activated`                                                                             |
| `config.toml` `[window_manager]` `raise_on_focus`, `drag_away_policy`, `group_move_modifier`, `snap.*`, `bindings.top_center`, `bindings.bottom_center`                                                                  | Ignored with one warning                                                                         | Remove the key                                                                                             |
| `new_window_policy = "floating"`                                                                                                                                                                                         | Loads as `"tab"` with a warning                                                                  | `"tab"` or `"beside_focus"`                                                                                |
| Shortcut IDs `window.minimize`, `window.zoom`, `window.toggle_floating`, `window.tile.top-left`, `window.tile.top-right`, `window.tile.bottom-left`, `window.tile.bottom-right`, `window.merge_all`, `window.tab.detach` | Load and do nothing; Settings marks them retired                                                 | Remove the binding; `window.unsplit` replaces `window.tab.detach`                                          |

`window.tile.left`, `right`, `top` and `bottom` now move the focused window to that edge of its tab. The new shortcuts `window.unsplit` (**Move to new tab**), `window.tab.move_left` and `window.tab.move_right` are unbound by default. `compozy window move` now defaults to `--placement tab` instead of `floating`. `compozy window swap` and `compozy__window_swap` swap two windows of the same tab; other pairs are rejected with `window_manager_invalid_command`.

**Accepted breaks, with no compatibility window:**

- Results that contain the layout have a new shape with no version 5 form, because version 5 cannot describe a tab bar of splits: the snapshot (`version: 6`, `desktops[].tabs[]` each with a split tree, `windows[].tab_id`), desktops, windows, layout documents and closed entries, wherever they are returned — HTTP/UDS snapshots and command results, the window-manager stream, `compozy__layout_get`, `compozy__desktop_list`, `compozy__window_list`, CLI JSON output and the generated SDK types. Client views report `active_tab` instead of `stack_active`. `compozy window list` shows `TAB`, `TAB INDEX`, `ACTIVE`, `PINNED` and `MEMBERS`, and its JSON rows carry `tab_id` and `tab_index` instead of `stack_id` and `member_order`.
- The hook events `window_manager.stack.grouped` and `window_manager.stack.ungrouped` have no equivalent. Hooks that subscribe to them still load until v0.8.0, never fire, and `compozy hooks list` warns about them. Use `window_manager.tab.split` and `window_manager.tab.unsplit`.

#### Features

##### Choose a parent for a session from its menu or the command palette

Nesting a session under another used to need a drag, or a submenu that listed only the sessions already loaded in the sidebar.

- **Move under….** A session's row menu and right-click menu open a parent picker that searches the project's sessions by title or agent. Arrow keys and Enter choose the new parent, and the confirmation offers Undo.
- **From the command palette.** With a session window focused, type `move` or `parent` and choose "Move under another session…" to open the same picker.
- **Back to the top level.** On a nested session, the picker offers Make top-level, as the row menu does.
- **Continued and forked sessions stay put.** Their picker explains that they stay linked to the session they came from instead of listing parents. The daemon's refusal now says the same.

##### Swap two windows of a split from the Window menu, the palette, or a shortcut

Two windows of a split could trade places only by dragging one header onto the other with Shift held.

- **Window › Swap.** With a window in a split focused, **Swap ▸** lists **Left**, **Right**, **Up** and **Down** for each side that has a neighbour. The focused window trades places with that neighbour and keeps focus.
- **From the command palette.** Type `swap` and choose **Swap left**, **Swap right**, **Swap up** or **Swap down**. A side with no window does nothing; swaps never wrap around.
- **Your own shortcut.** The four commands (`window.swap.left`, `.right`, `.up`, `.down`) ship unbound. Assign a chord in Settings › Shortcuts. Existing shortcut settings load unchanged.
- **One undo step.** Layout undo puts both windows back.

#### Fixes

##### Claude usage reads the macOS Keychain login past a stale credential file

On macOS, an expired, malformed or unscoped `.credentials.json` left in Claude Code's
config directory no longer reports Claude usage as signed out while Claude Code is
logged in through the Keychain. With Keychain access allowed, CompozyOS reads the
Keychain login through its existing silent, cached path; without consent it asks for
Keychain access instead of asking you to log in again. A usable credential file still
takes precedence and never triggers a Keychain read. Linux and Windows are unchanged.

Migration notes: no action needed. Existing consent settings and credential stores
are preserved.

##### Large terminal quotes in the composer stay a bounded size

Sending a large terminal selection to a conversation no longer fills the screen. The quote in the composer has a bounded height with its own scroll, keeps the terminal's line breaks and spacing, and can be collapsed with its chevron; quotes longer than 12 lines start collapsed. The composer input and controls stay visible on desktop and phone-width windows.

Migration notes: no action needed.

##### Continued child sessions stay under their parent in the session list

Continuing a child session no longer moves the new session to the top of the session list. When an orchestrator continues a worker, for example after a daemon restart stopped it, the continuation now appears in the orchestrator's thread next to the session it continues. This also holds when a session is continued more than once. Continuations of top-level sessions and forks still show as top-level sessions, and the continued session still names its source as "Continued from".

Only placement in the list changes. Permissions, lifecycle and child counts work as before: a continuation is not counted as one of the parent's children and does not stop when the parent stops. Session list and detail reads now include `tree_parent_session_id`, the parent a continuation is listed under. Sessions continued before this release move under their parent the next time the list loads; no migration is needed.

##### Desktop app updates download on networks that block the update feed

When the desktop app cannot reach its update feed, it now downloads the release the daemon already selected straight from the GitHub release and verifies it against the release's signed checksum. A failed update now says which network error stopped the download, such as `net::ERR_CONNECTION_CLOSED`, instead of "The app update could not be installed."

Migration notes: the fix ships in the updater itself. If updating from 0.6.0, 0.6.1, or 0.6.2 keeps failing with a connection error, download this release once from the GitHub release page and install it manually; later updates use the fallback automatically.

##### Hosted MCP sessions share tool discovery

CompozyOS reuses MCP tool discovery across open sessions with the same provider listing scope during each refresh window, reducing repeated discovery and descriptor processing. Sessions retain their own tool permissions and availability checks, and separate workspaces and profiles keep separate listings. Catalog changes retain the existing refresh bound.

##### The layout upgrade notice reads atomically and toasts once

Marking the "Your windows are now tabs" bell notice read now records every listed
upgrade together before updating the stored layouts, so a failure no longer leaves
the bell partly read; if updating a stored layout fails, the next bell read
finishes it. Upgrades over several projects
show one toast naming them instead of one identical toast each, and an upgrade that
was already announced does not toast again after a reload.

Migration notes: no action needed.

##### Native tool supervision follow-ups

Native tools and subagent supervision handle several edge cases more reliably. One failed native-result row no longer stops other replay work. A failed MCP discovery attempt is retried by peers instead of being shared as a complete tool list, while healthy tools stay available. Monitors on child sessions no longer depend on whether you viewed the child. Scheduler and harness heartbeat wakes use the agent's current heartbeat policy. A native approval that expires is reported as `approval_timed_out` with guidance to ask again, instead of looking like an explicit rejection.

Migration notes: no action needed.

##### Panes keep their scroll position across more tab and split moves

Moving a window between tabs and splits keeps your place more reliably. A session
transcript returns to the same text after a tab switch or a width change and no longer
drifts forward once shown; a turn that started while its tab was hidden is shown when you
come back. Lists such as the Files tree keep their offset after a tab drag into a split,
a list beside a detail keeps its offset after a later move, and a list that an in-window
navigation sends to the top right after a tab switch stays at the top. Moving a shown
window into a new tab with `compozy window move --placement tab` keeps its pane open
instead of reloading it.

Migration notes: no action needed.

##### Reopening a window closed beside a nested split restores the whole branch

Reopen closed tab (⌘⇧T) now brings back a window that was closed beside a nested split in its
original slot and share: with A on the left and B over C on the right, closing and reopening A
returns it as the left column beside the B/C branch instead of squeezing it next to B. When the
branch's windows no longer sit together, the window returns beside its former neighbor as before.

Migration notes: no action needed. Windows closed before this release reopen with the previous
single-neighbor behavior.

##### Responsive worktree removal with batch previews

Registered worktrees now leave the active checkout path before a paced background worker deletes their files. Large dependency trees no longer hold the repository lock throughout file deletion. Cleanup pauses during CPU pressure, resumes leftovers on startup and falls back to synchronous removal when staging cannot rename the checkout.

The worktree removal CLI, native tool and HTTP/UDS API accept batches with per-target outcomes and a `dry_run` risk preview. Existing single-target request and response shapes are preserved. Failed fenced reads restore the original record, and repeating removal reconciles abandoned `removing` records without restarting the daemon.

Migration notes: no action needed. Background cleanup may retain staged bytes under the managed worktrees root until CPU pressure subsides.

Collection rediscovers profile-specific roots after restart and only empties CompozyOS-owned trash. Existing trash folders stay untouched, submodule checkouts retain Git's synchronous safety checks, and CLI batch timeouts scale with the number of targets.

Interrupted staging now restores verified checkout bytes before retrying safety checks. Failed restores keep the removal fence and preserve staged changes across retries and daemon recovery.

After staged safety checks succeed, CompozyOS durably records removal approval before clearing Git registration. Recovery uses that approval to finish an interrupted state write without restoring a broken checkout. External Git pruning alone never authorizes deletion of refused staged changes.

Configured worktrees roots reached through directory symlinks support staged removal, recovery and clean rollback without stranding the checkout. Literal percent signs and Unicode directory names remain unchanged when resolving those roots.

##### Seam resizing stops with the key and Balance sizes never collapses a split

Holding an arrow key on a split seam against a slow daemon no longer keeps resizing after the key is released: the steps that wait behind a resize in flight on that seam are sent as one resize. Balance sizes for a whole tab (tab menu, Window › Arrange, command palette) now applies the same fit check as double-clicking a seam: it evens only the splits that can be evened together without showing a split one window at a time. A balance or move made by the same window during a seam drag re-bases the drag instead of cancelling it, the seam's limit state appears with the frame that reaches the clamp, and queued seam input deadlines use a monotonic clock.

Migration notes: no action needed.

##### Idle skill watcher polls use less CPU

CompozyOS reuses workspace and profile skill settings while their configuration files stay unchanged, reducing idle daemon CPU use with many workspaces. Configuration edits, including file creation and deletion, still take effect on the next skill watcher poll.

Migration notes: no action needed.

##### Synthetic wakes reach long turns with provider defaults

CompozyOS promotes queued session replies, monitor wakes, and child completion wakes into long-running turns even when the provider adds ACP defaults to the live runtime. Inputs with an explicit different runtime still wait for their own turn, and debug logs identify runtime-mismatch skips without exposing runtime values.

Migration notes: no action needed.

##### Lower memory allocation while streaming long agent turns

CompozyOS reuses each session writer's transcript encoding buffer, reducing allocation pressure while long, tool-heavy agent turns stream. Transcript contents and write durability stay unchanged, and oversized buffers are released after both successful and failed encodes.

##### Lower background session maintenance overhead

CompozyOS now reads only triage sessions during periodic triage cleanup, reducing background CPU and metadata-cache pressure for large session histories. Deleted session metadata is evicted without waiting for a full session listing, including when a metadata read overlaps deletion. Archive and retention behavior stays unchanged.

##### Agent editors ask before a window command discards unsaved edits

Unsaved edits in the agent editors (Instructions, Heartbeat, Memory, the authored SOUL and HEARTBEAT files, Permissions and the Tools panel) are no longer lost when the window manager takes the editor away. Closing the window or tab with Cmd+W, a close from the menu, or a bulk close now asks first; a bulk close asks once for every affected window. Navigation started from outside the window, such as `compozy window navigate` or a project switch, keeps the draft in memory instead: the editor shows it as unsaved when you return, and saving it goes through the usual conflict check.

Migration notes: no action needed.

##### Back returns to the previous window, and the keyboard follows your focus

Opening or focusing a window from the dock, the palette or a menu now adds exactly one browser history entry, so one Back returns to the window you came from. Before, dock **Files** could overwrite the previous entry and Back stayed on Files.

When you move focus yourself (directional focus, next or previous tab, **Focus last window**, the dock, the palette, a menu, Back or Forward), the keyboard now moves into the window you focused: to the field you last typed in there, or to the window itself. Focus sent from the CLI or another client still moves only the focused window and leaves the keyboard where you are typing.

After a daemon restart, an open browser or desktop client comes back on the desktop it was showing, with the same window focused, if both still exist.

Migration notes: no action needed.

##### Window manager follow-ups for tabs and splits

Several rough edges left after tabs and splits are fixed:

- Editing a shortcut at project scope now saves only what differs from the inherited settings, so later user-level changes still reach that project. Existing project files load the same values; the next project save drops copies equal to the inherited value.
- Agent and extension rows in the command palette update without a reload, and a disabled extension shows "disabled" instead of a health word.
- A terminal window that hit the per-project terminal limit opens a terminal as soon as a slot frees up. Dismissing the limit dialog shows the empty state with its open control.
- Removing a project whose window layout can't be read answers `503 window_manager_unavailable` with the project and ID to retry, instead of a generic 500. Retrying `compozy workspace remove` finishes the removal.
- `compozy hooks list` shows a user-level hook once instead of once per registered project. JSON output is unchanged.
- The tab context menu groups its commands the same way as the other CompozyOS menus.

Migration notes: no action needed.

## 0.6.2 - 2026-11-13

### Bug Fixes

- Recover orphaned automation runs and expose cancellation (#1613)
- Stop dropping mid-pass message promotions and race-scale flaky Go test waits (#1615)
- Restore v0.6.0 config upgrades and make daemon boot and restart bounded (#1621)
- Bound filtered logs stream polls by the ledger head (#1625)

### Features

- Optional OpenTelemetry trace and metric export (#1552)
- Make the update button prominent with an animated brand border (#1623)

### Performance Improvements

- Read a session's instance binding by key instead of a catalog list (#1632)

### Testing

- Wait for obsolete attention wake settlement

### Release Notes

#### Features

##### Export daemon traces and metrics with OpenTelemetry

CompozyOS can now export daemon traces and metrics to an OpenTelemetry collector over OTLP HTTP or gRPC. Export is off by default. Operators enable it through the global `observability.otel.*` settings, store authentication in environment or vault-backed header refs, and check export health with `compozy status`. Exported values are sanitized, and collector failures never fail a session turn. The repository includes a local Grafana, Tempo, Loki and Prometheus stack under `infra/observability/`.

Migration notes: provider processes no longer inherit `OTEL_*` or `TRACEPARENT` from the daemon environment, including when daemon export is off. If you previously used that inheritance for independent provider telemetry, move those variables into the agent's `session_env`. Alternatively, enable daemon export and `observability.otel.forward_to_providers` to share its collector settings. Existing local observability keeps working; the status API gains an optional `otel` object.

##### A more visible update button

When a new CompozyOS version is available, the Update button in the top bar now has an animated border in the brand gradient, so updates are easier to notice. The animation stops while the update installs, and the border stays static when reduced motion is on.

#### Fixes

##### Automation jobs recover after a restart

Automation jobs blocked as `self_overlap` by an orphaned run after a restart now recover automatically, preserving their run history and recording why the old run failed. Use `compozy automation runs cancel <run-id>` to cancel a stuck run whose session is missing or stopped. Live executions must be stopped through their owning session, Loop or Task first.

##### The desktop boot window names a config file error

When CompozyOS cannot load your `config.toml`, the desktop boot window now says so. It used to report that the daemon was "listening but unhealthy", retry five times, and end on a generic start failure, even when the running daemon was healthy. It now stops at once, names the file and the settings it does not recognize or the line of invalid TOML, and adds **Open config file** next to **Try again** and **Open logs**.

Migration notes: no action needed.

##### Restarts are faster and no longer look like a hang

Restarting CompozyOS, from the desktop app, `compozy daemon relaunch` or an update, used to take longer the more sessions you had ever created, and could stall for a minute or more with no sign of progress.

- **The app opens sooner.** The daemon serves your sessions, transcripts and status as soon as it is listening, then resumes interrupted sessions in the background, several at a time. The boot window names the step in progress, and sessions that are still coming back show as resuming.
- **Startup cost follows what changed.** Sessions that have not changed since the last start are no longer reopened, repaired and re-indexed on every boot.
- **Shutdown is bounded.** A restart no longer waits up to 30 seconds for turns that are saved and resumed anyway, no new provider process starts once shutdown begins, the database is always checkpointed, and the process is guaranteed to exit.
- **A bad update no longer leaves you without a daemon.** Before the running daemon stops, the replacement is checked against your config and pending database migrations. If it cannot start, the running daemon stays up and the restart reports why.
- **Interrupted sessions continue on their own more often.** A leftover infrastructure error from an earlier start, such as a tool connection timeout, no longer pauses a session with "restart continuation requires operator input". Real agent failures still wait for you.
- **An interrupted upgrade no longer blocks startup.** A session database that already had the `reported_cost_amount` column without its migration recorded now finishes that migration instead of failing with `duplicate column name`.

The desktop app also waits for a restart or update that is already running instead of failing with "runtime mutation in progress", and no longer gives up on a daemon that is still starting after 45 seconds.

Migration notes: no action needed. `compozy daemon status` and `daemon.json` gain a readiness phase (`starting`, `serving`, `ready`, `stopping`); `status: running` still means fully ready, so existing scripts keep working.

##### Idle filtered log streams use less daemon CPU

Keeping the desktop or web app open no longer makes a quiet, filtered log stream rescan retained event history every second. Live streams start at the physical ledger head and advance past events that do not match their filters, while full pages and reconnect cursors continue draining without skipping delayed events. No migration or operator action is required.

##### Always-on agents recover after the provider backend changes

An always-on agent no longer gets stuck when its provider account or backend changes, for example after you switch Codex `model_provider`. Before, the provider refused to reopen the agent's saved thread ("This chat uses openai, but your current provider is ..."), CompozyOS retried on every wake, the main session filled with identical load failures, and the agent's queue stopped draining.

CompozyOS now recognizes that refusal as permanent. On the next wake it starts a new provider thread under the same session, replays the stored transcript into it, and shows one notice that the provider backend changed. The session, its transcript, queued inputs and agent memory are kept, and the queue drains again. Ordinary sessions recover the same way. Other load failures still retry the saved thread.

For a main session that cannot resume for any other reason, `compozy agent instance clear-main <agent-or-instance-id>` and the operator-only `compozy__agent_instance_clear_main` tool start it over with a fresh conversation. They keep the instance, the session ID, queued inputs and agent memory, and discard the main's conversation.

Migration notes: no action needed.

##### Messages sent during a long turn are no longer delayed

A message from another session that arrived while a long-running turn was already checking its queue could wait for the next supervisor tick before being delivered. Those requests are now merged into the pass that is running, so the message reaches the agent right away.

##### CompozyOS starts again with settings v0.6.0 still accepted

Updating to v0.6.1 could leave the desktop app on "CompozyOS could not start". v0.6.1 treated several settings as errors that v0.6.0 still accepted, and the only way out was to edit files by hand.

CompozyOS now starts with those settings present and handles each one for you:

- **`permissions.provider_full_access` in `config.toml`.** The key stopped doing anything in v0.6.0. CompozyOS removes that line, changes nothing else, and keeps the original next to the file as `config.toml.retired-keys.bak`.
- **Retired memory and compaction settings in `config.toml`.** `[memory]`, the Dream, checkpoint summary, memory extractor and memory controller roles, `[session.compaction]`, `memory.consolidated` automation triggers and the `compaction_reason` / `compaction_strategy` hook matchers move to a commented block at the end of the same file. The values are kept and no longer apply.
- **The earlier always-on agent settings.** A config table or an `AGENT.md` that still uses the kind name from before v0.5.1 is updated to `always_on` in place.
- **`compaction_reason` and `compaction_strategy` in `AGENT.md` hooks.** The two keys are ignored and the file is left as it is.

This covers the global, profile and workspace files, including a workspace config you pull after updating. If a file cannot be rewritten, for example in a read-only folder, CompozyOS ignores the retired settings, starts anyway, and tries again on the next start.

An installed extension whose packaged resources no longer load is now skipped with a warning in the log. Your other extensions and CompozyOS itself start normally.

Migration notes: no action needed. `permissions.mode` still selects the provider access level, and `compaction_trigger` replaces the two retired hook matchers. CompozyOS stops accepting these settings in v0.7.0, so let it rewrite your files, or update the ones it could not rewrite, before then.

##### Session status uses less CPU and memory

CompozyOS now reads only the instance binding it needs when checking a session's status, reducing repeated database work and memory allocations in busy daemons with large session catalogs. Session status and access rules stay the same.

## 0.6.1 - 2026-11-12

### Bug Fixes

- Point the Atlassian extension at the v2 MCP endpoint (#1551)
- Keep issue triage running when a gh search flag is rejected
- Encode triage search queries and define retryable gh errors
- Make issue intake failures reach maestro
- Preserve requested reasoning during Goal rotation (#1555)
- Align Loop ACP provenance with applied options (#1554)
- Keep daemon booting with undefined disabled providers (#1556)
- Isolate native tool state and enrich retired task results (#1558)
- Honor recurring catch-up policies after host sleep (#1569)
- Keep loaded transcript messages stable when a live entry rolls pages (#1571)
- Retire stale terminal windows and open agent terminals on demand (#1570)
- Keep skill documents inline without duplicate result content (#1575)
- Recover heartbeat cadence after runtime configuration repairs (#1584)
- Preserve exact Claude models during session recovery (#1560)
- Watch explicitly selected fork pull requests (#1578)
- Resolve current heartbeat policy for manual wakes (#1579)
- Reconcile Goal ACP provenance and prove cleanup delivery (#1574)
- Retire pre-view Loop pin translation in v0.6.1 (#1590)
- Resume agent instances after daemon listeners start (#1591)
- Accept check-in proposals with surrounding prose (#1589)
- Keep UDS and HTTP harness lifecycle parity with standing context (#1594)
- Reconnect the window-manager stream after a client-side failure (#1583)
- Keep unusable SQLite controls from rejecting compliant heads (#1592)
- Allow terminal exec to target managed worktrees (#1585)
- Group native recovery reads and expose reply watches (#1576)
- Avoid duplicate and stale child early-stop wakes (#1586)
- Validate heartbeat health requests and synchronize daemon boot (#1582)
- Return admitted automation runs before agent completion (#1587)
- Retry terminal attach attempts that stall before ATTACHED (#1609)
- Preserve exact Claude models on fresh startup (#1610)
- Prevent child reply and attention wake starvation (#1604)
- Keep boot window progress, attempts and versions accurate across retries

### Features

- Add bundled interface fonts, text size and letter spacing to CompozyOS Appearance (#1550)
- Reveal model names and page the provider filter rail (#1536)
- Bind operator rules and peer roster into always-on agent context (#1572)
- Fold worktrees under projects in the terminal picker (#1599)
- Redesign the desktop boot window with real upgrade progress (#1600)

### Miscellaneous Tasks

- Route workspace heartbeat triage to claude-haiku-5-5

### Refactoring

- Remove compatibility shims expired in v0.6.1 (#1593)
- Split the desktop boot draft and address its review notes

### Testing

- Cover the composer context toggle and pin process fixture identities (#1577)
- Expect the boot window font-src CSP in E2E-034

### Release Notes

#### Fixes

##### Agent terminals no longer leave stale windows behind

Terminals that agents open now stay in the **Terminal** list until you open one, instead of opening a desktop window each time. Before, every agent terminal created a window that outlived the process, so desktops filled with windows that restored as "This terminal isn't here" and the Terminal dock item could show a terminal as open when none was running.

When an agent's terminal exits, or any terminal is cleaned up, its windows close on every desktop, and Undo or Reopen cannot bring them back. Terminal windows left over from before a daemon restart are removed at startup. Terminal output history and recordings are kept.

Migration notes: no action needed. Open an agent's terminal from the Terminal list or from the link in the transcript.

##### The daemon starts faster with always-on agents running

Restarting CompozyOS with active always-on agents no longer stalls startup. Before, each agent's main session resumed before the daemon was listening, so its CompozyOS tools waited out a connection deadline and failed before a retry, adding that delay per agent before the desktop app was ready. Always-on agents now resume once the daemon is accepting connections, and connect on the first attempt.

`compozy app status` also no longer rejects the desktop app's state while it is still starting.

Migration notes: no action needed.

##### Always-on check-ins and heartbeats recover on their own

Several problems that could leave an always-on agent's check-ins stuck are fixed:

- A check-in reply that wraps its proposal in a sentence or two of commentary is accepted. Before, any text around the JSON rejected the reply, and repeated rejections could pause the agent. A reply with more than one candidate is still rejected, and the failure report now names the reason.
- After you fix the triage model or runtime configuration that made a check-in fail, the agent schedules its next check within its normal cadence instead of waiting up to a day. Its status explains the earlier failure and that you can run a check now.
- A manual heartbeat wake uses the `HEARTBEAT.md` currently on disk, the same policy status shows. Before, a file edited in the repository could look active in status while a wake returned `heartbeat_no_policy`.
- A heartbeat status request that asks for session health without a session ID is rejected as invalid input instead of returning `session_not_found`.

Migration notes: no action needed.

##### The Atlassian extension uses Atlassian's v2 MCP endpoint

The Atlassian extension 1.0.1 connects to `https://mcp.atlassian.com/v2/mcp`, the endpoint Atlassian recommends. On some sites, Jira, Confluence and Rovo Search calls through the old endpoint failed with `401 Unauthorized; scope does not match` even after a successful sign-in.

Migration notes: update the Atlassian extension to 1.0.1 from the Marketplace and sign in again when prompted.

##### Supervising child sessions sends one accurate wake

A parent session that watches a child with a session monitor now gets one wake when the child stops early, from that monitor. Before, it could also get a second early-stop wake that assumed the child should have opened a pull request and could arrive after the child had already moved on. The early-stop wake now asks the parent to review the child's answer, and is dropped if the child has started a newer turn.

Compact session records from native tools now include pending reply watches, so a parent can see what it is waiting on without requesting the full record.

A Claude subagent's answer is no longer lost or marked failed when the provider reuses its call ID in a later turn, and a background subagent's late summary is kept after its turn finishes.

Migration notes: no action needed.

##### Child replies reach a busy parent session during its turn

A parent session busy with a long turn now receives replies and needs-attention wakes from its child sessions during that turn. Before, monitor wakes were delivered while child replies and attention wakes waited until the turn ended. Each reply keeps its own identity, and a needs-attention wake is dropped when the child has moved on or a session monitor already covers that state. When a pending permission or question changes, the parent gets a fresh wake, so the current state is never lost.

A child that answers a follow-up from the session that created it is no longer flagged as stopped before delivering just because it opened no pull request.

Migration notes: no action needed.

##### New Claude sessions start on the exact model you selected

A new Claude session started with a full model ID such as `claude-opus-5-5` could fail at startup when Claude's model list offered only older IDs or aliases, while the same model worked on another attempt. New sessions, including input-only sessions, now register the selected model the same way resumed sessions already did, so they start on that exact model. If Claude refuses or ignores the model, the session fails once with an error that names the provider and the model. It never switches to an alias or an older model.

Migration notes: no action needed.

##### Claude sessions recover with their exact model after you sign in again

A Claude session pinned to a full model ID such as `claude-opus-5-5` now resumes on that model after a sign-in recovery. Before, a reloaded session could see only a stale or offline model list that left out the pinned model, so recovery failed with a model error even after you signed back in and **Usage** showed the account as healthy.

CompozyOS now checks Claude's local sign-in state before it selects a model, keeps the session's exact model through the reload, and reports the real cause when recovery still fails: a missing sign-in, a model the provider refuses, or the last replacement error. A parent watching a child that is waiting for you to sign in is now told so, instead of being told the child is waiting for permission.

Migration notes: no action needed.

##### The daemon starts when a disabled provider has no definition

A profile with `[providers.<id>] enabled = false` for a provider that has no built-in or configured definition no longer stops the daemon from starting. Disabled providers are no longer validated until you enable them, and provider usage skips a provider it cannot resolve and logs a warning instead of failing for every provider. An enabled provider, or the default provider, must still be fully defined.

Migration notes: no action needed.

##### Pull request monitors can watch fork pull requests

A `pull_request` monitor can now watch a pull request opened from a fork. Pass the branch as `owner:branch`, for example `alice:fix-login`. Before, the monitor registered but never saw the pull request, because only branches in the base repository were matched. A plain branch name still selects a branch in the base repository, and a malformed `owner:branch` value is rejected when you create the monitor.

A canceled monitor also no longer reports its cancellation time as `fired_at`.

Migration notes: no action needed.

##### Loop and Goal runs keep the runtime you asked for

Loop and Goal status now shows the correct source for each applied Agent Client Protocol (ACP) option, the settings CompozyOS sends to the agent when it starts: options added by the agent definition show `agent`, and options the provider could not apply no longer list a source. Before, the report could leave an agent-added option without a source or keep one for an option that was skipped.

A Goal that rotates to a fresh session after its context fills now asks for the reasoning level you requested, including the provider default. Before, it could ask for the level the provider had reported, which failed the Goal's runtime check and stopped recovery.

Migration notes: no action needed.

##### Triggering a job returns its run right away

`compozy automation jobs trigger <id>` now returns as soon as the job's agent accepts the
prompt, with the run id and `running` status, and exits 0. The run keeps going in the daemon,
which still owns retries, the final result and session cleanup. Before, the command waited for
the whole agent turn, so a turn longer than 30 seconds made the CLI report a request timeout
while the run kept going, and you never got its run id.

The HTTP/UDS trigger route and the `compozy__automation_jobs_trigger` native tool return the
running run the same way.

## Migration notes

A successful trigger now confirms that the run started, not that it finished. Scripts that
treated it as completion must ask to wait or follow the returned run id:

- CLI: `compozy automation jobs trigger <id> --wait --timeout 5m -o json`
- HTTP/UDS: `POST /api/automation/jobs/{id}/trigger?wait=true&timeout=5m`
- Native tool: `{"job_id":"<id>","wait":true,"timeout":"5m"}`

The wait defaults to one minute and accepts any positive duration up to 24 hours. If the run
finishes in time, you get its final result; a run that fails within the wait returns its error
and exits nonzero, as before. If the wait runs out, you get the running run and the CLI still
exits 0; the run is not canceled, and you can read its outcome later by run id. Invalid input,
errors before the run starts, and daemon or connection errors still exit nonzero. A timeout
without wait is rejected (`--timeout` requires `--wait`).

Task and Loop targets return their delegated receipts immediately, as before, even with
`--wait`. Extension host trigger calls still wait for completion. The `wait` and `timeout`
inputs are additive: no route, command, tool id, response field or stored data is removed or
renamed, and a retried manual run keeps its run id.

##### Compatibility shims scheduled for v0.6.1 are removed

v0.6.0 was the last release that migrated or silently ignored the retired declarations below
(#1518). v0.6.1 removes those compatibility shims (#1593). Most old declarations now fail the
normal validation for their file instead of being migrated or ignored, and CompozyOS no longer
rewrites them. The table notes the exceptions. Current declarations behave as before.

## Migration notes

**Upgrade through v0.6.0 first** if you skipped it. Start v0.6.0 once with every user, profile,
workspace and workspace-profile configuration in place so it migrates old files, resolve any
deferred-migration warning, and remove anything below that is still left over before you
upgrade; v0.6.1 refuses to load configuration that still contains it. Existing archived comments, SQL migration history, memory files, transcripts and
retained extension registrations are not deleted.

| Removed in v0.6.1                                                                                                                                                                                                                                                                                                                                                              | Use instead                                                                                                                                                                               |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The agent kind renamed to always-on in v0.5.1, in a persisted `AGENT.md` `kind`, decoded and rewritten on load                                                                                                                                                                                                                                                                 | `kind: always_on`. Files v0.6.0 could not rewrite (read-only, or shipped in an extension) must be edited at their source; extension authors publish a new version.                        |
| `config.toml` agent tables under that renamed kind, migrated on load                                                                                                                                                                                                                                                                                                           | `[agents.always_on]`                                                                                                                                                                      |
| Archiving retired memory and compaction settings from `config.toml` on start: `[memory]` and its sub-tables, `[roles.dream]`, `[roles.checkpoint_summary]`, `[roles.memory_extractor]`, `[roles.memory_controller]`, `[session.compaction]`, `[[automation.triggers]]` with `event = "memory.consolidated"`, and hook matcher keys `compaction_reason` / `compaction_strategy` | Delete them. They now fail configuration validation.                                                                                                                                      |
| Ignoring the hook matcher keys `compaction_reason` and `compaction_strategy` in `config.toml` hooks, extension manifest hooks, `AGENT.md` and `SKILL.md`                                                                                                                                                                                                                       | `compaction_trigger` in config, extension or skill hooks. `AGENT.md` hooks cannot target context events.                                                                                  |
| Dropping `memory.backend` from an extension manifest's `capabilities.provides`, and `memory/recall`, `memory/store`, `memory/forget`, `memory.read` and `memory.write` from its `permissions.requires`                                                                                                                                                                         | Remove them from the extension source and publish a new version. Installed packages are never edited.                                                                                     |
| Skipping extension automation resources triggered by `memory.consolidated`                                                                                                                                                                                                                                                                                                     | Remove the resource.                                                                                                                                                                      |
| Ignoring `memory_policy` in `SOUL.md`                                                                                                                                                                                                                                                                                                                                          | Delete the field. It now gets the normal unsupported-field diagnostic.                                                                                                                    |
| Dropping retired memory tool IDs and the `compozy__memory` / `compozy__memory_admin` toolsets from agent, profile and session tool policies                                                                                                                                                                                                                                    | Remove them. Retired toolsets fail catalog validation. Exact retired `compozy__memory_*` IDs are still accepted but match no tool, and an explicit allow-list stays restricted.           |
| The `permissions.provider_full_access` key, a no-op with a warning in v0.6.0                                                                                                                                                                                                                                                                                                   | `permissions.mode` (`approve-all` for **Full access**). The old key is now unknown.                                                                                                       |
| Agent Client Protocol (ACP) usage aliases `cacheReadTokens` / `cacheWriteTokens`                                                                                                                                                                                                                                                                                               | ACP adapters must send `cachedReadTokens` / `cachedWriteTokens`. The aliases are no longer counted toward cache usage; nothing fails.                                                     |
| Automatic transfer of bundled `dev-cycle` extension state to `spec-cycle`                                                                                                                                                                                                                                                                                                      | Re-enter its inputs and credentials on `spec-cycle`, then run the removal command `compozy doctor` suggests for each `dev-cycle` installation. The old state stays in place until you do. |
| Treating a launch that a stop canceled before v0.4.8 as canceled instead of failed when you take over the session, so it could resume                                                                                                                                                                                                                                          | Take over those sessions while still on v0.6.0. Normal session recovery is unchanged.                                                                                                     |

Marketplace source management (`compozy marketplace sources`) is still experimental. Only the
expired "through v0.6.0" date was removed from its help text. The full upgrade steps are in the
migration guide.

##### Loop tool pins use only their selected result view

v0.6.1 removes the one-release compatibility translation for Loop tool pins created before native
tool result views shipped in v0.6.0 (#1432). Tool actions compare their pinned input and selected
output contract directly with the live tool. The automatic full-result fallback, pre-view input
digest translation, and table translating superseded output-schema digests have been removed.

## Migration notes

Unfinished Loop runs started before v0.6.0 can no longer resume actions using pre-view tool pins.
The next affected action fails with `ActionContractStale` (`action_contract_stale`). Start a new
run from the existing definition with `compozy loop run --name <name>` to pin current tool contracts.
Resuming the old run does not refresh its pins. Review definitions that read full-only fields
and add literal `result_view: full` to those nodes before starting the replacement run.

Definitions, completed runs, and their history are preserved. Runs started with current per-view
pins continue to use their selected contract, including after a daemon restart. No database,
configuration, CLI, HTTP/UDS, native tool ID, or hook shape changes in this removal.

##### Scheduled jobs follow their catch-up policy after your computer sleeps

When your computer sleeps through several runs of a recurring job, the job now follows its `catch_up_policy` when your computer wakes up. Before, a daemon that kept running through the sleep replayed every missed run regardless of policy. `coalesce` and `run_once_on_catchup` run once for the latest missed time, `replay` runs each missed time in order, and `skip_missed` checks the earliest missed run against the grace period: outside it, the backlog is recorded as one skipped run; within it, the latest missed time runs once. The job keeps its original schedule afterwards.

Migration notes: no action needed.

##### Reading a skill reference returns it once

`compozy__skill_view` now returns a skill document once, in the result's structured content, with a short summary as display text. Before, it returned the full document twice, so a large reference could exceed the result size budget and come back as an artifact to page through instead of inline text. Clients that read only text still receive the complete document.

`compozy__tool_artifact_read` now returns 32 KiB pages by default so each page fits comfortably in one response. You can still request up to 64 KiB per page.

Migration notes: no action needed.

##### Long transcripts stay steady when a turn starts

In a long session, the transcript no longer flickers or stutters when the first tool call of a turn appears. Before, once a session held more than a page of history, each new entry made the app treat the whole loaded transcript as changed and redraw every message. Messages that did not change now keep their place and are not redrawn.

Migration notes: no action needed.

##### Terminal windows no longer hang on "Connecting…"

A **Terminal** window in the Web UI could stay on "Connecting…" forever, with no prompt and no error, most often with the daemon in WSL2 and the browser on Windows. Each connection attempt now has a 10-second deadline. A stalled attempt is retried automatically and the window shows "Reconnecting…". After three stalled attempts in a row, the window says it couldn't connect to the terminal and offers **Reconnect**.

Migration notes: no action needed.

##### Terminal commands can run in a managed worktree

`compozy__terminal_exec` now accepts a managed worktree by ID or name, the same way opening a terminal does. Use the native tool's `worktree` input, the HTTP/UDS request field, or `compozy terminal exec --worktree <id-or-name>`. Before, a session not bound to a worktree could open a terminal there but could not run a command in it: exec rejected the checkout as `invalid_cwd`.

Relative working directories resolve inside the selected worktree, and the worktree cannot be removed while the command is still running.

Migration notes: no action needed.

##### Window layout saving recovers without a reload

If the app hit an error while syncing the window layout, it now reconnects on its own. Before, the menubar kept showing "Can't save window layout — retrying" with no detail, every dock item stayed disabled, and window commands did nothing until you reloaded the app. The message now shows the underlying error, the app reconnects with increasing delays, and the dock works again as soon as the layout syncs.

Migration notes: no action needed.

## 0.6.0 - 2026-11-11

### Bug Fixes

- Publish User-scope instance reports, notifications and event summaries (#1410)
- Preserve pre-permission assistant prose ordering (#1397)
- Honor the runtime confirmed when continuing a session (#1417)
- Order lifecycle attention baselines with permission publication (#1426)
- Align continuation preflight and advanced default semantics (#1430)
- Keep a reload from restoring All profiles after leaving it (#1443)
- Retain canonical attention baselines through dismissal and shutdown (#1429)
- Stop re-sending static prompt context and count provider costs per turn (#1437)
- Publish committed dismissal when status lookup fails (#1446)
- Refuse monitors that cannot resume Claude native subagents (#1450)
- Settle native parent turns independently of attention badges (#1449)
- Explain hosted terminal calls without an active run (#1452)
- Clarify instance list capacity and missing target errors (#1454)
- Preserve actionable skill catalog resolution failures (#1453)
- Preserve newer native tracking during turn cancellation (#1458)
- Stop pinning the embedded tailscale node to the default-route device (#1459)
- Align batch session actions and bound parallel execution (#1469)
- Cap open child-session lists at six with Show more (#1476)
- Run providers unrestricted under Full access (#1477)
- Bound session family traversal and refresh SQLite statistics (#1466)
- Recover provider sessions after signing in again (#1483)
- Keep file tree and diff path names readable on deep paths (#1482)
- Bound native history and catalog reads (#1484)
- Lead the session head with the list toggle and make the composer context control a toggle (#1490)
- Retain persisted turn identity in native call tracking (#1496)
- Show resumed Claude subagents as running (#1499)
- Share one session batch lock and show progress on every running target (#1498)
- List profile-only providers and mark a session's disabled provider (#1503)
- Return compact records from native tools by default (#1515)
- **BREAKING:** return compact records from native tools by default (#1515)
- Keep daemon startup and instance pause available when a report fails to publish (#1492)
- Reclaim oversized telemetry WAL allocation (#1501)
- Preserve startup Stop ownership and Loop runtime provenance (#1500)
- Restore main CI after the v0.6.0 release merges (#1527)
- Start full access sessions without an advertised mode option (#1525)
- Refresh hosted MCP catalogs and reduce native schema boot overhead (#1537)

### Features

- Seed a realistic always-on team in the demo seed (#1415)
- Let operators disable providers they don't use (#1372)
- Adopt the v1.2 brand identity, add the brand manual and redesign compozy.com (#1408)
- Answer provider interactive questions through ACP elicitation (#1478)
- Group the session list by project by default (#1488)

### Performance Improvements

- Stop unchanged workspace-catalog polls from re-rendering the shell (#1457)

### Testing

- Isolate migration-tail timeout from fixture admission (#1423)
- Cover permission dispatch with a full event channel (#1427)
- Assert pending permission blocker on dismissal retry (#1455)
- Serve every agent-editors request so MSW never opens a real socket (#1456)
- Strengthen routing, file reveal and automation page coverage (#1495)
- Finish followed sessions before daemon teardown (#1497)

### Release Notes

#### Features

##### The session list groups by project by default

Under **All projects**, the session list and the board now group sessions by project out of the box. Before, a fresh install showed one flat list that mixed every project's sessions, and most people switched **View options → Group by** to **Project** by hand. A list that shows one project stays flat, as before.

Migration notes: no action needed, and nothing in `config.toml` is rewritten. Only an unset `shell.sessions.group_by` changes, from `none` to `project`; this includes configs that still carry the deprecated `shell.sessions.scope` without `group_by`. A stored `group_by = "none"` keeps the flat list, and a window where you already picked a grouping keeps its choice. To go back to the flat list everywhere, run `compozy config set shell.sessions.group_by none`.

#### Fixes

##### Long child-session lists show six and a Show more

An expanded session in the list shows at most six child sessions, followed by **Show more**, matching the subagents list. A child that is selected, open or needs you stays visible even past the cap.

Migration notes: no action needed.

##### The session list loads faster on large databases

Reading a session's family of related sessions no longer falls back to a slow query plan on databases that have never been analyzed, which made the session list and board noticeably slower and kept the daemon busy. CompozyOS now refreshes SQLite's statistics during routine maintenance and pins the traversal to the parent index, so these reads stay fast as the database grows.

Migration notes: no action needed.

##### Full access runs the provider unrestricted

**Full access** (`approve-all`) now runs the provider at its unrestricted level, the level you picked. New Codex sessions start in `agent-full-access`, Claude Code in `bypassPermissions`, Google Antigravity in `yolo`, and GitHub Copilot CLI with `allow_all = on`. Before, Codex under Full access still started in its own Auto review mode unless `permissions.provider_full_access = true` was also set, a key the Settings app never showed. Codex then stopped work such as `git push` or `gh issue create` and asked you to approve each one.

**Auto-review** (`auto`) is unchanged and still selects the provider's reviewer mode. An agent that chooses its own narrower provider mode keeps it, and a session started at a narrower level never inherits the unrestricted mode.

Migration notes: this widens what Codex and Copilot sessions can do when they run at Full access, which is the default level. Unrestricted provider commands run with your user's access inside the CompozyOS workspace and operating-system boundaries. To keep the provider's reviewer, set **Settings → General → Permissions** to **Auto-review**, or set `permissions.mode = "auto"` or an agent's `permissions: auto`. The new mode applies when a session starts or resumes. `permissions.provider_full_access` is deprecated and has no effect: CompozyOS still loads it in v0.6.0 and logs a warning naming `permissions.mode`. Remove it from `config.toml`; v0.6.1 deletes the key and rejects it as unknown.

##### Native tools return compact records by default

99 native tools now return a compact record by default. Pass `result_view: "full"` for
the complete record. The other 189 tools return a single result and reject the selector.
Identity, follow-up handles, failures, stop reasons, pending interactions and pagination
remain in compact. Requested content is never trimmed to meet a size target.

## Migration notes

This is the operator-approved hard cut in #1432. There is no global default override.
HTTP/UDS session responses and `compozy session` output keep their shape.

- Agent prompt: instruct the agent to pass `result_view: "full"` on calls reading moved fields.
- Loop node: add literal `result_view: full` to `params`. Validation reports
  `result_view_field_requires_full` with the source node and path; templates fail with
  `result_view_not_literal`. Review edits cannot change the selected view.
- Hook: when `has_result_views` is true and `pinned_result_view` is absent, patch
  `tool_input` in `tool.pre_call` to include `result_view: "full"`. The agent receives
  full too. Overriding a Loop pin fails with `tool_denied` / `result_view_pinned`.
  `tool.post_call.result_view` reports the returned view.
- Managed-session MCP client: send `"result_view":"full"` in call `arguments`.
  MCP clients no longer receive `outputSchema` for any native tool. Read contracts with
  `compozy__tool_info`, CLI tool info or HTTP/UDS descriptors (`output_views`).
  `structuredContent`, serialized text, continuation envelopes and typed errors are unchanged.
  `compozy mcp serve` has a separate `compozy_host__*` Host API projection without views.
- CLI script: put `"result_view":"full"` in `compozy tool invoke --input`.

Discover both schemas and digests through `compozy__tool_info` or `compozy tool info`.
`output_schema` remains the compact contract. Invalid or non-string selectors, and a
selector on a single-result native tool, fail with `tool_invalid_input` (or the tool's
existing `invalid_request`) / `schema_invalid`, before execution. Extension and MCP
sidecar tools retain their own input semantics.

### Defaults that changed

The following inventory names every tool with a changed default and the fields moved to full.
The full result preserves the previous complete record.
For open historical full schemas, inspect a real full result to discover undeclared fields.

`compozy__session_archive`, `compozy__session_continue`, `compozy__session_create`,
`compozy__session_describe`, `compozy__session_fork`, `compozy__session_later`,
`compozy__session_list`, `compozy__session_mark_seen`, `compozy__session_move_to_profile`,
`compozy__session_rename`, `compozy__session_reparent`, `compozy__session_resume_later`,
`compozy__session_rewind`, `compozy__session_runtime_clear`, `compozy__session_runtime_set`,
`compozy__session_status`, `compozy__session_unarchive`, `compozy__session_worktree_bind`,
`compozy__session_worktree_unbind`:

Shared record (under `session`, `sessions[]` or `original`): `activity`, `attach_expires_at`,
`attachable`, `attached_to`, `attention_changed_at`, `available_commands`, `busy_input`,
`derivation`, `diagnostics`, `effective_permissions`, `effective_workspace_access`, `escalated`,
`folder_id`, `health`, `instance_id`, `linked_work`, `monitor_summary`, `parent_title`,
`process_summary`, `profile_archived`, `profile_color`, `profile_emoji`, `profile_icon`,
`profile_name`, `pull_request_lookup`, `reply_watches`, `returned_from_later_at`, `scope`,
`supervision`, `verified`, `working_dir`, `workspace_path`, `worktree_binding`, `runtime.acp_caps`,
`runtime.acp_session_id`, `runtime.last_known`, `runtime.recovery`, `runtime.requested`,
`runtime.selected`, `runtime.transition`, `lineage.auto_stop_on_parent`, `lineage.notify_creator`,
`lineage.origin_agent_name`, `lineage.origin_message_id`, `lineage.permission_policy`,
`lineage.spawn_depth`, `lineage.spawn_role`. Optional fields move only when the full record carries
them. `session_list` retains `sessions[].folder_id` and `sessions[].health`.

`compozy__agent_create`:

`agent.acp_options`, `agent.appearance`, `agent.auto_compact_window`, `agent.command`,
`agent.deny_tools`, `agent.display_name`, `agent.effective_runtime.acp_options`,
`agent.effective_runtime.auto_compact_window`, `agent.effective_runtime.lean_environment`,
`agent.effective_runtime.policy_excluded_acp_options`, `agent.effective_runtime.session_env`,
`agent.effective_runtime.session_env_status`, `agent.effective_runtime.sources`,
`agent.fallback_chain`, `agent.lean_environment`, `agent.mcp_servers`, `agent.model`,
`agent.permission_rules`, `agent.permissions`, `agent.prompt`, `agent.provider`,
`agent.reasoning_effort`, `agent.resolved_appearance`, `agent.session_approval`,
`agent.session_env`, `agent.shadows`, `agent.skills`, `agent.speed`, `agent.tools`,
`agent.toolsets`, `agent.workspace_access`

`compozy__agent_heartbeat_sources`:

`kinds[].params_schema`, `scripts[].approved_sha256`, `scripts[].last_modified`, `scripts[].line_count`, `scripts[].path`, `scripts[].sha256`

`compozy__agent_heartbeat_status`:

`heartbeat.config_digest`, `heartbeat.digest`, `heartbeat.preferences`, `heartbeat.source_path`

`compozy__agent_instance_archive`, `compozy__agent_instance_checks`,
`compozy__agent_instance_create`, `compozy__agent_instance_ensure_main`,
`compozy__agent_instance_get`, `compozy__agent_instance_pause`, `compozy__agent_instance_resume`:

`instance.created_at`, `instance.last_wake_at`, `instance.next_wake_at`, `instance.now`,
`instance.provider`, `instance.quiet_streak`, `instance.resolved_appearance`,
`instance.sources[].last_item_count`, `instance.sources[].last_polled_at`,
`instance.sources[].last_success_at`, `instance.sources[].script_path`,
`instance.sources[].script_sha256`, `instance.updated_at`

`compozy__agent_instance_list`:

`instances[].created_at`, `instances[].last_wake_at`, `instances[].next_wake_at`, `instances[].now`,
`instances[].provider`, `instances[].quiet_streak`, `instances[].resolved_appearance`,
`instances[].sources[].last_item_count`, `instances[].sources[].last_polled_at`,
`instances[].sources[].last_success_at`, `instances[].sources[].script_path`,
`instances[].sources[].script_sha256`, `instances[].updated_at`

`compozy__agent_list`:

`agents[].acp_options`, `agents[].appearance`, `agents[].auto_compact_window`, `agents[].command`,
`agents[].deny_tools`, `agents[].display_name`, `agents[].effective_runtime.acp_options`,
`agents[].effective_runtime.auto_compact_window`, `agents[].effective_runtime.lean_environment`,
`agents[].effective_runtime.policy_excluded_acp_options`, `agents[].effective_runtime.session_env`,
`agents[].effective_runtime.session_env_status`, `agents[].effective_runtime.sources`,
`agents[].fallback_chain`, `agents[].lean_environment`, `agents[].mcp_servers`, `agents[].model`,
`agents[].permission_rules`, `agents[].permissions`, `agents[].prompt`, `agents[].provider`,
`agents[].reasoning_effort`, `agents[].resolved_appearance`, `agents[].session_approval`,
`agents[].session_env`, `agents[].shadows`, `agents[].skills`, `agents[].speed`, `agents[].tools`,
`agents[].toolsets`, `agents[].workspace_access`

`compozy__automation_jobs_create`, `compozy__automation_jobs_disable`,
`compozy__automation_jobs_enable`, `compozy__automation_jobs_get`,
`compozy__automation_jobs_update`:

`job.created_at`, `job.fire_limit`, `job.loop_target.input_mapping`, `job.loop_target.inputs`,
`job.profile_color`, `job.profile_icon`, `job.prompt`, `job.retry`, `job.scheduler.catch_up_policy`,
`job.scheduler.job_id`, `job.scheduler.last_fire_id`, `job.scheduler.last_run_at`,
`job.scheduler.last_scheduled_at`, `job.scheduler.misfire_grace_seconds`,
`job.scheduler.next_run_at`, `job.scheduler.updated_at`, `job.task.description`, `job.updated_at`,
`job.task.owner`

`compozy__automation_jobs_list`:

`jobs[].created_at`, `jobs[].fire_limit`, `jobs[].loop_target.input_mapping`,
`jobs[].loop_target.inputs`, `jobs[].profile_color`, `jobs[].profile_icon`, `jobs[].prompt`,
`jobs[].retry`, `jobs[].scheduler.catch_up_policy`, `jobs[].scheduler.job_id`,
`jobs[].scheduler.last_fire_id`, `jobs[].scheduler.last_run_at`,
`jobs[].scheduler.last_scheduled_at`, `jobs[].scheduler.misfire_grace_seconds`,
`jobs[].scheduler.next_run_at`, `jobs[].scheduler.updated_at`, `jobs[].task.description`,
`jobs[].updated_at`, `jobs[].task.owner`

`compozy__automation_suggestions_accept`:

`job.created_at`, `job.fire_limit`, `job.loop_target.input_mapping`, `job.loop_target.inputs`,
`job.profile_color`, `job.profile_icon`, `job.prompt`, `job.retry`, `job.scheduler.catch_up_policy`,
`job.scheduler.job_id`, `job.scheduler.last_fire_id`, `job.scheduler.last_run_at`,
`job.scheduler.last_scheduled_at`, `job.scheduler.misfire_grace_seconds`,
`job.scheduler.next_run_at`, `job.scheduler.updated_at`, `job.task.description`, `job.updated_at`,
`suggestion.payload.created_at`, `suggestion.payload.fire_limit`,
`suggestion.payload.loop_target.input_mapping`, `suggestion.payload.loop_target.inputs`,
`suggestion.payload.profile_color`, `suggestion.payload.profile_icon`, `suggestion.payload.prompt`,
`suggestion.payload.retry`, `suggestion.payload.scheduler.catch_up_policy`,
`suggestion.payload.scheduler.job_id`, `suggestion.payload.scheduler.last_fire_id`,
`suggestion.payload.scheduler.last_run_at`, `suggestion.payload.scheduler.last_scheduled_at`,
`suggestion.payload.scheduler.misfire_grace_seconds`, `suggestion.payload.scheduler.next_run_at`,
`suggestion.payload.scheduler.updated_at`, `suggestion.payload.task.description`,
`suggestion.payload.updated_at`, `suggestion.payload.task.owner`, `job.task.owner`

`compozy__automation_suggestions_dismiss`:

`suggestion.payload.created_at`, `suggestion.payload.fire_limit`,
`suggestion.payload.loop_target.input_mapping`, `suggestion.payload.loop_target.inputs`,
`suggestion.payload.profile_color`, `suggestion.payload.profile_icon`, `suggestion.payload.prompt`,
`suggestion.payload.retry`, `suggestion.payload.scheduler.catch_up_policy`,
`suggestion.payload.scheduler.job_id`, `suggestion.payload.scheduler.last_fire_id`,
`suggestion.payload.scheduler.last_run_at`, `suggestion.payload.scheduler.last_scheduled_at`,
`suggestion.payload.scheduler.misfire_grace_seconds`, `suggestion.payload.scheduler.next_run_at`,
`suggestion.payload.scheduler.updated_at`, `suggestion.payload.task.description`,
`suggestion.payload.updated_at`, `suggestion.payload.task.owner`

`compozy__automation_suggestions_list`:

`suggestions[].payload.created_at`, `suggestions[].payload.fire_limit`,
`suggestions[].payload.loop_target.input_mapping`, `suggestions[].payload.loop_target.inputs`,
`suggestions[].payload.profile_color`, `suggestions[].payload.profile_icon`,
`suggestions[].payload.prompt`, `suggestions[].payload.retry`,
`suggestions[].payload.scheduler.catch_up_policy`, `suggestions[].payload.scheduler.job_id`,
`suggestions[].payload.scheduler.last_fire_id`, `suggestions[].payload.scheduler.last_run_at`,
`suggestions[].payload.scheduler.last_scheduled_at`,
`suggestions[].payload.scheduler.misfire_grace_seconds`,
`suggestions[].payload.scheduler.next_run_at`, `suggestions[].payload.scheduler.updated_at`,
`suggestions[].payload.task.description`, `suggestions[].payload.updated_at`,
`suggestions[].payload.task.owner`

`compozy__automation_triggers_create`, `compozy__automation_triggers_disable`,
`compozy__automation_triggers_enable`, `compozy__automation_triggers_get`,
`compozy__automation_triggers_update`:

`trigger.created_at`, `trigger.filter`, `trigger.fire_limit`, `trigger.loop_target.input_mapping`,
`trigger.loop_target.inputs`, `trigger.profile_color`, `trigger.profile_icon`, `trigger.prompt`,
`trigger.retry`, `trigger.updated_at`, `trigger.webhook_secret_hash`

`compozy__automation_triggers_list`:

`triggers[].created_at`, `triggers[].filter`, `triggers[].fire_limit`,
`triggers[].loop_target.input_mapping`, `triggers[].loop_target.inputs`, `triggers[].profile_color`,
`triggers[].profile_icon`, `triggers[].prompt`, `triggers[].retry`, `triggers[].updated_at`,
`triggers[].webhook_secret_hash`

`compozy__cmd_palette_list`:

`commands[].action`, `commands[].alias`, `commands[].availability_exempt`, `commands[].bindings`,
`commands[].execution`, `commands[].global_shortcut`, `commands[].icon`, `commands[].keywords`,
`commands[].section`, `commands[].when`

`compozy__command_list`:

`commands[].description`, `commands[].placements`

`compozy__desktop_clients`:

`clients[].connected_at`, `clients[].focus_order`, `clients[].global_shortcuts`, `clients[].palette_context`, `clients[].stack_active`

`compozy__extensions_build`:

`build.manifest.capabilities`, `build.manifest.description`, `build.manifest.gateway`,
`build.manifest.inputs`, `build.manifest.min_compozy_version`, `build.manifest.permissions`,
`build.manifest.profiles`, `build.manifest.requires_env`, `build.manifest.resources`,
`build.manifest.subprocess`

`compozy__extensions_dev`, `compozy__extensions_info`, `compozy__extensions_install`, `compozy__extensions_reload`:

`extension.bound_env_keys`, `extension.capabilities`, `extension.contents`, `extension.description`,
`extension.diagnostics[].data_freshness`, `extension.diagnostics[].doc_url`,
`extension.diagnostics[].evidence`, `extension.layout`, `extension.marketplace`,
`extension.permissions`, `extension.pid`, `extension.provenance`, `extension.requires_env`,
`extension.trust.warnings[].data_freshness`, `extension.trust.warnings[].doc_url`,
`extension.trust.warnings[].evidence`, `extension.uptime_seconds`

`compozy__extensions_list`:

`extensions[].bound_env_keys`, `extensions[].capabilities`, `extensions[].contents`,
`extensions[].description`, `extensions[].diagnostics[].data_freshness`,
`extensions[].diagnostics[].doc_url`, `extensions[].diagnostics[].evidence`, `extensions[].layout`,
`extensions[].marketplace`, `extensions[].permissions`, `extensions[].pid`,
`extensions[].provenance`, `extensions[].requires_env`,
`extensions[].trust.warnings[].data_freshness`, `extensions[].trust.warnings[].doc_url`,
`extensions[].trust.warnings[].evidence`, `extensions[].uptime_seconds`

`compozy__goal_control`:

`snapshot.context.nudge_ratio`, `snapshot.context.ratio`, `snapshot.context.reported_at`, `snapshot.context.size`, `snapshot.context.used`, `snapshot.contract_summary`, `snapshot.objective`

`compozy__goal_get`:

`goal.context.nudge_ratio`, `goal.context.ratio`, `goal.context.reported_at`, `goal.context.size`, `goal.context.used`, `goal.contract_summary`, `goal.objective`

`compozy__layout_get`, `compozy__layout_preview`:

`snapshot.closed_entries`, `snapshot.history`

`compozy__loop_configure`, `compozy__loop_inspect`:

`effective_config`

`compozy__loop_create`:

`loop.catalog`, `loop.definition`, `loop.effective_config`, `loop.effective_lifecycle`

`compozy__loop_fork`, `compozy__loop_run`:

`run.inputs`, `run.profile_color`, `run.profile_icon`, `run.profile_name`, `run.reattempt_strategy`,
`run.start_metadata`, `run.started_by_kind`, `run.started_by_ref`, `run.started_origin_kind`,
`run.started_origin_ref`

`compozy__loop_list`:

`loops[].catalog`, `loops[].contract`, `loops[].inputs`, `loops[].start`

`compozy__loop_node_amend`:

`amendment.amended`, `amendment.original`

`compozy__loop_nodes`:

`items[].output.resolved_runtime`

`compozy__loop_requests`:

`items[].context`, `items[].edit_schema`, `items[].expect`, `items[].proposed_preview`, `items[].respond_schema`

`compozy__loop_runs`:

`runs[].inputs`, `runs[].profile_color`, `runs[].profile_icon`, `runs[].profile_name`,
`runs[].reattempt_strategy`, `runs[].start_metadata`, `runs[].started_by_kind`,
`runs[].started_by_ref`, `runs[].started_origin_kind`, `runs[].started_origin_ref`

`compozy__loop_status`:

`amendments[].amended`, `amendments[].original`, `effective_config`, `executed_definition`, `generations[].outputs[].resolved_runtime`, `generations[].verdicts[].criteria[].evidence`, `generations[].verdicts[].criteria[].payload`, `materialized_contract`, `requests[].context`, `requests[].edit_schema`, `requests[].expect`, `requests[].proposed_preview`, `requests[].respond_schema`, `run.inputs`, `run.profile_color`, `run.profile_icon`, `run.profile_name`, `run.reattempt_strategy`, `run.start_metadata`, `run.started_by_kind`, `run.started_by_ref`, `run.started_origin_kind`, `run.started_origin_ref`

`compozy__marketplace_search`:

`items[].category_label`, `items[].icon`, `items[].manage_path`, `items[].published_at`,
`items[].trust.warnings[].data_freshness`, `items[].trust.warnings[].doc_url`,
`items[].trust.warnings[].evidence`, `items[].updated_at`

`compozy__marketplace_sources`:

`sources[].diagnostics[].data_freshness`, `sources[].diagnostics[].doc_url`, `sources[].diagnostics[].evidence`

`compozy__observe_metrics`:

`health.activities[].elapsed_ms`, `health.activities[].elapsed_seconds`,
`health.activities[].idle_seconds`, `health.activities[].last_activity_at`,
`health.activities[].last_activity_detail`, `health.activities[].last_activity_kind`,
`health.activities[].last_progress_at`, `health.activities[].turn_source`,
`health.activities[].turn_started_at`, `health.agent_probes[].checked_at`,
`health.agent_probes[].command`, `health.agent_probes[].duration_ms`,
`health.agent_probes[].executable`, `health.global_db_size_bytes`,
`health.persistence.global_db_size_bytes`, `health.persistence.session_db_size_bytes`,
`health.retention.deleted_event_summaries`, `health.retention.deleted_permission_log_rows`,
`health.retention.deleted_token_stats`, `health.retention.deleted_token_usage_daily`,
`health.retention.last_cutoff_at`, `health.retention.last_sweep_at`,
`health.retention.retention_days`, `health.retention.sweep_interval_seconds`,
`health.session_db_size_bytes`

`compozy__provider_models_curate`:

`apply.agent_name`, `apply.profile`, `apply.scope`, `apply.section`, `apply.workspace_id`, `apply.write_target`, `model.config_options`, `model.context_window`, `model.cost`, `model.max_input_tokens`, `model.max_output_tokens`, `model.reasoning_apply`, `model.reasoning_known`, `model.reasoning_source`, `model.refreshed_at`, `model.release_date`, `model.sources[].priority`, `model.sources[].refreshed_at`

`compozy__provider_models_list`:

`models[].config_options`, `models[].context_window`, `models[].cost`, `models[].max_input_tokens`,
`models[].max_output_tokens`, `models[].reasoning_apply`, `models[].reasoning_known`,
`models[].reasoning_source`, `models[].refreshed_at`, `models[].release_date`,
`models[].sources[].priority`, `models[].sources[].refreshed_at`

`compozy__resources_list`, `compozy__resources_snapshot`:

`records[].spec`

`compozy__session_spawn`:

`permissions`

`compozy__skill_list`, `compozy__skill_search`:

`skills[].description`, `skills[].dir`, `skills[].metadata`, `skills[].provenance`;
`skills[].diagnostics` when all entries are healthy (see below)

`compozy__subagent_capabilities`:

`providers[].models`

`compozy__task_cancel`, `compozy__task_child_create`, `compozy__task_create`, `compozy__task_update`:

`task.auto_enqueue_on_ready`, `task.created_by`, `task.description`, `task.grant_ceiling`,
`task.metadata`, `task.origin`, `task.wake_creator`

`compozy__task_fanout_runs`, `compozy__task_run_list`:

`runs[].claim_token_hash`, `runs[].idempotency_key`, `runs[].metadata`, `runs[].origin`,
`runs[].preferred_capabilities`, `runs[].required_capabilities`

`compozy__task_list`:

`tasks[].auto_enqueue_on_ready`, `tasks[].created_by`, `tasks[].origin`, `tasks[].profile_color`,
`tasks[].profile_icon`, `tasks[].profile_name`, `tasks[].wake_creator`

`compozy__task_read`:

`task.children[].auto_enqueue_on_ready`, `task.children[].created_by`, `task.children[].origin`,
`task.children[].profile_color`, `task.children[].profile_icon`, `task.children[].profile_name`,
`task.children[].wake_creator`, `task.designation_rollups`, `task.events`,
`task.runs[].claim_token_hash`, `task.runs[].designation`, `task.runs[].idempotency_key`,
`task.runs[].metadata`, `task.runs[].origin`, `task.runs[].profile_color`,
`task.runs[].profile_icon`, `task.runs[].profile_name`, `task.summary.auto_enqueue_on_ready`,
`task.summary.created_by`, `task.summary.origin`, `task.summary.profile_color`,
`task.summary.profile_icon`, `task.summary.profile_name`, `task.summary.wake_creator`,
`task.task.auto_enqueue_on_ready`, `task.task.created_by`, `task.task.origin`,
`task.task.profile_color`, `task.task.profile_icon`, `task.task.profile_name`,
`task.task.wake_creator`

`compozy__task_recover`:

`task.auto_enqueue_on_ready`, `task.created_by`, `task.description`, `task.metadata`, `task.origin`,
`task.profile_color`, `task.profile_icon`, `task.profile_name`, `task.wake_creator`

`compozy__task_run_review_list`:

`reviews[].created_at`, `reviews[].review_text`, `reviews[].reviewed_by`, `reviews[].routed_at`,
`reviews[].started_at`, `reviews[].updated_at`

`compozy__task_run_review_request`:

`review.created_at`, `review.review_text`, `review.reviewed_by`, `review.routed_at`, `review.started_at`, `review.updated_at`

`compozy__task_run_review_submit`:

`continuation_run.claim_token_hash`, `continuation_run.idempotency_key`, `continuation_run.metadata`, `continuation_run.origin`, `continuation_run.preferred_capabilities`, `continuation_run.required_capabilities`, `review.created_at`, `review.review_text`, `review.reviewed_by`, `review.routed_at`, `review.started_at`, `review.updated_at`

`compozy__tool_approvals_list`:

`grants[].profile_color`, `grants[].profile_emoji`, `grants[].profile_icon`, `grants[].profile_name`

`compozy__tool_approvals_set`:

`grant.profile_color`, `grant.profile_emoji`, `grant.profile_icon`, `grant.profile_name`

`compozy__tool_list`:

`tools[].decision.agent_policy_result`, `tools[].decision.availability_result`,
`tools[].decision.hook_result`, `tools[].decision.registry_policy_result`,
`tools[].decision.session_policy_result`, `tools[].decision.source_policy_result`,
`tools[].decision.system_permission_mode`, `tools[].decision.visible_to_operator`,
`tools[].decision.visible_to_session`, `tools[].descriptor.concurrency_safe`,
`tools[].descriptor.destructive`, `tools[].descriptor.input_schema_digest`,
`tools[].descriptor.max_result_bytes`, `tools[].descriptor.open_world`,
`tools[].descriptor.output_schema_digest`, `tools[].descriptor.read_only`,
`tools[].descriptor.requires_interaction`, `tools[].descriptor.toolsets`

`compozy__tool_search`:

`tools[].decision.agent_policy_result`, `tools[].decision.availability_result`,
`tools[].decision.hook_result`, `tools[].decision.registry_policy_result`,
`tools[].decision.session_policy_result`, `tools[].decision.source_policy_result`,
`tools[].decision.system_permission_mode`, `tools[].decision.visible_to_operator`,
`tools[].decision.visible_to_session`, `tools[].descriptor.access`, `tools[].descriptor.backend`,
`tools[].descriptor.check_in_writable`, `tools[].descriptor.concurrency_safe`,
`tools[].descriptor.destructive`, `tools[].descriptor.display_title`,
`tools[].descriptor.friendly_verb`, `tools[].descriptor.idempotent`,
`tools[].descriptor.input_error_code`, `tools[].descriptor.input_schema`,
`tools[].descriptor.input_schema_digest`, `tools[].descriptor.max_result_bytes`,
`tools[].descriptor.open_world`, `tools[].descriptor.output_schema`,
`tools[].descriptor.output_schema_digest`, `tools[].descriptor.output_views.compact.schema`,
`tools[].descriptor.output_views.full.schema`, `tools[].descriptor.preview`,
`tools[].descriptor.read_only`, `tools[].descriptor.requires_interaction`,
`tools[].descriptor.reserved_workspace_partition`, `tools[].descriptor.search_hints`,
`tools[].descriptor.source`, `tools[].descriptor.tags`, `tools[].descriptor.toolsets`,
`tools[].descriptor.visibility`

`compozy__workspace_describe`:

`agents[].acp_options`, `agents[].appearance`, `agents[].auto_compact_window`,
`agents[].category_path`, `agents[].command`, `agents[].definition_digest`, `agents[].deny_tools`,
`agents[].effective_runtime`, `agents[].fallback_chain`, `agents[].label`,
`agents[].lean_environment`, `agents[].mcp_servers`, `agents[].permission_rules`,
`agents[].permissions`, `agents[].prompt`, `agents[].resolved_appearance`,
`agents[].session_approval`, `agents[].session_env`, `agents[].shadows`, `agents[].skills`,
`agents[].tools`, `agents[].toolsets`, `agents[].workspace_access`, `providers[].auth_mode`,
`providers[].env_policy`, `providers[].harness`, `providers[].home_policy`,
`providers[].runtime_live_apply`, `providers[].runtime_provider`, `providers[].runtime_strategy`,
`sessions[].activity`, `sessions[].attach_expires_at`, `sessions[].attachable`,
`sessions[].attached_to`, `sessions[].attention_changed_at`, `sessions[].available_commands`,
`sessions[].busy_input`, `sessions[].derivation`, `sessions[].diagnostics`,
`sessions[].effective_permissions`, `sessions[].effective_workspace_access`, `sessions[].escalated`,
`sessions[].folder_id`, `sessions[].health`, `sessions[].instance_id`,
`sessions[].lineage.auto_stop_on_parent`, `sessions[].lineage.notify_creator`,
`sessions[].lineage.origin_agent_name`, `sessions[].lineage.origin_message_id`,
`sessions[].lineage.permission_policy`, `sessions[].lineage.spawn_depth`,
`sessions[].lineage.spawn_role`, `sessions[].linked_work`, `sessions[].monitor_summary`,
`sessions[].parent_title`, `sessions[].process_summary`, `sessions[].profile_archived`,
`sessions[].profile_color`, `sessions[].profile_emoji`, `sessions[].profile_icon`,
`sessions[].profile_name`, `sessions[].pull_request_lookup`, `sessions[].reply_watches`,
`sessions[].returned_from_later_at`, `sessions[].runtime.acp_caps`,
`sessions[].runtime.acp_session_id`, `sessions[].runtime.last_known`, `sessions[].runtime.recovery`,
`sessions[].runtime.requested`, `sessions[].runtime.selected`, `sessions[].runtime.transition`,
`sessions[].scope`, `sessions[].supervision`, `sessions[].verified`, `sessions[].working_dir`,
`sessions[].workspace_path`, `sessions[].worktree_binding`, `skills[].dir`

`compozy__worktree_list`:

`worktrees[].base_ref`, `worktrees[].created_at`, `worktrees[].created_head`,
`worktrees[].profile_color`, `worktrees[].profile_emoji`, `worktrees[].profile_icon`,
`worktrees[].profile_name`, `worktrees[].run_namespace`, `worktrees[].updated_at`

Compact session records retain `stop_cause`, `permission_mode_degraded`,
`attention_dismissible`, `lineage.ttl_expires_at` and `lineage.spawn_budget`.
Compact heartbeat status retains policy `snapshot_id`. Approval grants retain `profile_archived`;
task review records retain `delivery_id`; Loop status retains gate criterion prompts.
Skill list/search omit diagnostics only when every entry is valid and verification passed,
with no warnings, failure or activation reasons; otherwise the entire diagnostic list stays.

### Schema corrections and existing runs

Eight declared schemas now accept fields already returned: `loop_runs`
(`aggregates.historical`); `loop_status` (`generations[].outputs[].session_id`,
`generations[].verdicts[].item_index`,
`requests[].profile_id`, `requests[].workspace_id`); `loop_request` and `loop_requests`
(`profile_id`, `workspace_id`); `loop_nodes` (`items[].workspace_id`,
`items[].output.session_id`); `cmd_palette_invoke` (`profile_lens`);
`tool_approvals_set` and `tool_approvals_list` (`access_scope`). Only `loop_request`
and `cmd_palette_invoke` change single-result output digests; their input digests stay.

Pre-view Loop snapshots translate to the full contract for this release, including the
superseded digests of those eight tools. The translation and superseded-digest table
are removed in the next release after this one (#1462). Existing YAML is not rewritten.
Automation job/trigger schemas do not reference native tool result fields.

The PR inventory records every tool, classification reason and fixture sizes. Those
examples are not production averages. Hosted tools/list with 288 tools and 99 view adopters
shrinks from 1,088,135 to 347,863 bytes after removing output schemas, below the 744,687-byte
pre-feature baseline. The model-facing name, description and inputSchema projection stays
207,320 bytes. These are discovery bytes, not measured model tokens.
The separate Host API projection is unchanged.

##### Sessions recover after you sign in to the provider again

A session no longer stays stuck after its provider account signs out. Before, signing out of a provider CLI such as Claude Code while a session was open made the next turn count through the provider's retry attempts and then hang, even after you signed back in and **Usage** showed the new account; only restarting the daemon brought the session back.

Now a sign-in failure leaves the session waiting for you to sign in. Once the credentials are valid again, the next prompt rebuilds that session's provider process and resumes the conversation, and a provider sign-in check or **Usage** refresh that sees valid credentials recovers the matching sessions too. Other sessions and providers are not touched, and the daemon keeps running.

Migration notes: no action needed.

##### File trees stay readable on deep paths

The file tree in a session's **Changes** panel and in the **Files** app keeps names readable on long, deeply nested paths. Before, names collapsed to a couple of characters with the ellipsis drawn over the text, directory names were clipped on the left, indentation pushed rows against the right edge, and the git status and line counts overlapped the name.

Folders that contain a single folder now collapse into one row, names truncate with one clean ellipsis that keeps the extension, and the status column never overlaps the name. The diff list in **Changes** keeps the file name and its nearest folders visible and shortens the shared prefix instead.

Migration notes: no action needed.

##### Batch session actions match the single-session menu and run in parallel

Selecting several sessions now offers the actions that apply to multiple sessions, using the single-session menu's names. Mark as seen, Make top-level and Copy titles join the selection menu. Batch Stop, Archive, Unarchive, Delete, Mark as seen, Make top-level and Later actions run in parallel instead of one at a time. Batch worktree actions run in parallel too. At most three requests run at once, every running session shows its own progress, and actions that would overlap a running batch are blocked until it finishes.

Migration notes: no action needed.

##### The session list toggle leads the session header

The button that shows or hides the session list now sits first in the session header, before the project name, in every session window. Before, it sat among the actions on the right, and in an always-on session it disappeared once the list was hidden, leaving no way to bring the list back from the header.

The context panel now opens and closes from the context button in the message box, which works as a toggle. A regular session's header actions are **Stop** and **Changes**. A read-only superseded session keeps the header's context toggle because it has no message box. An always-on agent's main session keeps **Always-on**, the **…** menu, and toggles for the **Changes** and context panels while each panel is open.

Migration notes: no action needed; keyboard shortcuts and command palette entries for these panels are unchanged.

## 0.5.5 - 2026-11-09

### Bug Fixes

- Keep SQLite statement journals in memory during write transactions (#1367)
- Hide automation-run sessions from the session list (#1366)
- Make TestSetProcessGroupNiceness deterministic and document the setpriority fork race (#1373)
- Keep session owner snapshots valid while the writer appends WAL frames (#1371)
- Let triage cleanup wait for the full stop ladder before archiving (#1365)
- Keep internal daemon handoff variables out of session and terminal environments (#1364)
- Prevent source executable contention and isolate cooldown fixtures (#1375)
- Keep the Files identity in its window head and route transcript paths to Files tabs (#1378)
- Return main CI to green after the 2026-11-08 merges (#1380)
- Apply Linux launch niceness before exec (#1386)
- Preserve prompt completion across concurrent steering events (#1376)
- Move core WAL restart synchronization to maintenance (#1377)
- Settle automation fires after agent startup failures (#1389)
- Preserve explicitly empty environments through process launch (#1390)
- Wait for archive responses before retiring session windows (#1392)
- Name automation and always-on sessions by origin and keep relative times live (#1391)
- Clear acknowledged always-on agent attention (#1395)
- Retain lifecycle ownership across startup and shutdown races (#1394)
- Recover acknowledged attention without blocking live sessions (#1396)
- Retain startup recovery through process and storage failures (#1398)
- Preserve attention publication ordering and lifetimes (#1401)
- Preserve failed startup event sequences and cleanup ownership (#1404)
- Bind approvals to run identity and explain terminal denials (#1412)

### Features

- Browse the CompozyOS marketplace by category with one-step Add and a curated plugin catalog (#1360)
- Let always-on check-ins call the agent's tools and auto-accept declared proposals (#1385)

### Testing

- Repair check-in proposal pick runtime fixtures (#1406)

### Release Notes

#### Fixes

##### Automation runs stay out of the session list

Sessions started by an automation job or trigger no longer show up in the session list, the board or their counts, and a new run no longer takes the selection. Before, a scheduled run appeared at the top of the list as "New session" with a working spinner while it ran. Each run stays reachable from the Automations run view and through search, and a run that needs you still reaches you through attention toasts and notifications.

To see them, turn on **Show automation runs** in the list's or board's **View options**. Each window remembers the choice. A run you prompted yourself stays on the list. Loop and Task sessions are unchanged. The dock's Sessions launcher now opens your newest own session, never an automation run.

Migration notes: no action needed; existing runs follow the same rule after upgrading. `compozy session list` and `compozy__session_list` keep returning every session. The API does too, unless a client passes the new `exclude_automation=true` query parameter on `GET /api/sessions` or `GET /api/sessions/facets`. `exclude_finished_automation=true` keeps its meaning.

## 0.5.4 - 2026-11-07

### Bug Fixes

- Retain oversized tool results in User sessions (#1322)
- Allow profile moves with stopped subagent descendants (#1321)
- Compare SQLite commit pauses against paired storage tails (#1325)
- Accept fenced proactive triage replies (#1319)
- Preserve managed Goal pause ownership until coordinator settlement (#1329)
- Read proactive check events in heartbeat status (#1332)
- Hold MCP server form errors until a field is touched (#1338)
- Settle expired permissions and stopped session interactions (#1335)
- Keep the CompozyOS desktop window open when Settings restarts the daemon (#1339)
- Compact always-on agent cards and hide deleted agents (#1341)
- Keep dispatched children responsive after definition pauses (#1333)
- Defer oversized invoked skills to skill_view instead of failing dispatch (#1330)
- Refresh MCP tools in open sessions (#1342)
- Preserve permission recovery reports and terminal refusals (#1347)

### Features

- Route new issues through an unattended issue vetter
- Add a desktop download page and header download CTA to the site
- Add daily CompozyOS daemon log triage agent (#1353)
- Add project file explorer, file viewer and session Changes panel (#1351)

### Refactoring

- Rename the workspace always-on agents by their pipeline role

### Testing

- Observe paused child monitor settlement before receipts (#1349)

### Release Notes

#### Fixes

##### A denser Agents list

- **Compact always-on cards.** Always-on agents now use a smaller card: five per row on a wide window instead of three, with the description on one line and status and recent activity at a glance. Twenty agents fit on one screen.
- **Deleted agents are gone.** An always-on agent whose definition was deleted no longer lingers in the list or in the filter counts, and no longer opens a "not found" page.

##### Always-on agents keep working through pauses, renames and failed checks

- **Work dispatched by a paused agent keeps going.** If an always-on agent's definition was deleted or renamed, the sessions it had started stopped receiving their own monitor wakes and messages, and looked like they were just waiting. Those sessions now keep running. When input really is held, the reason and the agent holding it are shown, and the session asks for your attention instead of waiting silently.
- **Proactive checks accept fenced replies.** A check failed with "The proactive check returned an invalid response" when the model wrapped a valid answer in a Markdown code block. Fenced answers are now accepted, and a rejected answer is recorded in the failure report with its contents redacted. A failed check never drops the items it was looking at; the next check sees them again.
- **Heartbeat status opens again.** Reading an always-on agent's heartbeat status failed with `invalid wake event: invalid source "timer"` once proactive checks had run. Check runs now appear in the heartbeat history.
- **Pausing an agent with a running Goal.** Pausing an always-on agent while one of its Goals was finishing a turn could lose track of that pause, so the Goal kept running or could not be resumed. Pause and resume now hold through that window.

##### Restarting CompozyOS from Settings keeps the app open

Some settings ask you to restart CompozyOS. Clicking **Restart** used to close the whole desktop app whenever the restart took more than a few seconds, for example with busy sessions or a data migration, and you had to open it again by hand. The window now stays open. It shows that CompozyOS is restarting, reconnects to the new daemon and returns you to where you were. Runtime updates that restart the daemon get the same treatment.

##### MCP servers reach your open sessions

Adding or signing in to an MCP server could show it as Ready in Settings while a session that was already open still reported it as unavailable. MCP servers declared in your user or profile `mcp.json` could also be missing from new sessions. Open sessions now pick up an MCP server as soon as you add or authorize it, and lose access when you sign out, disable or remove it, without restarting CompozyOS or losing the conversation. Claude sessions refresh their tool list in place. Codex sessions reload at the next turn boundary, because Codex does not yet re-list MCP tools mid-session.

##### Expired permission requests no longer stay pending

A permission request that expired, or whose session was stopped, could stay **pending** for hours. The session kept showing "waiting for auth" with approval buttons that failed. Requests now close when they expire and when their session stops, is force-stopped or crashes, and the session's attention state clears. Requests left over from before a daemon restart are settled when it starts again. Answering one that already closed explains that it expired. Thanks to @zaptoscompany for the detailed report.

##### Smaller fixes

- **Large skills no longer fail the prompt.** Invoking a skill whose instructions are too large for the turn used to fail the whole prompt with "session prompt dispatch is indeterminate". The agent now gets a pointer to read the skill with `skill_view` instead. Thanks to @madtocc for the fix.
- **Large tool results in User sessions.** Oversized results such as a long `skill_view` are now saved and readable in User sessions, not just in projects. Thanks to @zaptoscompany for the report.
- **Moving a session with stopped sub-agents.** A session whose sub-agents are stopped but not archived can now move to another profile.
- **Add MCP server form.** The form no longer shows "required" errors before you type anything. Errors appear after you leave a field empty or try to save.

## 0.5.3 - 2026-11-06

### Bug Fixes

- Show a pending runtime switch on session rows (#1294)
- Allow profile moves with archived descendants (#1299)
- Wake pull request monitors when merge conflicts appear (#1289)
- Keep code_implementer working until its item is done
- Hide session chrome that doesn't apply to always-on main sessions (#1304)
- Defer fallback steering until active tools finish (#1296)
- Enable sign-in for bare OAuth MCP remotes (#1308)
- Let agents attach MCP servers (#1309)
- Align OAuth browser journeys with sign-in action (#1310)
- Keep native CLI sign-in verdicts truthful (#1278)
- Load skill resources in User sessions (#1312)
- Back off provider usage 429s, collect each account once, and re-verify native sign-in after restart (#1307)
- Keep CompozyOS usage aliases on their own account (#1280)

### Features

- Remove retired agent kind compatibility inputs (#1295)
- Add a Marketplace MCPs view with a Plugins | MCPs toggle (#1306)

### Performance Improvements

- Batch forge lookups and refresh displayed branches on demand (#1291)

### Testing

- Give the post-upgrade phase of the destructive-cut reopen test its own budget

### Release Notes

#### Breaking Changes

##### Retired agent kind inputs now report actionable errors

The release after v0.5.2 removes the agent kind input aliases retained since v0.5.1.
Use `always_on` in definitions, CLI flags, HTTP/UDS requests and native creation.

## Migration notes

Persisted `[agents.stays_on]` tables migrate on load to `[agents.always_on]`. Canonical keys
win conflicts; original values and source text are retained as inactive comments. Persisted
AGENT.md files migrate when loaded from any discovery root, including extension roots.
Writable user-owned scalar layouts update only the kind value. Extension packages are never edited. Read-only files and unsupported edit layouts
still decode as `always_on` and log guidance to update the source before v0.6.0.
This single persisted-file shim generation is scheduled for removal in v0.6.0.
CLI/native `agents.stays_on.*` paths still fail with replacement guidance; public creation,
update and duplicate inputs still reject the retired kind. Database rows already migrated in v0.5.1.

- Old kinds fail with `agent_kind_invalid`: "agent kind must be on_demand or always_on (stays_on was renamed to always_on in v0.5.1)".
- Old tables in persisted config files migrate on load; API/config mutation paths reject the retired key.
- Old config paths fail with `removed config key "agents.stays_on.max_proposals": use "agents.always_on.max_proposals"` (with the requested suffix).

No new database migration is needed: v0.5.1 already migrated persisted rows.

#### Fixes

##### Provider usage works with several accounts and profiles

If you run more than one Claude account through provider aliases (for example `claude-mm1` with its own `CLAUDE_CONFIG_DIR`), or use more than one profile, Provider usage now behaves correctly.

- **No more 429 storms.** A rate-limit reply with `Retry-After: 0` made CompozyOS retry right away and get rate-limited again. Every 429 now pauses that account for at least 5 minutes, longer if it repeats.
- **One request per account.** Each profile used to collect the same account separately. Collection is now shared per account, so two profiles no longer double the requests.
- **Aliases show their own account.** An alias whose launch command doesn't set its own account variable used to show the default account's quota. It now shows no usage instead of the wrong one.
- **Toggles and logos for aliases.** Settings → Provider usage lists every eligible alias with an on/off switch and its provider's logo, and you can edit the provider list while collection is off.

##### Provider sign-in status stays accurate

The sign-in badge for CLI providers could be wrong in a few cases. It now reports what is actually true.

- **After a restart.** Sign-in used to show as unverified until a session started or you clicked **Check sign-in**. The daemon now checks each installed CLI provider once in the background after it starts.
- **When the CLI is broken.** A saved **Ready** no longer hides a CLI that can't be found or run.
- **With a different account folder.** A session that signs in with another `HOME`, `CLAUDE_CONFIG_DIR` or `CODEX_HOME` no longer marks the default account as Ready.
- **After a timeout.** A check that timed out is no longer recorded as **Needs login**.
- **Ready looks ready.** The Ready dot in Settings now uses the success color.

##### Smaller fixes

- **Skills in User sessions.** User sessions can read a bundled skill's resource files again. Thanks to @zaptoscompany for the detailed report.
- **Pending model switch is visible.** When you switch a running session to another provider, its sidebar row and board card show `current → next` until the next message applies it.
- **Cleaner always-on sessions.** An always-on agent's main session hides controls that don't apply to it, such as the linked-work chip, Stop session and the sidebar toggles.
- **PR monitors notice merge conflicts.** A session watching a pull request now wakes up once when the PR starts to conflict with its base branch.
- **Moving sessions between profiles.** A session whose sub-sessions are all stopped and archived can now move to another profile.
- **Fewer GitHub calls.** Branch and PR lookups are batched, and branches you're looking at refresh on demand.

##### Steering no longer cancels a running tool

Some providers can't take a message in the middle of a turn. With those, sending a message while the agent was running a tool could cancel the tool right away. CompozyOS now waits until the running tools finish, then delivers your message. It waits at most 45 seconds, which you can change with `session.busy_input.steer_boundary_timeout`. Providers that can take messages mid-turn get them right away, as before.

#### Highlights

##### Sign in to MCP servers, attach them to agents, and find them in the Marketplace

MCP servers are now easier to reach and connect, wherever you start.

- **Sign in to any OAuth remote.** A plain HTTP MCP remote that reported **Needs sign-in** used to offer only Edit, and `compozy mcp login` rejected it. Remotes without custom headers now discover their authorization server and register a client automatically, so **Sign in** just works from Settings and the CLI. The Advanced editor has a working **Use OAuth** toggle. Remotes that authenticate with headers are left alone.
- **Attach MCP servers to an agent.** An agent's Tools sheet showed its MCP servers but could not add one. It now offers **Add MCP server**: pick a configured server or create a new connection. Configured servers are saved by name in the agent's `mcp.json`, so they follow later edits to that server. If the server is removed, it shows **Broken reference**. Secrets stay in your Vault.
- **MCPs in the Marketplace.** A **Plugins | MCPs** toggle next to the Marketplace search opens your MCP servers with the same status, sign-in, edit and remove actions as Settings, plus **Add MCP server**.

## 0.5.2 - 2026-11-04

### Bug Fixes

- Keep generated avatars for bundled always-on agents (#1260)
- Bump next to 16.4.5 (November 2026 security release)
- Stop CompozyOS PR display polling from exhausting the GitHub quota (#1268)
- Attach CompozyOS desktop bootstrap to a live, still-booting daemon (#1255)
- Expose CompozyOS CLI after macOS desktop installation (#1261)
- Remember cross-workspace read consent for always-on agents (#1274)
- Allow script source approval before the first check-in (#1262)
- Show CompozyOS data upgrade progress during coordinated restarts (#1256)
- Make SQLite contention acceptance measure untraced work (#1285)
- Confirm Claude triage models and report configuration rejections (#1276)

### Features

- Override bundled agent permissions without forking its prompt (#1273)

### Performance Improvements

- Bound agent activity reads and batch team pulses (#1288)

### Testing

- Fix loop editor, agent select, inspector and context menu story debt (#1277)

### Release Notes

#### Features

##### Approve a check-in script as soon as it exists

A new or edited check-in script used to ask for approval only after a check had already tried to run it. On a new or paused agent, that check never came, so the script stayed at "Not checked yet" with nothing to approve.

- **Approve right away.** The Heartbeat page shows a "needs your approval" notice for each waiting script as soon as it exists, with its size, when it last changed, and an Open script action in the desktop app.
- **Approve from the bell.** The menubar bell lists scripts waiting for approval, and you can approve them from there.
- **Paused agents.** On a paused agent, an approved script runs as soon as you resume it.

Approval is still operator-only and tied to the script's exact contents.

##### Change a bundled agent's permissions without copying it

You no longer need to copy a bundled or extension agent's whole `AGENT.md` just to run it with different permissions or a different model. Override only the fields you need in `config.toml`:

```toml
[agents.overrides.orchestrator]
permissions = "approve-all"
# provider, model, reasoning_effort and speed are optional
```

The override applies to whichever definition of that agent is in effect: workspace, global, extension or built-in. Everything you don't set, including the prompt, appearance, tools, skills and MCP servers, keeps following the original, so package updates still reach you. Agents can't change this setting themselves.

#### Fixes

##### The compozy command works after installing the macOS app

Installing CompozyOS from the DMG ran the runtime but left no `compozy` command in your terminal. Only sessions inside the app could find it.

On first launch, the macOS app now links `compozy` into `/usr/local/bin`, or into `~/.local/bin` when that folder is already on your shell's PATH. If it needs administrator rights, it asks first. If the link is missing, use **Install compozy Command…** in the CompozyOS menu to add it. Existing commands are never overwritten. App updates keep the command working without reinstalling, and `compozy --version` now works too.

##### Smaller fixes

- **Claude check-ins work again.** Hidden check-in triage on Claude always-on agents no longer fails with `provider did not confirm config option "model"`. Configuration rejections are now reported as such, instead of counting toward the automatic pause.
- **Faster Agents pages.** The Agents team and agent profiles load their activity in a few grouped reads instead of one scan per member and workspace. Pages that took 2–3 seconds now open without the CPU spike.
- **Bundled agents keep their avatars.** Bundled always-on agents such as the Orchestrator show their generated avatar again instead of a generic icon.
- **Security update.** The web UI uses Next.js 16.4.5, the November 2026 security release.

##### Long data upgrades show progress instead of looking stuck

The first start after upgrading could spend several minutes moving telemetry out of a large database. During that time the desktop app sat on "Preparing CompozyOS" with no sign of progress, and quitting it made the upgrade look failed.

- **Visible progress.** The desktop boot screen now shows "Upgrading data…" with a progress bar, and `compozy daemon bootstrap` reports "Upgrading CompozyOS data (N%)", while that one-time move runs.
- **No false failures.** If the desktop app starts while a CompozyOS runtime is still booting, it now waits for that runtime instead of trying five more launches and reporting a failure.

#### Highlights

##### PR badges no longer use up your GitHub quota

CompozyOS shows a pull request badge on every session and worktree. To keep those badges current, the daemon polled GitHub with your own `gh` login, and that polling alone could exhaust the 5,000 requests/hour that you, `gh` and your agents share. Once the quota ran out, `gh` commands and agents started failing with rate-limit errors.

- **Only live worktrees refresh.** Removed, dismissed and missing worktrees keep showing their last known PR without calling GitHub.
- **Fewer checks for quiet branches.** A branch with no PR is rechecked after 10 minutes, then less often (up to an hour) while it still has none. A merged or closed PR is rechecked every 30 minutes. Open PRs still refresh every minute.
- **No more refresh loops.** A refresh that changes nothing no longer triggers another refresh, and repository capability lookups are cached.

## 0.5.1 - 2026-11-04

### Bug Fixes

- Let the mouse wheel scroll the transcript over Mermaid diagrams (#1176)
- Apply the normal removal policy when a worktree's base ref was deleted (#1177)
- Stop reporting a lost wake-up when a session cancels its own monitor (#1190)
- Keep session_prompt output schema in sync with its receipt (#1188)
- Open a profile-scoped agent in its own profile from All profiles (#1189)
- Close another profile's session windows when switching into a profile (#1197)
- Show N linked PRs instead of one PR chip plus +N in the session header (#1207)
- Offer Add stays-on agent from the session list toolbar (#1187)
- Pick a stays-on agent's model inline on its home (#1201)
- Stop stays-on agents asking for every CompozyOS tool call (#1206)
- Allow comparison and logic builtins in CompozyOS Loop templates (#1213)
- Require approval for destructive session profile moves
- Compare Loop template numbers exactly
- Apply review follow-ups to profile-switch window sweep (#1221)
- Start the CompozyOS daemon when a profile is archived (#1214)
- Save agent avatar and color changes and never fail an agent read on appearance (#1208)
- Reject unsupported agent avatar backgrounds and clarify validation
- Resume a desk's interrupted profile-switch sweep
- Align generated clients and validation after main merges
- Cover profile-switch rollback during owner reads
- Preserve newer session attention when marking it seen
- Enforce session profile on workspace routes (#1218)
- Scope the command palette client directory to the caller's profile (#1217)
- Keep document-wide streams and queued clicks out of the HTTP/1.1 pool (#1212)
- Validate window manager bindings in the client profile
- Declutter the session list rows and give built-in agents icons (#1215)
- Preserve scoped session row identity and accessible runtime details
- Bound CI change detection to compared commits
- Match subagent navigation against accessible runtime labels
- Recover an interrupted move to another profile after a daemon restart (#1222)
- Let agent duplicate drop an unsupported saved appearance (#1225)
- Keep session row actions working after a profile rename (#1228)
- Close another profile's terminal, agent and automation windows on a profile switch (#1226)
- Sweep a desk again when an owner read failed during a profile switch (follow-up from #1221)
- Preserve provider auth recovery boundaries
- Keep an encoded colon in a file href's name (follow-up from #1223)
- Name gallery runtimes like the live row, no model for provider-only (follow-up from #1215)
- Reset the declutter draft thread segment on direction switch (follow-up from #1215)
- Draw the built-in General icon before the agent catalog loads (follow-up from #1215)
- Apply one all_profiles read contract to terminal, agent-instance and agent reads (#1238)
- Use a non-auth ACP error for rate-limit recovery fixture
- Advertise the model in the desktop open-paths fixture
- Format profile authority regression tests
- Omit HTTP-only SDK examples for UDS profile capture
- Simplify profiling test context error selector
- Select the agent runtime after its creation scope
- Preserve palette catalog writes and refresh User catalogs
- Assert always-on agent creation succeeds
- Preserve agent runtime when changing creation scope
- Exercise runtime retention across agent scope changes
- Isolate skill refresh failures and scope catalog diagnostics
- Classify agent exits during daemon shutdown as interrupted, not crashed (#1245)
- Repair CI diagnostics and scope agent page title assertions
- Satisfy scoped Go lint after catalog performance changes
- Preserve revocation errors on canceled mutation requests
- Resolve native instance creation approval in integration journey
- Keep one page heading in agent setup editors
- Assert unique headings after correcting agent editor hierarchy
- Preserve canceled turns across daemon restart races
- Address PR review feedback on the Check-ins source UI
- Harden heartbeat source polling and SDK compatibility
- Preserve optional heartbeat source fields in extension SDK
- Retain persisted heartbeat hook cancellation reason in regression
- Keep extension runtime within the source size limit
- Register safe file reads in heartbeat source boundaries
- Format source status client contract coverage
- Collect usage for provider aliases and keep live native_cli sign-in verdicts (#1250)
- Reject ambiguous usage routes and edit refreshed provider settings
- Preserve heartbeat contract names while satisfying focused lint
- Persist restart skip before acknowledging shutdown cancellation
- Align source fixtures with profile ownership and post-poll skips
- Verify heartbeat source provide conformance in SDK integration
- Align provider auth contract coverage with probe timestamps
- Keep shutdown cancellation responsive without resuming canceled turns
- Decode instance response envelopes in source catalog coverage
- Allow telemetry for registered workspace identities after deletion
- Bound checkpoint shutdown and reject reduced benchmark throughput
- Preserve overflow proposal details in check-in reports
- Read durable cancellation marker envelopes during restart recovery
- Verify telemetry ownership after workspace re-registration
- Seed historical workspace fixtures before head migrations
- Preserve workspace registration before telemetry migration
- Isolate automation history fixture from recursive stop triggers
- Preserve agent error exports in settings skills mock

### Features

- Move a session to another profile (#1205)
- Mark a session's Needs you as seen (#1210)
- Open transcript file paths in the editor from the CompozyOS desktop app (#1223)
- Wait for a lost provider sign-in and resume the turn (#1229)
- Capture daemon runtime profiles over UDS (#1240)
- Rename the Stays on agent kind to Always-on and align permission and setup labels (#1237)
- Let always-on agents check external sources on each check-in (#1247)

### Performance Improvements

- Reduce repeated skill, catalog and cache work (#1244)
- Gate stream-covered interaction polls on catalog stream status (#1246)
- Isolate telemetry and shorten SQLite write locks (#1241)

### Refactoring

- Import profile owner helpers from the profiles barrel (follow-up from #1215)

### Testing

- Synchronize reply-watch integration waits on runtime edges (#1178)
- Cover a fresh derive that names the matching source profile (follow-up from #1218)
- Assert a profile move carries messages and names its recovery (follow-up from #1205)
- Assert the 8s window-manager command deadline (follow-up from #1212)
- Cover mark-seen profile refusal and retained failure (follow-up from #1210)
- Order two JSON number operands numerically (follow-up from #1213)
- Keep a valid saved appearance in the instance projection (follow-up from #1208)
- Assert move result fields and reach the sessionless move guard (follow-up from #1205)
- Record runtime writes in the owner-profile route matrix (follow-up from #1218)
- Cover the committed move response when enrichment fails (follow-up from #1205)
- Assert the exact TOON moved header and value order (follow-up from #1205)
- Return and store the requested worktree ID on create (follow-up from #1222)
- Resume terminal catalog WebSocket streams from last_event_id (follow-up from #1212)
- Format follow-up tests for the line-length lint
- Resume the aggregate terminal stream with its selection-bound cursor (follow-up from #1212)

### Release Notes

#### Features

##### Always-on agents check external sources on each check-in

An always-on agent can now watch something outside CompozyOS, such as new GitHub issues, without paying for a model turn every time it looks. Declare **check-in sources** in `HEARTBEAT.md` under `context.sources`. On each check-in CompozyOS asks every source what is new, without a model, and starts the read-only check only when a source or a built-in fact returned something new. An empty or unchanged result never starts a model turn.

```yaml
context:
  sources:
    - id: new-issues
      kind: forge-github/issues
      with:
        repo: compozy/compozy
        labels: [bug]
```

- **Two kinds of source.** Extensions provide source kinds through the new `heartbeat.source` provide surface, and the bundled `forge-github` extension ships `forge-github/issues`. You can also put your own scripts in the agent's `sources/` folder.
- **Scripts run only after you approve them.** CompozyOS runs a script only when its exact hash matches your approval, and editing the script needs a new approval. Approve with `compozy agent heartbeat sources approve <agent> <script>`, revoke with `compozy agent heartbeat sources revoke`, or use the Check-ins page. Agents can't approve scripts.
- **Nothing is missed.** A source's position advances only after a check has seen its items, so a failed or interrupted check sees the same items again. A source that has more items wakes the agent again at `agents.heartbeat.min_interval`.
- **Failures are visible.** Each source reports a typed error and backs off on its own. After `failure_threshold` failures in a row, the check-in report says so.
- **Where to find it:** `compozy agent heartbeat sources <agent>`, `sources` on `compozy agent instance show` and `check --dry-run`, the native tool `compozy__agent_heartbeat_sources`, the Check-ins page (add, edit, remove and approve sources), and Go/TS SDK helpers with a `heartbeat-source-go` scaffold. The new guide "Watch new GitHub issues" walks through a setup.
- **Config:** `[agents.heartbeat.sources]` sets `scripts_enabled`, `timeout`, `max_concurrent_polls`, `max_per_agent`, `max_items`, `max_output_bytes`, `max_state_bytes`, `failure_threshold` and `env_allow`. It is daemon-wide and needs a restart.

Agents without sources work as before.

### Migration notes

- The daemon applies two new database migrations at startup. No existing row or file changes.
- Older daemons reject `context.sources`. Upgrade every daemon that reads a `HEARTBEAT.md` before you add sources to it.

##### Capture runtime profiles from a running daemon

When the daemon is slow or busy, you can now capture a Go runtime profile from it without restarting. Run `compozy daemon profile <kind> --file <path>`, where `<kind>` is `cpu`, `heap`, `allocs`, `goroutine`, `mutex`, `block` or `threadcreate`.

```bash
compozy daemon profile cpu --seconds 30 --file cpu.pprof
go tool pprof -tagfocus session_id=<session-id> cpu.pprof
```

- CPU, mutex and block captures sample for 1 to 120 seconds (30 by default). Mutex and block sampling is on only during the capture. Only one CPU capture runs at a time; another returns `profile_busy`.
- Profiles are labeled by session, provider, tool and route, so you can narrow one to a single session. They don't include prompts, file contents, tool arguments or query strings.
- The file is written with owner-only permissions, and an existing file is kept if the capture fails.

This command is experimental. It works only over the local daemon socket: the `GET /api/daemon/profile/{kind}` route isn't served over HTTP or the Gateway, and app tokens can't use it.

##### Mark a session's Needs you as seen

A session in **Needs you** used to stay there until something changed, even after you had looked at it, and a failed session stayed until you archived it. Now you can mark it as seen from the session row menu, the Kanban card, or the button in the session header.

- **What it clears:** a turn that ended early with no pull request and no open work, a session back from Later, and a failed session. A failed session then reads as stopped and keeps its failure record. The next failure, early stop or Later return raises Needs you again.
- **What it keeps:** a pending permission, a question waiting for your answer, a missing provider sign-in, or a stop CompozyOS couldn't confirm still need you. Marking those as seen is refused, and the refusal names the answer still owed.
- Marking a child session as seen never wakes its parent.
- **From the terminal and agents:** `compozy session mark-seen <id>`, the native tool `compozy__session_mark_seen`, and HTTP/UDS `POST /api/workspaces/{workspace_id}/sessions/{session_id}/mark-seen`. A refusal returns `attention_requires_action`. Session payloads gain `attention_dismissible`, which is true only while the current Needs you can be marked as seen.

### Migration notes

The daemon applies a new database migration at startup. Existing sessions are unchanged.

##### Move a session to another profile

A session started in the wrong profile can now move to another one. **Move to profile** copies a stopped, top-level session into another active profile and archives the original. The copy keeps the agent, title and conversation, and uses the target profile's agents, credentials and config when it starts. The original keeps its history and past usage in its own profile.

- **Where:** the session row menu (**Move to profile**), `compozy session move-to-profile <id> <profile>`, and HTTP/UDS `POST /api/workspaces/{workspace_id}/sessions/{session_id}/move-to-profile`. Agents use `compozy__session_move_to_profile`, which needs the unrestricted workspace-access grant and can't move the agent's own session.
- **Worktrees move too.** A session bound to a worktree gets a new worktree on the same branch in the target profile. Every commit, including unpushed ones, stays on the branch.
- **What is refused:** running sessions (stop them first), sessions with child sessions, worktrees with uncommitted changes, and worktrees shared with another session. Each refusal returns a `session_move_to_profile_*` error that names the rule.
- **Interrupted moves recover.** If a move fails partway, CompozyOS rolls it back. If the daemon stops in the middle, it finishes or rolls back the move at the next start. The session and its branch are never deleted.

`compozy session move` still moves a session between folders.

### Migration notes

- The daemon applies a new database migration at startup. Existing worktrees keep their behavior.
- Deleting a session now returns 409 while a move of that session is still being recovered. It succeeds once the move settles at the next daemon start or the next move of that session.

##### Open transcript file paths in your editor from the desktop app

Agents often name files in their replies, such as `internal/mcp/hosted_proxy.go:42`. In the CompozyOS desktop app, **Cmd+click** (macOS) or **Ctrl+click** (Windows and Linux) a file path in an assistant message to open it at that line in your editor. An **Open in editor** button also appears on hover or focus.

- CompozyOS detects paths in inline code and in links whose whole text is a path, with an optional `:line` or `:line:col`. Plain text isn't detected.
- Relative paths resolve against the session's working directory, then its worktree, then the project root.
- **Choose the editor** in **Settings › General › Editor command**, or run `compozy config set desktop.editor_command 'code -g {path}:{line}:{col}'`. The value is a command template with `{path}`, `{line}` and `{col}`. Left empty, the system text editor opens the file, without line support.
- Files outside the session's worktree or project, and credential folders such as `~/.ssh` and `~/.aws`, ask you to confirm first. The dialog shows the full path, and Cancel is the default.
- The browser and remote clients (LAN, phone, Gateway) show paths as before and can't start anything on the daemon's machine.

`desktop.editor_command` is set per machine; project and profile config can't set it, and agents can't change it. Single-session reads gain a read-only `working_dir` field.

##### Turns wait for a lost provider sign-in and then continue

Switching accounts in a provider CLI, such as signing out of a Claude Code or Codex account near its limit and into another, used to fail every session that sent a prompt in that moment with `Authentication required`. You then had to resume each one by hand. Now a turn that loses the provider sign-in waits for it to come back and continues by itself, for every ACP provider.

- The session shows "Waiting for the provider sign-in…" with "Retrying automatically · Attempt N of M".
- Retries start after 15 seconds and double up to one a minute, for up to 10 minutes.
- A turn that hadn't started work is sent again as it was. A turn that had already started work gets a short note that the sign-in dropped and that it should check what is done before repeating anything. Your message is never recorded twice.
- If the sign-in doesn't come back in time, the turn fails as it did before. Later turns in that session then fail right away until one completes, instead of each waiting again. Cancelling the prompt ends the wait.
- Session reads show the cause in `runtime.recovery.reason` (`provider_auth` or `runtime_exit`). The existing `session.runtime_recovery.*` hooks also fire for these waits.

Configure it in the new global-only `[session.auth_recovery]` table (`enabled`, `window`, `initial_delay`, `max_delay`). It needs a restart. Set `session.auth_recovery.enabled = false` to fail right away, as before.

#### Fixes

##### Always-on agents run unattended at Accept edits and Auto-review

An always-on agent at **Accept edits** (`approve-edits`) or **Auto-review** (`auto`) used to ask you before almost every CompozyOS tool call, including monitors, child sessions, worktrees, status reads and skill reads. The built-in Orchestrator couldn't run unattended unless you copied it at **Full access**.

- At those levels, CompozyOS tools that change things without destroying them now run without asking. Examples are creating sessions and worktrees, binding a worktree, renaming and linking sessions, task bookkeeping and layouts.
- These still ask: destructive and open-world tools, terminal commands, Loop and Automation tools, config, tool approvals, hooks, extensions, provider model changes, and creating, pausing or resuming agents.
- A call you approve at the provider prompt is no longer asked about a second time.
- CompozyOS tools now follow the session's own permission level, the same level the provider uses.
- The built-in Orchestrator now ships with `permissions: auto`.

`compozy__session_create` runs without asking at these levels and starts the child at the target agent's own level, which can be higher than the caller's.

Other always-on agent fixes:

- The **Model** row on an agent's home is now the model picker itself. A change saves at once, and **Use default** clears the agent's own choice.
- **Add always-on agent** is in the session list toolbar `+` in every view, not only in a project row.
- Changing an agent's avatar or color from its profile header saves again instead of failing with `invalid agent definition appearance`. An unsupported saved appearance no longer fails an agent read or `compozy agent duplicate`; the copy gets the default face.
- Cancelling your own monitor with `compozy__monitor_cancel` no longer reports "A wake-up didn't arrive".

##### Stopping the daemon no longer records running agents as crashed

When the daemon was stopped from outside while a session was mid-turn, for example by logging out of the OS, shutting down or quitting the desktop app, the session was recorded as failed with "ACP subprocess exited unexpectedly". That also wrote a crash bundle, fired `agent.crashed`, tried to restart the agent and sent the parent a `failed` wake.

Now an agent that exits while the daemon is shutting down is recorded as stopped by the daemon. No crash bundle or `agent.crashed` follows, the daemon doesn't restart agents while it stops, and a parent gets a `stopped` wake. After a restart, the interrupted turn still continues. An agent that exits while the daemon keeps running is still a crash.

##### Less repeated work when many sessions run

A round of fixes from a performance review of many sessions running at once.

- **Clicks no longer stall in the desktop app.** Clicks on sessions and window tabs could hang for tens of seconds and then apply all at once, with "Can't save window layout — retrying". Three long-lived streams held half of the browser's connections; they now use WebSocket. A window command still waiting after 8 seconds is dropped instead of replayed.
- **Skills are reparsed only when they change.** A failed extension refresh no longer leaves skill discovery stale, and healthy profiles and projects stay usable when one fails.
- **Fewer catalog reads and writes.** Window transcripts follow the 5-second refresh window, cached catalogs are written only when they change, and pending-answer views refresh from the live stream instead of polling every 5 or 15 seconds.
- **Model discovery stops retrying sources that can't work,** such as a missing CLI. **Refresh** still tries them, and temporary failures still retry, backing off to at most 2 hours.
- **The desktop app caps its HTTP cache at 256 MiB** and trims a larger one at launch. Your data and sign-ins are kept.
- **Cancelled requests return 499** and no longer log as server errors.

##### Many sessions no longer wait on one database lock

With around 30 active sessions, transcript updates, session health, model refreshes, process checks and a large event-summary log all waited on the same SQLite resources, so the app and agents slowed down together. CompozyOS now keeps that work apart.

- Interactive writes, such as sending a prompt or changing a session, go ahead of background work, which waits in a bounded queue.
- Global, profile and session reads have their own read pools, and transcript work is prepared before it takes the write lock.
- Session health is written in batches every 500 ms and flushed on a clean shutdown.
- Event summaries move to their own database, `$COMPOZY_HOME/compozy.db.telemetry.db`, which has its own write lock.

CLI commands, HTTP/UDS routes, native tools, Observe filters and cursors, hooks and config keys are unchanged.

### Migration notes

- On the first start after the upgrade, the daemon moves existing event summaries into `compozy.db.telemetry.db` in small batches and checks every row before it removes the old copy. On a large installation this first start takes longer and needs disk space for the new file. An interrupted move resumes at the next start.
- Back up and restore `compozy.db`, `compozy.db.telemetry.db` and their `-wal` and `-shm` files together. The two databases carry a matching identity. If the telemetry file is missing, empty or comes from another installation, the daemon refuses to start instead of replacing it; restore both files from the same backup. See **Operations › Database** for a live backup recipe.

##### Profiles stay separate across windows, routes and reads

A review of how profiles are kept apart found and closed several gaps.

- **Switching profiles closes the other profile's windows.** A session, terminal, agent or automation window opened under **All profiles** no longer stays on screen with "This session belongs to …" after you switch into one profile. It leaves the desk without stopping anything, so another profile's terminal keeps running, and you can reopen the window.
- **Agents open in their own profile.** Opening an always-on agent owned by another profile from All profiles no longer shows "Agent not found". Its window, **New session** and **Duplicate** use the agent's profile.
- **Routes check the session's profile.** Project session routes (prompt, transcript, stream, usage and the rest) now return 404 for a session owned by another profile when you select a profile. `all_profiles=true` allows reads and refuses writes with `profile_selection_conflict`. Without a selector, a route still uses the session's own profile.
- **Agent-instance writes refuse `all_profiles=true`.** Pause, resume, check, archive and the other instance writes can no longer reach another profile's instance through the aggregate.
- **One rule for `all_profiles` reads.** Terminal lists, details, streams and downloads, agent-instance lists and details, and the native tools `compozy__agent_list`, `compozy__agent_instance_get`, `compozy__agent_instance_list` and `compozy__agent_activity` accept `all_profiles` the same way, with rows labeled by `profile_name`. The instance list no longer returns 422.
- **The command palette sees only your profile's clients.** A palette call can no longer list, read or send commands to a browser tab open on another profile. `compozy cmd-palette clients --all-profiles` and `GET /api/cmd-palette/clients?all_profiles=true` still list every profile.
- **Renaming a profile keeps row actions working.** Rename, archive, Later and Move to profile on that profile's sessions no longer fail with `profile_not_found` until a reload.
- **An archived profile no longer stops the daemon from starting.** The daemon used to exit with `start provider usage: profile "<name>" is archived`, which left the desktop app on its boot error screen.

### Migration notes

Scripts that called project session routes with `profile=<other>` for a session owned by a different profile now get 404. Name the owning profile, leave the selector out, or use `all_profiles=true` for reads. `GET /api/cmd-palette/clients` now defaults to your profile; pass `all_profiles=true` for the old list.

##### Provider usage for extra accounts and verified native CLI sign-ins

Two fixes for running more than one native CLI account.

- **Usage for custom providers.** A custom provider that points at a built-in, such as a second Claude account with `runtime_provider = "claude"` and `auth_mode = "native_cli"`, used to show `unsupported` / `no_collector` in Provider usage. It now uses the matching collector and shows as its own row. Usage collection also applies an `env NAME=value … cmd` launch prefix, so each account reads its own config folder, such as `CLAUDE_CONFIG_DIR=~/.claude-mm1`, instead of mixing with your main account.
- **"Sign-in unverified" no longer sticks.** Settings › Providers and `compozy provider list` showed "Sign-in unverified" for every `native_cli` provider, even right after a sign-in check passed. The daemon now remembers the last result from `compozy provider auth status`, from **Check sign-in**, and from session starts, and shows when it checked. **Check sign-in** now checks in place instead of opening the editor. Changing the provider's config, or restarting the daemon, clears the remembered result.

##### Smaller fixes

- **Mermaid diagrams:** the mouse wheel scrolls the transcript when the pointer is over a diagram.
- **Worktrees:** `compozy worktree remove` works when the worktree's base branch was merged and deleted, instead of failing with `worktree_safety_check_failed`. It checks for commits no other branch, tag or remote keeps.
- **Agents sending prompts:** `compozy__session_prompt` no longer returns a schema error for a prompt that was queued, held or sent to another session. The prompt was always delivered.
- **Loop templates** accept `eq`, `ne`, `lt`, `le`, `gt`, `ge`, `not`, `and` and `or`, so a step can see which gate rejected the last attempt.
- **Session list:** rows are less crowded, and built-in agents have icons.
- **Session header:** a session with several linked pull requests shows one "N linked PRs" chip that opens the list, instead of one PR plus `+N`.

#### Highlights

##### Stays on is now Always-on in v0.5.1

The agent kind that keeps running on its own is now called **Always-on**, and its value is `always_on`. Every CompozyOS surface uses the new name: the app, the CLI, `config.toml`, HTTP/UDS, native tools, the SDKs, the official skill, and the docs. On-demand agents are unchanged. The app now also uses the labels other agent tools use for permission levels and agent setup:

- Permission levels: **Accept edits** (`approve-edits`, was "Edit on its own"), **Auto-review** (`auto`, was "Let a reviewer decide"), and **Full access** (`approve-all`, was "Never ask"). Wire values are unchanged.
- The agent page section is **Setup**: Instructions, Model, Heartbeat, Memory, Tools, and Permissions. A scheduled check now reads "heartbeat". Page URLs are unchanged.

### Migration notes

v0.5.1 upgrades in place: v0.5.0 files, config, request values, and stored rows keep working through v0.5.1. Readers of emitted `kind`, reason, and error values must update now (see below). Every alias below is removed in **the release after v0.5.2**.

- **Update the daemon together with the CLI.** The CLI doesn't check the daemon's version. A v0.5.1 CLI always sends `always_on`, which a v0.5.0 daemon rejects.
- **AGENT.md `kind: stays_on` → `kind: always_on`.** The old value loads as `always_on` through v0.5.1, and the daemon logs one warning per file. On boot, the daemon rewrites the `kind` value of every AGENT.md under `$COMPOZY_HOME/agents` and `$COMPOZY_HOME/profiles/<profile>/agents`. It changes no other byte and logs each rewrite and each skip. AGENT.md files in a repository, a workspace profile, or an extension are never rewritten, so edit those yourself before upgrading beyond v0.5.2.
- **`[agents.stays_on]` → `[agents.always_on]`.** The old table is read with one warning per process, and a key set in `[agents.always_on]` wins. `compozy config get|set|unset` and `compozy__config_*` accept `agents.stays_on.*` paths, warn, and operate on `agents.always_on.*`. `unset` through either spelling clears the key from both tables in the file it edits. Defaults are unchanged.
- **`--kind stays_on` → `--kind always_on`.** The CLI accepts the old value with a stderr warning.
- **Request enums vs. emitted values.** Request `kind` fields (create, update, duplicate, its `overrides.kind`, and `compozy__agent_create`) accept `on_demand`, `always_on`, or the deprecated `stays_on`. The generated TypeScript and Go request types widen to match. Responses, events, tool results, and CLI `-o json` emit `always_on` from this release on, so readers that compare `kind` to `stays_on` break now.
- **`definition_not_stays_on` → `definition_not_always_on`.** This changes at once in the instance API `pause_reason` field, the instance check `gate` (`compozy agent instance check` and `compozy__agent_instance_check`), the check-in history `reason`, and the `agent.instance.*` hook payload `reason`. Stored rows are migrated. Hook consumers that compare the old value break.
- **`agent_not_stays_on` → `agent_not_always_on`.** The error code changes at once. The experimental agent memory routes break with no compatibility window.
- **Startup section `stays_on_doctrine` → `always_on_doctrine`.** The tag is now `<compozy-always-on-doctrine>`. Startup-section diagnostics show the new name.
- **Permission labels.** Only the labels changed. `deny-all`, `approve-reads`, `approve-edits`, `auto`, and `approve-all` are unchanged in files, config, and the API.
- **The release after v0.5.2 removes every shim.** That covers the `stays_on` kind alias, `[agents.stays_on]`, the `agents.stays_on.*` paths, the `stays_on` request enum value, and the boot rewrite. After that, `stays_on` fails with an error that names `always_on`.

## 0.5.0 - 2026-11-03

### Bug Fixes

- Deliver late hosted MCP tools and bound projection discovery (#1135)
- Recover cold npm adapter starts before ACP initialization (#1136)
- Recover superseded extensions and interrupted installs (#1137)
- Preserve shared composer images and recover missing attachments (#1144)
- Strip label prefixes from automatic session titles (#1145)
- Keep QA provider credentials opt-in and remove lab copies on teardown (#1150)
- Run stays-on agents at their configured permission level (#1157)
- Keep allowed permission receipts with their tool (#1158)
- Coalesce monitor wakes outside the operator input queue (#1159)
- Suspend Goal turns while external work is pending (#1151)
- Resolve merge train review findings on main
- Claim subagent wakes parked during a parent resume
- Release Goal waits after wait-mode children and keep wakes in generation
- Clear the remaining main lint and integration failures
- Keep finished automation groups reachable from a grouped search
- Keep the linked work list open after an unlink leaves one item
- Keep the linked work list open when Undo is pressed in its toast
- Use CompozyOS product language and format the skill references
- Close cross-scope review gaps in approve-all session reads (#1173)
- Keep store failures out of the masked profile conflict
- Repair main CI after the stays-on merge
- Install an approved skill before recording the approval
- Use CompozyOS product language in the permissions draft
- Keep scenario-configured model discovery in mock-agent E2E daemons
- Drop the builtin reviewer mode when a provider is routed to another runtime
- Match attributed delegated child prompts in the subagent CLI fixture
- Match the attributed delegated child prompt in the update work fixture
- Keep permission requests lost to a disconnect askable after recovery

### Features

- Let archive and delete include child sessions (#1131)
- Add one View options menu with Collapse all and Kanban lane folds (#1133)
- Add stays-on agents and agent identity
- Reveal subagent model, kind and activity in the composer panel (#1147)
- Let a session monitor wait on other sessions (#1146)
- Add a pull_request session monitor (#1156)
- Simplify spec-cycle to agents and spec authoring (#1152)
- **BREAKING:** simplify spec-cycle to agents and spec authoring (#1152)
- Hide finished automation sessions from the default list (#1163)
- Link worktrees, branches and pull requests to sessions (#1161)
- Let approve-all sessions read sessions across workspaces and profiles (#1171)
- Make GitHub Copilot CLI a first-class provider (#1170)
- Make stays-on agents safe to leave running (#1174)

### Performance Improvements

- Improve responsiveness under concurrent sessions (#1141)

### Refactoring

- Extract the skill approval ledger write

### Testing

- Stop the stale-entry promotion hook from blocking its dispatch
- Align integration expectations with merged Goal and instance contracts
- Expect the authored level after instance context replacement

### Release Notes

#### Breaking Changes

##### Spec delivery moves from Loops to agents

The `spec-cycle` extension now ships 4 agents and 2 skills, with no Loops and no tools. Deliver a spec by starting `spec_conductor`, and hand small work to the stays-on `orchestrator`, which stops for your approval when it writes unless you give it a higher level. Each agent carries its own procedure, so picking the agent is enough.

- `cy-create-spec` now writes `_slices.md` and offers peer review after you approve a spec.
- A new check-in source, `work_log`, surfaces accepted work in `.compozy/work-log.md` that never started.
- Batuta leaves the catalog because it is built on the removed Loops. An installed copy keeps loading, and only `batuta-deliver` fails when run.

### Migration

This is a hard cut with no deprecation window, so the resources below are gone in this release. Upgrading needs no manual step: CompozyOS starts normally, and nothing under `~/.compozy` needs deleting. Existing sessions, automations, stored Loop overrides and `.compozy/tasks` files are kept.

| Removed                                                                             | Use instead                               |
| ----------------------------------------------------------------------------------- | ----------------------------------------- |
| Loop `implement-tasks`                                                              | Agent `spec_conductor`                    |
| Loop `review-and-fix`                                                               | Agent `reviewer`, then `code_implementer` |
| Agent `review_fixer`                                                                | Agent `code_implementer`                  |
| `ext__spec_cycle__import_tasks`                                                     | `_slices.md` read by `spec_conductor`     |
| `ext__spec_cycle__write_review_artifacts`, `ext__spec_cycle__finalize_review_round` | Agent `reviewer` findings file            |
| Skill `cy-create-tasks`                                                             | `_slices.md` in `cy-create-spec`          |
| Skills `cy-execute-task`, `cy-final-verify`, `cy-workflow-memory`                   | Agent `code_implementer`                  |
| Skill `cy-orchestrate-tasks`                                                        | Agent `spec_conductor`                    |
| Skills `cy-review-round`, `cy-fix-reviews`                                          | Agents `reviewer` and `code_implementer`  |

Anything pointing at a removed resource fails only when it is used:

- Running a removed Loop, starting a session with a removed agent, or calling a removed tool fails with a not found error. Automations that target them stay saved, and each run fails on its own.
- A run of a removed Loop that is active during the upgrade fails at its first removed step with a clear error. Its history stays, and other runs are unaffected.
- A stays-on instance of a removed agent pauses as `definition_missing`, and nothing is deleted.
- A workspace Loop with one of the removed names keeps working.

#### Features

##### Agents can wait for other sessions to finish

An agent can now hand work to several sessions, end its turn, and get one wake when they are done. Agents use it through `compozy__monitor_create` with `kind: session`, and the wake lists each session and its state. A session with an active monitor counts as having open work, so a quiet orchestrator is no longer stopped after 40 minutes.

- A monitor watches 1 to 32 sessions in the same project and profile, until `any` or `all` of them reach the states it asks for.
- A stopped, failed, archived or deleted session always counts, so it can't leave the agent waiting.
- A session waiting on its own background work, or with queued messages, doesn't count as idle yet.
- It reads each session as it is now. If the condition already holds, the monitor fires right away.
- The timeout is 2 hours by default and 6 at most, and a timeout still wakes the agent. Monitors survive a daemon restart.

This monitor has no CLI command, and it can't watch sessions in another project.

##### Agents can watch a pull request without a terminal

An agent waiting on a pull request can now end its turn and let CompozyOS watch it. `compozy__monitor_create` with `kind: pull_request` wakes the agent when checks fail, when all checks finish, when a new review or unresolved thread arrives, and when the pull request merges or closes. The monitor stays armed across wakes and survives a restart. A plain `gh pr checks --watch` is now redirected to this monitor; one that names a pull request or another repository keeps the terminal path.

CompozyOS reads the forge with its own connection and runs no agent-supplied command or URL. Forge extensions can report reviews as an optional addition; one that doesn't still supports checks, and each wake says what it couldn't observe.

Limits:

- The timeout is 6 hours by default and 24 at most, with up to 64 wakes per monitor.
- Pull requests from forks aren't visible to the monitor.
- A rerun that passes on the same commit doesn't wake the agent, and neither do late checks or reviews on a replaced commit.
- A stays-on agent's main session doesn't rotate while one of these monitors is active.
- A Goal stays **Waiting** for as long as the monitor is active.
- Each open pull request refresh costs one extra GitHub GraphQL read.
- Review wakes were tested against a simulated forge and real GitHub reads, but not yet with a review arriving live on GitHub.

##### Approve-all agents read every project and profile

An agent session in `approve-all` mode can now read sessions in any project, in the User scope and in any profile, and can read the All projects lists, the way you can. Before, the same calls failed with `workspace_access_denied` or `agent_scope_denied`.

- **Read by session id:** `compozy__session_status`, `compozy__session_history` and the other session tools accept just a `session_id`. CompozyOS finds where that session lives and checks access there, so the agent no longer has to pass `workspace`.
- **Other profiles and All projects:** `profile`, `all_profiles` and `all_workspaces=true` reads follow the permission mode. `approve-reads` still asks you first, and `deny-all` still never leaves its own project.
- **Secrets are redacted:** when an agent reads something outside its own project or profile, credential-shaped text in what comes back, such as API keys, bearer tokens, `password=` values and long random tokens, is replaced with `[REDACTED]`. This works by recognizing patterns, so a secret without a recognizable shape can still get through. Reads inside the agent's own project and profile don't change.
- **Clearer denials:** a refused call now says which setting refused it and what would allow it. It never names the target, so a refused agent can't tell whether a session it asked about exists.

This widens what agents can see. `approve-all` is the built-in default, so unless you changed `[permissions] mode` or an agent's `permissions`, your agents can now read work in every profile. Set `approve-reads` to be asked first, or `deny-all` to keep a session inside its project. Changing work in another profile, or writing through an All projects route, still needs `workspace_access: unrestricted`, which only you can set.

##### Archive and delete can include child sessions

Archiving or deleting a parent used to leave its child sessions behind, still running if they were live, without telling you they existed. Now a session with children asks first: archive offers a checked "Also archive N child sessions", and delete offers an unchecked "Also delete N child sessions". A session with no children works as before, and archive stays one click.

From the terminal, use `--with-children` on `compozy session archive` and `compozy session remove`. `compozy__session_archive` accepts `with_children`, and HTTP gains the same option plus a route that counts a session's descendants. Leaving the option out keeps today's behavior.

Limits: unarchive brings back subagents only, so restore other children one at a time from the Archive view or with `compozy session unarchive <id>`. Delete isn't atomic: if it fails partway, the sessions it didn't reach stay and the error names the child.

##### Finished automation runs leave the session list

Sessions started by an automation job or trigger now leave the session list, the board and their counts once they finish cleanly, so a weekly job no longer adds a permanent row. Nothing is archived or deleted: each run stays reachable from the Automations run view and through search, including a search in a grouped list.

A run stays on the list if it failed, if it or a child session is waiting on you or still working, or if you prompted it yourself. A failed run stays until you archive it. Opening a finished run doesn't bring it back. Loop and Task sessions are unchanged, including automation runs handed to a Loop or a Task.

Migration notes: existing runs follow the same rule after upgrading, with no action needed. `compozy session list` and `compozy__session_list` keep returning every session. The API does too, unless a client passes the new `exclude_finished_automation=true` query parameter.

##### GitHub Copilot CLI works as a full provider

You can now sign in to GitHub Copilot CLI from CompozyOS, run sessions on it, and use CompozyOS native tools inside those sessions. Before this, `compozy provider auth login copilot` failed and Copilot sessions had no `compozy__*` tools. Setup steps are on the Providers docs page under "GitHub Copilot CLI".

- `compozy provider auth login copilot` runs `copilot login`. `compozy provider auth status copilot --remote` checks the sign-in with a session that sends no prompt.
- The model picker lists the models and reasoning levels Copilot offers your account. Plans with a single model, such as Copilot Free, offer no model choice: Copilot picks the model, and asking for a specific model or level stops the session before its first prompt instead of being ignored.
- Copilot ignores stdio MCP servers, so CompozyOS serves native tools to it on a local HTTP address protected by a per-session token. The address closes when the session's Copilot process exits. Any ACP provider can opt in with the new `session_mcp_transport = "http"` setting.
- `permissions.provider_full_access` now covers Copilot by turning on its `allow_all` option. Copilot's Autopilot mode and `allow_all = on` count as unrestricted, so both need `approve-all`.
- Starting a new session while its ACP provider is signed out now fails with a sign-in diagnostic naming `compozy provider auth login <provider>`, instead of a raw protocol error. This applies to every ACP provider: API and CLI errors now carry the `provider_not_authenticated` diagnostic. Resuming a stopped session still reports the provider's own error.
- The GitHub Copilot mark appears wherever CompozyOS shows the provider.

Copilot's ACP support is a public preview from GitHub, and CompozyOS was tested with Copilot CLI 1.0.105. Copilot can't run triage sessions, because it has no read-only mode. It can't take guidance during a running turn, so a message sent then cancels the turn unless you queue it. Copilot also reports no usage limits to CompozyOS.

##### See the worktrees, branches and pull requests behind each session

A session now has **Linked work**: the worktrees, branches and pull requests that belong to it, separate from where its agent runs. A worktree a session creates with `compozy__worktree_create` shows up by itself, with no bind and no restart. Pull requests from child sessions also appear on the parent, read-only, as "From {child}".

- The session header shows the most urgent item, and `+3 PRs` or `+3 more` opens the list. List rows show a count, Kanban cards show the lead pull request plus `+N`, and the command palette finds a session by pull request number or branch.
- Paste a link or search by number, title or branch to link more by hand, or run `compozy session link <session-id> --pr-number 142`. `compozy session unlink` removes a link.
- Agents can link what they made outside the worktree tool with `compozy__session_link` and `compozy__session_unlink`, on their own session only.
- Unlinking removes the association and nothing else, and it offers **Undo**. An automatic link you unlink doesn't come back.
- The pull request details tooltip is now a checklist of what stands between the pull request and merging.

Limits: a pull request from another project is refused, and one from a fork can't be linked yet. A branch holds one pull request, so linking a second replaces the first. Pull request search needs a connected forge; without one you can still link branches.

Migration notes: one board behavior changes. A session that has settled with an open pull request linked directly to it now sits in **In review** instead of **Done**. A running session stays in **Working**, and so does one with queued input, so a session never enters **In review** while it works. Pull requests from child sessions never move the parent. With no open linked work, the column is the same as before. Existing `branch` and `pull_request` fields keep their meaning, session payloads gain an optional `linked_work`, and forge extensions need no change: without pull request search they still link branches.

##### Stays-on agents run at their configured permission level

A stays-on agent runs at the `permissions` level on its own definition, whether you or an agent created the instance.

- **No level set:** it stays at `approve-reads`, or at `[permissions].mode` when that is narrower. The bundled `orchestrator` sets no level, so it stops for your approval when it writes.
- **`approve-all`:** it acts without prompts.
- **Sessions it starts:** they don't take its level. Each uses its own agent's `permissions`, then `[permissions].mode`, so a stays-on agent at `approve-reads` can start a session that runs at `approve-all`. A `permission_mode` above that session's level is refused.

Tool, skill, MCP server and path limits still apply, and check-ins stay read-only. The level is read each time a session starts, so a session that can write the agent's `AGENT.md` or the project's `.compozy/config.toml` can change it. Treat write access to those files as authority over the level.

### Migration

Stays-on agents are new in this release, so upgrading from v0.4.8 changes nothing here. If you already run them on a pre-release build, each one moves to its configured level the next time its main session starts. A stays-on agent with no level stays at `approve-reads`. One set to `approve-all` used to be held at `approve-reads` and acts without prompts after upgrading.

To keep one asking first, set `permissions: approve-reads` on it or remove the level. This covers only the agent's own actions, so set a level on the agents it starts as well.

##### The subagent panel shows who is working, on what, and with which model

Each row in the composer's subagent panel now shows the title, model and kind, the current action and the elapsed time, so a subagent no longer reads "general" and "Not reported". Click a row to slide the panel to that subagent: status, time, tools, tokens, what it was asked to do, its result and its tool activity. Back and Escape return to the row. A bar in the header shows one segment per subagent, filling as they finish, fail, work and queue.

Limits: the provider reports a model alias, so a row reads `Sonnet`, not its full version. Token and tool counts exist only for subagents the provider runs itself. Nothing reports a percent or a per-subagent cost, so neither is shown.

Migration notes: subagent payloads and `compozy__subagent_status` gain an optional `usage` field. On provider-run subagents, `role` now holds the subagent type instead of the fixed value `general`, so update any script that matches on it.

##### One View options menu, with Collapse all and Kanban lane folds

The separate Sort and Group by buttons are now one **View options** menu on the session list and the Kanban.

- **Collapse all** and **Expand all** fold every folder, project group and child list in one step, including rows that haven't loaded yet. New items follow the choice, and the choice survives a reload.
- Kanban project lanes now fold down to their name, count and live signal. A project folded in the list is folded on the board too.
- **Show empty projects** now applies to the Kanban as well as the list.
- **Hide child sessions** moved from the Kanban header into this menu.

Collapse all is one choice per window, so using it on the board also folds the list. On the board it shows only while there are swimlanes. While a search is active, folds don't hide results.

#### Fixes

##### Allowed permissions stay with their tool in the timeline

An allowed permission no longer splits a tool group into `Used 2 tools / Allowed… / Used 2 tools`. It now sits under its tool, visible when you expand the group. Rejected, expired, pending and unmatched permissions keep their own row, and tool counts don't change.

Approvals of the native `compozy__terminal_exec` tool still show on their own row, because nothing links them to their tool call yet. In sessions that mostly run terminal commands, most allowed permissions will look the same as before.

##### Automatic session titles drop label prefixes

Automatic titles no longer keep a label the model put in front of them, such as `Título sugerido: Localizar resenhas` or `Suggested title: Checkout retry race`. CompozyOS now asks for the title alone, in the conversation's language, and strips these labels in English, Portuguese, Spanish, French, German and Italian. Titles that really contain a colon, such as `Fix title: colon handling`, stay whole.

A label in another language can still pass through, and a title that truly opens with a listed phrase, such as `Session title:`, loses it. Titles already stored are not rewritten.

##### Removing a composer image no longer breaks another one

Removing an image from the composer could delete the stored file shared with another image, including a duplicate tile or one already sent, so Send then failed with `attachment not found`. Removing a tile now only removes the tile. Retention and session deletion clean up the stored file, so an abandoned upload can remain until retention runs.

A prompt refused for a missing attachment now reads as plain guidance instead of a raw error. Your text and files return to the composer, the file uploads again, and Send retries. The guidance stays with the draft until the message is accepted or you remove the attachment or discard the draft.

A full page reload still keeps only your draft text, not unsent files, so attach them again.

##### Goals wait for external work instead of spending their turns

A Goal could use up its turn limit while a monitor or subagent it started was still running. Now, while the session has a live monitor or subagent, the Goal shows **Waiting** and starts no new work, compaction or judge check. The turn that started the wait counts once, the wake consumes no Goal turn, and the Goal carries on when the wait ends. CompozyOS checks this itself, so an agent saying it is waiting isn't enough.

- A Goal waiting on a subagent survives a daemon restart, and picks up the result when the subagent finishes during the restart.
- A subagent run in wait mode hands its result straight to the caller, so it no longer holds a Goal in **Waiting**.
- **Pause** keeps working during a wait, and so do Stop and your own messages. Wall-clock budgets keep counting.
- A wait that lasts 25 hours pauses the Goal for your attention with `goal_wait_timeout`. If the wait can't be read, it pauses with `goal_wait_unavailable`. Check the monitor or subagent before you resume.
- A deliberate daemon stop pauses the Goal and stops its session. Resume the session first, then the Goal.

Migration notes: no action is needed, and existing Goals keep their progress. `waiting` is a new Goal status in HTTP, UDS, CLI output and the Goal tools, so update any client that switches on status.

##### MCP tools that arrive late reach running agents, and tool lists load faster

An agent could finish listing its MCP tools before a server's tools were discovered, then never see them. CompozyOS now tells connected providers when the list changes, so they can pick up and call tools that arrive late. This was tested directly against the Claude adapter, not through a full session.

Listing tools also no longer rediscovers every MCP server once per tool. With two slow local servers and 114 tools, the list went from 36 seconds to under a second. Other causes of a slow list may remain, since this fixes the one we reproduced.

##### Monitor wakes no longer fill the session queue

Monitors that fire during a long turn now merge into one queue entry that reads "N monitors fired" and carries every outcome in firing order. Before, each wake took its own row, and the composer could show `10 queued · full` while your own messages were still welcome. Only your messages count toward `full` and `queue_cap` now.

On a provider that accepts input mid-turn, the merged wake goes into the running turn after `session.messaging.queue_promote_after` (2 minutes by default), behind anything you already queued. Other providers get it at the next turn boundary, as one turn. `compozy__session_inputs_list` also no longer fails on these entries.

Limits:

- Past 64 KiB, a wake keeps its outcome and drops its output tail, with a note to read the terminal.
- Past 64 merged wakes, a new one waits and retries until the entry is delivered or its retry window ends.
- After a restart, a wake whose delivery was never confirmed goes back in the queue, so the agent can see the same outcome twice. This is deliberate: repeating an outcome is safe, and losing one is not.

Migration notes: no action is needed. Entries queued before the upgrade stay separate and deliver as before. `coalesced_wakes` is a new optional field on queue entries, and `input.pre_submit` hooks now also run for wakes delivered mid-turn.

##### Slow npm adapter installs no longer fail a session start

A first `npx -y <adapter>@latest` can take longer than the 30 seconds an adapter gets to start, so CompozyOS stopped the install before the adapter ever ran, and repeat starts could interrupt npm's own recovery. This also blocked Loop agent steps. The package now installs first, with its own five-minute limit, and the 30-second limit starts only after that. This covers built-in and custom providers.

Starts that need an install take turns, and the wait counts toward the five minutes. Versions stay unpinned, nothing in your npm cache is deleted, and a failure now tells a temporary npm problem apart from a package that can't be resolved, in both the error and `compozy doctor`.

##### Extension upgrades recover from retired and half-installed packages

Upgrading no longer leaves the old `dev-cycle` extension in the way. CompozyOS moves its installs and profile enablement to `spec-cycle` in one step and keeps the old package files. If the old extension holds inputs, credentials, development links, profile markers or conflicting enablement that can't move safely, it stays registered and `compozy doctor` names its replacement and the exact removal command. Review that state before you remove it.

One broken extension also no longer fails another extension's install, update, enablement, removal or rollback. Its failure stays visible in status and in `compozy doctor`. A package left with no install can now be cleared with `compozy extension remove <name> --global`.

Migration notes: the `dev-cycle` to `spec-cycle` move runs automatically on upgrade and is scheduled for removal in v0.6.0, after the v0.5 migration window. Retired `ext__dev_cycle__*` tools have no alias and no tool replacement, because `spec-cycle` no longer ships tools in this release: see "Spec delivery moves from Loops to agents" for what to use instead. `cy-create-prd` and `cy-create-techspec` are now `cy-create-spec`, so review its inputs when you update scripts and Loop definitions.

##### Switching sessions stays responsive while others stream

With several sessions streaming, switching to another one could leave the previous conversation on screen, and still interactive, for more than five seconds. The new session or its loading state now appears as soon as you select it.

The dashboard, Loop, task and worktree views also make far fewer repeat reads when many events arrive at once, the daemon does less repeated work on session, scheduler and worktree lists, and a closed About dialog no longer polls full status. These results come from controlled tests, so your gain depends on your load.

#### Highlights

##### Stays-on agents keep watch over your projects

Agents now come in two kinds. **On demand** agents work as before: they run when something starts them. **Stays on** agents hold a place in a project, or in Global, with one main session you come back to, regular check-ins, and notes that carry over between sessions.

- **Create one:** the new create screen covers both kinds, or run `compozy agent create triage --kind stays_on --prompt "Keep issues moving."` followed by `compozy agent instance create triage --workspace <project>`. The kind is fixed at creation; duplicate an agent to choose the other one. Each profile can run 10 active instances by default.
- **See them:** avatars sit above each project's sessions and in its Kanban lane header, with anyone who needs you first.
- **Check-ins:** on a schedule, the agent reviews its project in a hidden read-only session and reports only when it has something to say. Quiet checks back off, and repeated failures pause the agent (10 by default). Reports land in the main session without starting a turn, and after an absence a **While you were away** card sums up what happened. Check-ins are on for a new instance; `compozy agent instance checks` turns them off.
- **Approvals:** requests from the agent and the sessions it starts reach you through its main session. An unanswered request is denied after 12 hours by default, and the agent records a report.
- **Memory:** edit an agent's notes in the app or with `compozy agent memory`. Agents write notes on purpose; nothing is extracted automatically. Up to 200 lines or 24 KiB load at startup. User and extension agents share notes across projects, and agents defined in a repository keep their own.
- **Identity:** a display name, description and avatar now follow an agent across sessions, tasks and automations, and the agent profile collects where it works, what it does, its Check-ins, Memory and activity.

Check-ins need a provider with a confirmed read-only mode. Claude, Codex and OpenCode qualify; other providers fail those checks with `triage_unsupported`. The agent tools for instances and memory, such as `compozy__agent_instance_create` and `compozy__agent_memory_add`, are experimental for this release and may change without the usual notice.

Migration notes: nothing changes for existing agents. They stay On demand, no `AGENT.md` is rewritten, and installing an extension never starts a stays-on agent. New settings live under `[agents.stays_on]` and `[agents.heartbeat]`, with working defaults. Older versions may reject the new `AGENT.md` keys, so keep a backup before downgrading.

## 0.4.8 - 2026-11-01

### Bug Fixes

- Keep the accent ink on the menubar Updating pill (#1089)
- Restore the usage tray before the bell and hold its slot while loading (#1090)
- Ellipsize long session titles in session message card headers (#1099)
- Remove the Skip to content link that appeared on window reactivation (#1096)
- Hide empty projects in project grouping behind a Show empty projects option (#1091)
- Authorize explicit cross-workspace session replies (#1103)
- Let operators resume and take over spawned sessions after the parent stops (#1098)
- Decode each Later reason character reference once and only when complete
- Keep shelf card edges inside the horizontal scroller (#1116)
- Move the message trail right and add sidebar tonal hierarchy (#1115)
- Clear the window when its open session is archived (#1111)
- Store only clean text in generated session titles (#1125)
- Make the spawn reaper's parent-stop reap atomic and conditional (#1123)
- Let sessions call OAuth-authenticated extension MCP servers (#1117)
- Address merge train review findings on stops, titles, and MCP lookup
- Close shell-wait guard gaps found in review
- Satisfy gocritic in the PowerShell option check
- Keep the explicit owner wording in the MCP ambiguity error
- Format the MCP ambiguity error for golines
- Keep exit-plan reads from emitting worktree.status_refreshed (#1121)

### Features

- Rich-text reason and date picker in the Move to Later dialog (#1093)
- Group session processes into trees (#1106)
- Hide child sessions on the Kanban board by default (#1124)
- Apply runtime selection changes to the live session immediately (#1108)
- Redirect foreground shell waits to CompozyOS monitors (#1127)
- Make session monitors durable across daemon restarts and trace their lifecycle (#1129)

### Refactoring

- Replace the in-repo prototype gallery with the Proto CLI (#1092)
- Align @compozy/ui with the bnui contract (#1126)

### Testing

- Cover captured-only AfterStop cleanup and lead-only Stop all for process trees

## 0.4.7 - 2026-10-31

### Bug Fixes

- Preserve clarify line breaks and make the clarification dock collapsible (#1062)
- Support User-owned session lifecycle actions in global scope (#1060)
- Verify Claude hosted MCP readiness before startup succeeds (#1066)
- Show only the title for open terminals, without a running mark (#1073)
- Flag child sessions that stop without delivering and make end-turn guidance conditional (#1069)
- Keep forked and continued sessions visible when hiding child sessions (#1077)
- Reuse stdio MCP server processes across discovery, status, and calls (#1081)
- Resolve MCP OAuth credentials from the declaring scope (#1080)
- Keep failed worktree creations visible and roll them back in order (#1082)
- Verify interrupted worktree checkouts under the lock and by branch (#1084)
- Report the Later count on the active facets read
- Keep the facets Later total optional in the API contract
- Label inherited MCP auth in listings and hold unreadable workspaces

### Features

- Archive a project from the top-bar project submenu (#1061)
- Zoom the Mermaid fullscreen viewer with Ctrl/Cmd+wheel, pinch, and keys at the cursor (#1059)
- Replace the folder browser with a directory picker input and centre onboarding step numbers (#1064)
- Open terminals in a project's managed worktree (#1067)
- Add a Waiting board column and let every Kanban column collapse (#1079)
- Park sessions in Later with an optional reason and return date (#1083)

## 0.4.6 - 2026-10-30

### Bug Fixes

- Make automatic titles lightweight and retry failed attempts
- Return conversation clear after durable reset
- Default terminals to the account login shell and open them from a launcher
- Refresh session rows in every catalog scope when the runtime changes
- Stop requests for unavailable desktop resources (#1038)
- Hand focus between project overlays before hiding their origins (#1040)
- Preserve Claude usage access across Keychain token refreshes (#1041)
- Restore project menubar focus after context menu dismissal
- Keep focused skip link out of desktop layout
- Report the enforced spawn budget to agents (#1048)
- Share terminal approvals through attention summary
- Restore workspace focus after worktree creation dialog

### Features

- Simplify the Fork session dialog and always fork into this window
- Selection-aware session context menu and project context menus (#1032)
- Group projects into folders and add session totals footer (#1047)
- Add proto.tsx prototype gallery that renders real web components (#1043)
- Open Kanban sessions in a resizable drawer over the board (#1055)
- Multi-select sessions and run bulk actions on the Kanban board (#1054)
- Inspect and control processes started by sessions (#1049)

### Testing

- Cover remaining merge train review invariants
- Synchronize detached harness session fixtures
- Record additive attention approval schema contract

## 0.4.5 - 2026-10-29

### Bug Fixes

- Preserve default profile customization across daemon startup (#1001)
- Preserve Linux update executor identity across clock drift (#1004)
- Restore terminal lifecycle under All projects and User (#1009)
- Preserve archive recovery and pause rejected automation replacements
- Unblock missing-root recovery and restore native input contracts
- Preserve picker focus and synchronize subagent navigation checks
- Preserve native tool domain errors and sanitized causes (#1014)
- Recover detached message edits after lost acknowledgment (#1018)
- Isolate missing workspace state from healthy operations (#1016)
- Register SQLite Unicode search before opening connections
- Make Goal controls interrupt work and clarify session lifecycle (#1019)
- Expose CompozyOS native tools in Pi sessions (#1021)

### Features

- Change existing session worktrees in place (#1002)
- Inspect subagents in a resizable activity drawer (#1007)
- Archive projects and add safe removal actions (#1010)

### Performance Improvements

- Accelerate session and app data loading (#1006)

### Testing

- Wait for subagent branch expansion before paging
- Account for uptime in denied settings mutation checks

## 0.4.4 - 2026-10-28

### Bug Fixes

- Preserve active sessions through desktop updates (#991)
- Show truthful subagent status across lists, cards and native tasks (#993)
- Regenerate native tool catalog and approve subagent child_activity schema
- Missing agy acp reasoning effort levels (#858)
- Address subagent status review follow-ups
- Keep the frozen elapsed time on idle subagents
- Split subagent hover preview and expect urgency-ordered branch pages
- Edit session messages directly in the composer (#996)
- Retry refused message edits and keep detached unconfirmed sends

### Features

- Sync Interface and Code fonts across clients (#990)

## 0.4.3 - 2026-10-27

### Bug Fixes

- Prevent duplicate release PRs after release merges (#986)
- Recognize Linux daemon lock owners despite clock drift (#987)
- Bound Mermaid diagrams and add fullscreen zoom (#988)

### Performance Improvements

- Reduce session latency, retained memory and shell render work (#983)

## 0.4.2 - 2026-10-26

### Bug Fixes

- Stop background Claude usage reads from prompting for the keychain (#977)

### Testing

- Allow cold PowerShell startup when reading the Windows grandchild PID

## 0.4.1 - 2026-10-25

### Bug Fixes

- Strip AppImage runtime state from child environments (#954)
- Align catalog artifacts and expose version incompatibility (#957)
- Recover Claude usage from renewed native credentials (#959)
- Load and cancel session monitors outside the default profile (#961)
- Recover half-removed worktree checkouts instead of failing with 500 (#964)
- Prevent contention in GlobalDB integration upgrades (#965)
- Keep authored line breaks and full composer links in user messages (#968)
- Preserve worktree locks and finish interrupted removal cleanup
- Preserve authored inline code spacing
- Honor app reduced motion in content transitions
- Preserve skeleton delay under reduced motion
- Synchronize ACP connection startup and align tray coverage
- Keep the settings loading rail out of the live navigation

### Features

- Add Kanban card actions, board group/sort, and per-window session order (#963)
- Add content-shaped loading states and React view transitions (#972)
- Finish loading states, window fallbacks and transition fixes for every route (#973)

### Performance Improvements

- Suspend closed palette topology updates (#960)
- Avoid palette context updates for window geometry (#971)
- Defer loading skeletons until restored frames commit

### Testing

- Align catalog fixtures and runtime readiness with current contracts
- Synchronize clarify keepalive log capture
- Retry transient desktop fixture removal failures
- Seed Kanban data before opening the browser page

## 0.4.0 - 2026-10-24

### Bug Fixes

- Validate bridge desktop smoke against its update feed
- Refresh Claude usage after account ownership changes (#931)
- Revalidate configuration before reusing workspace snapshots
- Format workspace snapshot configuration checks
- Align stable release dry-run verification
- Resume interrupted sessions after daemon restart (#942)
- Isolate window surfaces from geometry updates (#943)
- Recover stops after runtime identity release (#948)
- Reveal native subagent work from session lists (#949)
- Keep async subagent navigation outside compiler scope
- Preserve recovered stop reasons and native reveal state
- Preserve current branch and destination in session board actions
- Reveal settled native subagents by card identity
- Wrap current branch queries within source line limits
- Stop waiting on completed subagent delegations
- Collect delivery facts independently of PR display cache

### Features

- Add managed worktree teardown commands (#937)
- Link session pull requests, add waiting badge and sessions Kanban (#944)

### Performance Improvements

- Share hosted MCP projections across equivalent peers (#938)
- Make session inventory reads cheap and side-effect free (#940)
- Reduce idle skill watcher and workspace resolver scans (#936)

### Refactoring

- Group session catalog exports with board surface

### Testing

- Align restart fixtures with explicit restart admission
- Include pull request columns in CLI round-trip contract
- Attach successor approval to the named wake turn
- Separate migration verification from upgrade budget

### Release Notes

#### Highlights

##### CompozyOS is stable

v0.4.0 is the first stable CompozyOS release. It closes the v0.3.0 beta line, and every release from here on is a stable release.

- **On a v0.3.0 beta:** update in place from the app's Update action or with `compozy update`. No reinstall, and your sessions, projects, and settings carry over.
- **On v0.2:** v0.2 has reached end of life and receives no further releases. Homebrew and npm now install v0.4.0, which starts from clean runtime state. Read the [migration guide](https://compozy.com/docs/migration) before upgrading.
- **New installs:** `brew install compozy/compozy/compozy`, `npm install -g @compozy/cli`, or the verified installer at `curl -fsSL https://compozy.com/install.sh | sh`.

These notes cover the changes since the last beta. The full beta trail lives in the [GitHub releases](https://github.com/compozy/compozy/releases) and the [changelog](https://compozy.com/changelog).

## 0.3.0 - 2026-10-22

### ♻️ Refactoring

- State management with xstate-store (#268)
- Site improvements (#277)
- Replace bundles with extension kits (#291)
- Modernize Go runtime packages (#293)
- Use geist instead of inter (#334)
- Add global workspace toggle (#368)
- Unify PRD and TechSpec into a single spec pipeline (#397)
- Quiet the Context rail and sessions row for everyday use (#649)
- Retire Network, managed Sandbox, and Bridges (#681)
- Complete Modern Go adoption across module boundaries (#706)
- Remove 12 long-tail builtin providers behind a one-release compatibility shim (#778)

### ⚡ Performance Improvements

- Delegate full gates to pull request CI (#476)
- Reduce test and development feedback overhead (#556)
- Avoid rendering unchanged windows during layout updates
- Reduce SQLite contention and query costs (#723)
- Reduce desktop startup and live transcript overhead (#784)
- Cut daemon idle cost and keep the host responsive under agent load (#797)
- Reduce concurrent session query and projection overhead (#795)

### 🎉 Features

- Introducing CompozyOS beta
- **BREAKING:** introducing CompozyOS beta
- Add provider-neutral ACP speed control (#267)
- Support grouped skill directories (#270)
- Session transcript calm-surface redesign (#271)
- Add permission-aware cross-workspace access (#275)
- Extensions improvements (#278)
- Select and switch runtime per session prompt (#283)
- Adopt MCP 2026 and expand the curated catalog (#284)
- **BREAKING:** MCP catalogs now require manifest_version 2 and public
  MCP transport no longer accepts SSE.
- Add support for window tabs (#287)
- Adopt feedback semantics for durable Loops (#290)
- Add complete Loop node lifecycle (#305)
- Rewind sessions to durable conversation checkpoints (#310)
- Add session-aware slash skill commands (#311)
- Add reversible session archiving and list actions (#309)
- Replace software-delivery with implement-tasks (#325)
- **BREAKING:** remove software-delivery; use implement-tasks without gate inputs.
- Parent and child sessions (#327)
- Add secure remote gateway access (#331)
- Ship CompozyOS desktop app (#336)
- Add first-class worktree support (#388)
- Close the loops UI visual-contract parity gap (#406)
- Unify zero-inventory empty states for jobs, triggers, and tasks (#409)
- Redesign workspaces overview as command-tab switcher (#410)
- Redesign trigger detail into the When/If/Then rule page (#411)
- Session attachments — paste, drop, and picker to multimodal agents end to end (#412)
- Add Agent Plugins ingestion to extensions (#419)
- Add session attention and orchestration parity (#422)
- Replace Tauri with Electron and unify updates (#424)
- Add Batuta to marketplace (#432)
- Complete Loop graph engineering and typed inputs (#427)
- Simplify the interface for everyday users (#440)
- Deliver the command palette operating surface (#441)
- Make loop runs legible and task lists calm (#452)
- Complete production demo seed (#453)
- Profiles — the who-is-working dimension (#457)
- Combine settings update actions (#461)
- Replace environment path with worktree icon (#463)
- Group session tool calls (#466)
- Restore agent-manageable Goal orchestration (#470)
- Support conjunctive runtime routing (#475)
- Expand profile identity customization (#484)
- Absorb ecosystem skill folders and expose skills back (#488)
- Merge spec-cycle task delivery loops (#491)
- Rebuild ACP runtime catalogs (#498)
- Support child Loop config overrides (#494)
- Integrated terminal — runtime-owned shells for people and agents (#490)
- Live steer and truthful stop for sessions (#555)
- Manageable session queue, truthful live view, and legible transcripts (#557)
- Add herdr bridge to community catalog (#560)
- Bulk actions for the sessions list (#619)
- Add built-in open-design extension (#625)
- Show session context and confirmed prompt deliveries (#635)
- Unify marketplace catalog and plugin sources (#636)
- Add release video workspace and production skill
- Give rendered Markdown a readable visual hierarchy (#660)
- Add safe bulk worktree cleanup to workspace lists (#656)
- Add provider-neutral ACP full-access preference (#674)
- Calmer, plain-language web UI for everyday users (#683)
- Continue and fork sessions across agents, with fallback account routes (#684)
- Shell rail v2 with light and dark themes (#687)
- Show nested child runs and a distinct awaiting-child state (#708)
- Merge Jobs and Triggers into one Automations area (#709)
- Remove the memory feature family and adopt agent-native session compaction (#710)
- Delegate tasks to subagents with live cards, durable wakes, and operator surfaces (#711)
- Render session tool calls as verb + object rows on a work rail (#716)
- Attribute agent session messages, wake senders with replies, and isolate subagents in worktrees (#722)
- One-click CompozyOS update from the menubar (#733)
- Show the runtime provider mark on session rows (#758)
- Add session folders, manual drag order, and session context menus (#786)
- Give session titles their own line in the session list (#790)
- Adding antigravity acp (#773)
- Add app SDKs and browser application tokens (#794)
- Pick the default provider, model and reasoning from Settings → General
- Clean up missing worktrees in bulk and opt into local branch deletion
- Open new sessions in the existing Session window
- Add @ mentions for files, folders, and sessions in the session composer (#842)
- Make the session window's sessions rail resizable (#845)
- Add opencode v2 support (#811)
- Let open-design prototype with the project's component library (#867)
- Wake agent sessions natively when background work finishes (#860)
- Mark workspaces with working sessions in the switchers (#869)
- Remove discovered worktrees without adopting them (#870)
- Show and cancel session monitors from the session list and composer (#876)
- Add provider usage tray, usage app and daemon collectors (#871)
- Move selected sessions into folders by drag or menu (#881)
- Bind spawned workers to worktrees and inherit parent permissions (#885)
- Work across all projects and in a User scope without a project (#887)

### 🐛 Bug Fixes

- Align release and process test contracts
- Workspace params (#266)
- Onboarding workspace selection
- Restore Windows daemon support (PR #163 regression + new fixes) (#274)
- Untested cases from qa (#276)
- Remaining untested qa (#279)
- Durable session messaging (#288)
- Assistant-ui version
- Changelog generation (#292)
- Make busy-session inputs durable (#304)
- Restore durable ACP session continuity (#307)
- Preserve Loop template manifests across hydration (#317)
- Preserve ACP stream disconnect recovery (#319)
- Discover Cursor model catalog before sessions (#320)
- Keep managed skill loading on native seam (#323)
- Loop run bugs (#324)
- Enforce bundled agent and Loop ownership (#326)
- Session native tools and extensions details (#330)
- Judge gate on goal loops
- Restore minimum-age dependencies
- Stabilize release runtime startup
- Start absent SSH daemon
- Make loop goals converge reliably (#335)
- Desktop issues
- Ship the full desktop icon set required by Windows tauri-build
- Pause the Windows desktop lane and ship macOS + Linux only
- Adjust project copy
- Publish staged GitHub release drafts
- Repair release integration contracts
- Harden desktop startup and diagnostics (#343)
- Resolve desktop and session usability issues (#351)
- Recover canceled Loop coordinators on restart (#353)
- Resolve extension-published agents for session command catalogs (#350)
- Eliminate persistent performance bottlenecks (#354)
- Reject automation trigger events no producer emits (#358)
- Read loop watch-events with a stream-global cursor (#356)
- Prevent session timeline render loops (#361)
- Align update artifacts with release policy (#363)
- Canonicalize desktop runtime manifests (#364)
- Validate desktop bundles before release
- Make release publication atomic
- Defer npm publication safely
- Harden release recovery
- Isolate release publishers
- Make release artifacts reproducible
- Align release automation contracts
- Reject invalid agent names (#367)
- Resolve extension agent skills and missing config paths (#372)
- Include extension tools in hosted MCP bootstrap (#373)
- Use conventional release triggers
- Resolve main lint regressions
- Parse nanosecond daemon timestamps
- Validate release workflow tools by type
- Preserve awaited child loop state (#391)
- Use exact Cursor ACP model values (#392)
- Preserve dead session history (#393)
- Validate desktop release smoke wiring
- Validate public CLI version command
- Clarify missing config path errors (#401)
- Guard autonomous memory extractor writes (#396)
- Write $ENV interpolation in pi runtime models.json apiKey (#404)
- Authorize daemon-owned loop effects (#407)
- Retain terminal loop effect results in web (#408)
- Bound desktop runtime health checks (#414)
- Preserve loop goal session lineage (#420)
- Support resource-only extension development (#423)
- Daemon path resolution
- Website font style
- Harden Loop runtime and graph execution (#438)
- Use candidate version in release dry-run
- Coalesce redundant ACP tool updates (#442)
- Resolve agent runtime recovery regressions (#447)
- Preserve run-agent session lifecycle (#446)
- Use migration timeout for tail replay
- Recover ACP sessions after provider disconnects (#454)
- Close profiles regressions after PR 457 (#459)
- Make sessions dock contextual (#468)
- Classify settled spawned TTL cleanup correctly (#469)G
- Restore reliable session message copy (#460)
- Add runtime provider tooltips (#464)
- Close windows when sessions are deleted (#465)
- Route command palette entities directly (#467)
- Preserve worktree binding during reconciliation (#456)
- Harden profile-scoped runtime and web flows (#481)
- Keep inactive loop routes out of task projection (#483)
- Harden Loop recovery and expose execution truth (#492)
- Publish npm packages with trusted identity (#495)
- Accept setup-node OIDC placeholder
- Preserve web assets in release module
- Remove npm token from release recovery
- Allow extension loops to call owned tools (#503)
- Honor selected orchestrated implementer (#502)
- Externalize oversized loop action results (#510)
- Force loop cancellation (#509)
- Enable prompts for managed sessions (#517)
- Preserve sparse fan-out roster rows (#518)
- Scope Loop extension tools to worktrees (#519)
- Preserve profile-scoped extension Agent skills (#516)
- Prevent session cancel and clear races (#523)
- Restore beta 22 release notes and changelog
- Package site search catalogs
- Zoom windows without covering others and keep the layout stream alive (#525)
- Honor route skips within a planning pass (#529)
- Scope lifecycle loop actions (#531)
- Preserve profile scope in loop implementers (#527)
- Stabilize base CI integration (#536)
- Fence terminal generation outputs and stabilize e2e contracts (#547)
- Preserve ACP options in loop-managed session profiles (#542)
- Preserve unresolved review findings (#543)
- Mark skipped terminal loop nodes as not taken (#544)
- Sanitize runtime settings when changing providers (#546)
- Ship the AppImage with the static runtime (#548)
- Preserve provider failures before output validation (#545)
- Terminal operating system (#552)
- Stabilize loop recovery and simplify run inspection (#554)
- Keep pending activity visible and repair CI synchronization
- Prevent stale terminal catalog reads from replacing live state
- Honor profile in operator tool catalog (#551)
- Tolerate unmatched terms in memory recall (#569)
- Scope startup tool guidance to session roles (#572)
- Preserve migrated state during update recovery (#574)
- Unify spec-cycle task completion semantics (#575)
- Preserve provider command routing for spawned sessions (#576)
- Preserve prior session profiles and bound metadata warnings (#578)
- Preserve native model reasoning capabilities (#579)
- Make memory opt-in and preserve pressure compaction (#580)
- Resolve post-merge shutdown and verification failures
- Keep loop authoring editable during validation
- Preserve profile scope across loop run views (#583)
- Preserve profile ownership in loop and memory runtimes (#582)
- Reserve shutdown time for required cleanup (#581)
- Retain the Global desktop across workspace catalog changes
- Repair release integration contracts and lifecycle cleanup
- Stabilize release lifecycle races and integration fixtures
- Respect startup and shutdown lifecycle contexts
- Preserve interrupted session identity and bridge progress bursts
- Preserve cancellation delivery and pending activity deadlines
- Load knowledge memories without enabling automation (#590)
- Allow resizing maximized internal windows (#589)
- Delegate bounded native tools to orchestrated workers (#591)
- Emit profile scope from memory extraction (#592)
- Recover layout settings saves and expose apply results (#596)
- Confirm terminal termination when closing windows (#597)
- Reduce excessive CPU in connected sessions (#599)
- Bound session summaries and preserve complete details (#600)
- Reconcile Goal context and session lifecycle (#601)
- Preserve terminal creation scope and accessible title actions
- Preserve exact window titles and wait for reasoning controls
- Deduplicate delivered skill context and gate input-only roles (#607)
- Verify private Tailscale endpoints through tsnet (#608)
- Report effective dream role in memory health (#609)
- Group reasoning and tools in session work segments (#610)
- Add durable notification acknowledgement (#611)
- Complete notification review and main integration repairs
- Keep unread title counts current in background tabs
- Resolve notification integration Go lint findings
- Preserve escalation acknowledgement across neutral events
- Restore finished notifications and timeline disclosure behavior
- Synchronize attention delivery and durable loop state
- Recover stopped session deletion and queue polling (#614)
- Hide internal Goal prompts from the operator queue (#618)
- Recover owned task work after supervised silence stops (#621)
- Repair agent runtime and Goal workflows found in QA (#624)
- Recognize structured Claude authentication status (#632)
- Discover and bind models in provider overlays (#633)
- Preserve zsh startup directory semantics (#630)
- Preserve nested raw terminal input visibility (#631)
- Preserve unicode terminal prompt redraws (#634)
- Complete overlay admission and integration checks
- Render cursor edits in terminal quote lines
- Resolve terminal cwd from the bound session worktree (#641)
- Repair release integration and catalog compatibility
- Stabilize release integration under concurrent startup
- Goal delete session
- Reopen private Gateway files safely on Windows (#646)
- Report checkpoint role availability from compaction configuration (#645)
- Recover marketplace sources and render catalog logos under CSP (#648)
- Repair marketplace CI fixtures and evidence capture
- Cancel unbound goals before deleting sessions (#647)
- Preserve profile scope when deleting sessions (#652)
- Discover Claude reasoning options for each exact model (#658)
- Bootstrap pinned Bun with npm for Vercel builds
- Honor workspace default in session launcher (#668)
- Fixing clarify tool call timeout with keep-alive pings (#661)
- Preserve declared awaited run-loop terminal output (#672)
- Preserve whitespace in session transcripts (#670)
- Wake creator on child turn completion (#685)
- Resolve reported runtime, catalog and delivery failures (#686)
- Restore release nightly coverage and package extension runtimes
- Preserve loop results under SQLite contention (#690)
- Repair profile isolation, runtime recovery, and loop results (#691)
- Skills nested
- Upgrade dependencies and repair CI compatibility (#692)
- Repair release validation and desktop restoration (#694)
- Preserve profile recovery guidance and repair browser validation (#695)
- Preserve SQLite commit outcomes during cancellation (#696)
- Preserve profile entry across query reconciliation (#697)
- Apply the chosen runtime to continued sessions and keep continue/fork top-level (#702)
- Keep live model catalogs current without releases (#701)
- Classify teardown survivors by final process liveness (#713)
- Fold transcript entries incrementally instead of replaying each turn (#715)
- Resolve Windows runtime failures and desktop context menus (#725)
- Reduce session startup and attention overhead (#731)
- Bound scheduled claim attempts before contention backoff
- Allocate run-agent binding epochs for reviewed actions (#735)
- Keep session image previews dismissible (#744)
- Preserve goal origin identity across provider changes (#749)
- Preserve HTTPS origins through the Tailscale gateway (#743)
- Make bundled spec-cycle workflows self-contained (#741)
- Preserve daemon-owned Loop action claims (#748)
- Keep session lists stable with created and name sorts (#752)
- Attribute model catalog refresh failures to providers (#745)
- Drain queued inputs before Goal continuation (#755)
- Render session message cards for Claude and Codex sends (#757)
- Hide daemon-owned verification sessions (#759)
- Keep runtime models clickable during provider failures (#768)
- Tolerate transient session stream reconnects (#769)
- Stop false Goal attention and cut daemon idle cost (#770)
- Keep background subagents running and show them in the composer (#771)
- Keep terminals running across workspace switches (#776)
- Cut idle UI polling and attention bell CPU cost (#779)
- Preserve profile ownership in session actions and subagent rosters (#785)
- Stop warning about and stopping idle sessions (#787)
- Make the idle-session setting drive idle runtime release (#789)
- Deliver session messages to busy targets with operator-first queue, batching, hop model and explicit replies (#780)
- Address merge-train leftovers from #787 #789 #780 #786 (#793)
- Retry pending steer settlement without locking status
- Advance role fallback when the provider refuses an accepted turn (#662)
- Inherit the caller profile for agent-created sessions and keep one global profile selection (#796)
- Align catalog stream test with global profile selection
- Resolve merged PR review and CI regressions
- Align codegen boundaries and runtime test contracts
- Repair release validation and session shutdown races
- Prevent WAL maintenance from blocking shutdown history
- Group completed tool calls during live Goal turns (#807)
- Auto-enqueue dependents after direct run completion (#806)
- Keep transcripts loadable when a tool call crosses a Goal turn (#803)
- Discover releases promptly and expose manual update checks (#808)
- Allow steering active sessions with attachments (#809)
- Reject blank queued-input promotion as a client error
- Retire session windows after list deletion
- Keep first prompts with skills admitted across registry reloads and never drop a refused draft
- Keep hosted tool results schema-valid when they exceed the result budget
- Retain desktop shutdown teardown diagnostics
- Move runtime selector model list issues behind a header warning mark
- Standardize composer toolbar controls and drop the steer/queue badges
- Recover WAL owner checks and storage-failed session stops
- Allow safe cleanup of worktrees with gone upstreams
- Stabilize transcript file summaries during subagent work
- Retain session runtime metadata and aggregate profile folders
- Close the product renderer after shell cleanup
- Scope the session sidebar state to each session window (#844)
- Fit both bundled tool manuals in the skills-disabled startup budget (#849)
- Resolve review findings left open on #842, #844, and #845 (#848)
- Keep the routing coordinator within the 500-line source limit (#850)
- Render Mermaid, enable desktop notifications, and declare session env (#855)
- Stabilize live transcripts and model-aware delegation (#856)
- Avoid interpreting request identities as provider failures (#857)
- Recover releases from Intel Apple networking failures
- Confirm bulk worktree removal and recognize landed patches (#863)
- Bring runtime and attachments to the empty desktop composer (#865)
- Report actionable errors for invalid workspace config (#866)
- Consume first-message handoffs when attachments are removed
- Preserve session message formatting and editing (#874)
- Stop stale session and terminal retry loops (#875)
- Replace newer desktop runtimes that reject the app (#878)
- Keep terminal journal databases outside project directories (#877)
- Scope session monitor routes to the profile and never drop monitor refreshes
- Re-read open monitor lists when the session catalog stream reconnects
- Keep stale provider usage resolutions from restoring disabled targets
- Prevent session deletion from deadlocking the daemon (#880)
- Allow session derivation after root deletion (#884)
- Stage desktop updates before installer shutdown (#886)
- Default new automations to the host time zone with a searchable picker (#889)
- Render supervised terminal calls as compact tool rows (#893)
- Keep skill_view source a string and expose command_source for command_id reads (#892)
- Address terminal and session release review findings

### 🔧 Miscellaneous Tasks

- _(mise)_ Pin Go 1.26.6 (#433)

### 🧪 Testing

- Guard ACP initialize protocol version (#318)
- Align nightly runtime fixtures
- Align dead session recovery coverage
- Preserve loop claim tokens in daemon fixtures (#418)
- Fix cases failing
- Fix failing tests
- Stabilize Windows PTY read readiness
- Drain Windows PTY startup output
- Enable memory for the knowledge browser journey
- Keep noncooperative ACP prompts alive after cancellation
- Select the desktop workspace before awaiting its client
- Wait for connected idle Skills prompt readiness
- Supply valid origins in acknowledgement fixtures
- Label unscoped attention story notifications
- Retain explicit global scope in attention fixtures
- Create escalation fixtures through their lifecycle
- Project escalation events in acknowledgement fixtures
- Persist canonical escalation status in overview fixtures
- Await completed automation run before daemon cleanup
- Wait for terminal command output before detaching
- Refresh credential assertions context after migration
- Cover inactive loop routes with automatic approval (#703)
- Cut duplicated and misplaced tests across the pyramid (#707)
- Wait for subagent card navigation readiness (#753)
- Control popover exit animation time
- Synchronize migration and startup verification
- Apply formatter to blank promotion regression
- Assert bounded caller reads in native policy regression
- Assert specific workspacedb validation errors
- Assert desktop runtime retry before and after replacement
- Align UDS integration runtime with user scope
- Align HTTP integration runtime with user scope

### Release Notes

#### Breaking Changes

##### Extension kits replace Bundles

The Bundle surface is gone. Extensions are now the single packaging unit, and installing one is inert: it publishes no tools and no resources until you explicitly enable it. Before enabling, you can preview exactly what an extension would publish and inspect what it is publishing right now, and any extension that declares network access must have its network requirement digest confirmed by a person. (#291)

- `compozy extension preview <name>` shows what enabling would publish without changing state; `compozy extension inventory <name>` shows the live published inventory. Agents get the same reads through `compozy__extensions_preview` and `compozy__extensions_inventory`.
- `compozy extension enable|disable|update|install` accept `--confirm-network-requirement <digest>`, so a network-declaring extension cannot start publishing without an explicit confirmation recorded on the install.
- `compozy extension secrets set|bind|list|unset` manages write-only environment bindings that are scoped per workspace and stored as secret references, never as values.
- Marketplace kinds are now exactly `extension`, `mcp`, and `skill`.

Migration notes: the whole `compozy bundle` command group is removed (`catalog`, `preview`, `activate`, `list`, `get`, `deactivate`, `network-settings`), along with the `compozy__bundles_*` native tools, the `compozy__bundles` toolset, the `bundle` marketplace kind, and the Bundle API surfaces. There is no alias — rebuild bundle-shaped setups as extensions and enable them explicitly.

##### Runtime hardening and secret-safe provider login

A broad modernization pass across the Go runtime tightened lifecycle and cleanup ownership, ID allocation, task settlement, filesystem confinement, and streaming framing. Most of it is invisible, but it lands several deliberate cuts that change what operators, scripts, and agents see. (#293)

- `providers.<id>.auth_login_command` is now write-only. You can still set it through `config.toml`, `compozy config set`, or `compozy__config_set`, but no read surface returns it. `compozy config show|list|get|diff`, provider status, doctor, Settings, HTTP, and UDS return a safe `login` descriptor instead: whether it is configured, its source, the executable basename, whether that executable is present, and a recommended action.
- Every per-session event database carries an immutable owner and physical identity. A database that was copied between sessions or workspaces is refused before any migration or mutation — no adoption, no rebinding, no automatic repair. The operator recovery path is documented under "Session event store ownership".
- Markdown files under `<workspace>/knowledge/` are injected as a bounded workspace knowledge snapshot before each accepted turn, including task, task-creator, and Heartbeat wakes. It is prompt context for the turn, not durable memory.
- Installing an extension from Git now requires Git 2.37 or newer and reports `extension_git_version_unsupported` when it is older. Git sources must be HTTPS and resolve to public addresses.

Migration notes: `compozy provider auth login --print-command` is removed. The config key `memory.recall.signals.metrics_enabled` is removed with no alias. The task-notification native tools take `workspace_id` instead of `workspace`, and the old input is not an alias. Notification cursor identity and `delivery_id` are now opaque values that must be echoed back byte for byte.

##### implement-tasks replaces the software-delivery Loop

The bundled dev-cycle Loop now does one job clearly: implement authored task files in dependency order. `software-delivery` is gone and `implement-tasks` takes its place, with a five-node graph — `slug_input → load_tasks → implement → execute_task → collect` — and only three inputs. The old second control layer for review, command verification, and human approval is removed from the bundled Loop; task-level validation, self-review, tracking updates, and optional per-task commits stay inside the implementation agent's own prompt. (#325)

- Inputs are now `slug`, `implementer`, and `auto_commit`. The `review`, `verify`, and `approve` nodes and their edges are deleted, along with the verification contract, stale hash fields, and target-branch handling.
- The separate bundled `review-and-fix` Loop is unchanged, and custom Loops can still declare their own command gates — `verify_command` remains part of the generic Loop DSL.
- The catalog, Loop overview, configuration examples, migration guide, web routes, and the official CompozyOS skill all name `implement-tasks`.

Migration notes: this is a hard cut with no alias. Any config, CLI or API call, automation binding, or documentation link that says `software-delivery` must say `implement-tasks`, and the `target_branch` and `verify_command` inputs must be dropped from `[loops.inputs.*]`.

```toml
# before
[loops.inputs.software-delivery]
target_branch = "main"
verify_command = "make gate"
auto_commit = false

# after
[loops.inputs.implement-tasks]
auto_commit = false
```

##### One task-delivery Loop with two execution modes

`implement-tasks` now owns both task-delivery paths. Its default `per-task` mode keeps one isolated `code_implementer` session per task; `mode=orchestrated` uses the bundled `orchestrator` agent to spawn, prompt, verify, and stop one bounded worker per task.

- Four optional runtime inputs choose the conductor, backend workers, frontend workers, and every other worker. Task-frontmatter runtime fields still win over these run inputs.
- `compozy spawn` now accepts provider, model, reasoning-effort, and speed overrides, so orchestrated workers preserve the complete runtime choice.
- Goal output contracts now require the runtime's `complete|blocked` vocabulary, and Goal prompts receive the authored output schema.
- The standalone `orchestrate-tasks` Loop and its docs/catalog entry are removed. Operator-side `[loops.inputs.orchestrate-tasks]` config blocks are now inert and should be deleted; move any desired values under `[loops.inputs.implement-tasks]` and set `mode = "orchestrated"`.

##### Remove memory, Dream, and Knowledge; sessions use native agent compaction

CompozyOS now centers on local agent sessions, Tasks, Loops, Goals, and explicit Gateway access.
Agent memory, Dream consolidation, the Knowledge app, and the workspace `knowledge/` prompt injector
are removed from all product surfaces with no compatibility aliases. CompozyOS also stops compacting
sessions itself: the agent owns its context window, every rebuild of a session into a new agent
session is bounded, and the agent's native compaction is observed and can be requested.

### Migration

Back up `compozy.db` and the daemon state before upgrading, and export any memory database state you
need (index, decisions, Dream history) with the previous release first. Nothing needs editing by hand
after the upgrade; the daemon starts normally:

- Migration `00130_retire_memory.sql` permanently drops the memory tables and
  `goose_db_version_memory`, deletes `memory.consolidated` automation triggers (run history stays),
  and deletes legacy `dream`, `memory-extractor`, and `checkpoint-summary` sessions. Migration
  `00009_unarchive_compaction_spans.sql` restores history that the removed CompozyOS compaction had
  archived (including its transcript entries), so old compacted sessions show their full history again.
- `config.toml` is archived on load: `[memory]`, `[roles.dream]`, `[roles.checkpoint_summary]`,
  `[roles.memory_extractor]`, `[roles.memory_controller]`, `[session.compaction]`, `memory.consolidated`
  trigger entries, and the hook-matcher keys `compaction_reason` / `compaction_strategy` move, commented
  and lossless, to the end of the same file under `# Archived retired memory and compaction settings; these values are inactive.`
  The daemon logs `config.retired_keys_archived` once. If the file cannot be rewritten (it changed
  concurrently, or it is read-only), the daemon logs `config.retired_keys_archive_failed`, loads with
  the retired values inactive, and retries on the next load; the start is never blocked.
- `memory_policy` in `SOUL.md`, retired `compozy__memory*` tool and toolset IDs in tool policies, and
  extension manifest entries `memory.backend`, `memory/*`, and `memory.read|write`, extension
  automation resources triggered by `memory.consolidated`, and the hook-matcher keys
  `compaction_reason` / `compaction_strategy` in `AGENT.md` and `SKILL.md` hooks are ignored with a
  warning. Saved desktop layouts drop the Knowledge window.
- Markdown memory files, `knowledge/` directories, and `ledger.jsonl` files stay on disk and are no
  longer read. No file is deleted, and the session directories of the deleted legacy sessions are never
  recataloged. The ignore and archive rules are removed in v0.6.0.

Port scripts and extensions off `compozy memory`, `/api/memory*`, `compozy__memory_*`, the Host API
`memory/*`, and the `memory.backend` capability; no replacement memory feature is provided. New and
changed surfaces, all experimental: `compozy session compact`, `POST .../sessions/{session_id}/compact`,
`compozy__session_compact`, the Compact now action, the `compaction` transcript item, the reshaped
`session.compaction_fired` payload and usage markers, and observation-only `context.pre_compact` /
`context.post_compact` hooks with a `compaction_trigger` matcher.

There is no in-place downgrade. Restore a complete pre-upgrade backup before running an older binary.
See the [migration guide](https://compozy.com/docs/migration#memory-removal) for the state disposition
and integration changes.

##### Remove Network, Bridges, and managed Sandbox products

CompozyOS now centers on local agent sessions, Tasks, Loops, memory, and explicit Gateway access.
Network, Bridges, and managed Sandbox capabilities are removed from all product surfaces with no
compatibility aliases. HEARTBEAT, SOUL, Task autonomy, Goal nodes, session supervision, attention
notifications, task status cursors, and provider-native execution policies remain supported.

### Migration

Back up the daemon state and workspace `.compozy/` directories before upgrading. Export any retired
product history using the previous release first. Migration `00121_retire_network_bridges_sandbox.sql`
permanently drops Network state and wake runs, Bridge instances/routes/deliveries and task subscriptions,
notification presets/delivery permits, Network-actor triage state, and retired fields on retained records. It clears retained Task
references to removed Network wake runs and removes Loop channel-message events. Retained local sessions,
Tasks, ordinary runs, workspaces, memory, SOUL, and HEARTBEAT state are preserved.

Remove Network, Bridges, and managed Sandbox configuration and request fields. Port scripts and extensions
to the current CLI, routes, tools, and SDK; no replacement messaging or remote Sandbox feature is provided.
Gateway requirements move to `[gateway]` with `gateway.private` / `gateway.public` permission atoms,
`gateway_requirement_digest`, and `--confirm-gateway-requirement` / `confirm_gateway_digest` confirmation.
The previous Gateway consent tuple remains recorded. Legacy `network_participation` manifests must
be rebuilt with `[gateway]` and their new requirement digest confirmed; no legacy manifest conversion
or implicit Gateway authorization is provided.

There is no in-place downgrade. Restore a complete pre-upgrade backup before running an older binary.
See the [migration guide](https://compozy.com/docs/migration#networks-bridges-and-sandbox-removal) for the
state disposition and integration changes.

##### An agent can no longer send a session message to its own session

`compozy__session_prompt` now refuses a call whose `session_id` is the calling session. The call fails with `invalid_request` ("session_prompt cannot target the calling session.") and nothing is admitted. A self-prompt could only queue into, steer into, or interrupt the caller's own turn, so it never did useful work. Now that every session message carries its sender and can request a reply, it would also make a session reply to itself.

- Only calls made from an agent session to that same session are refused. Messages to other sessions, operator prompts from the CLI and HTTP, and `compozy session prompt` behave as before.
- A send admitted before the upgrade and retried with the same `message_id` and `idempotency_key` still returns its original result.

Migration notes: this ships without the usual one-release deprecation window. The exception is recorded in the agent-collaboration spec (Business Rule 18, ADR-002). To keep working in the same session, end the turn. To schedule work, use a subagent (`compozy__subagent_delegate`) or `compozy session prompt` from the operator.

##### Terminal history stays outside project directories

Terminal journal databases now live in `~/.compozy/workspaces/<workspace-id>/compozy.db`, beside
the workspace's retained terminal artifacts and recordings. The configured `COMPOZY_HOME` is
respected. Terminal use no longer creates SQLite databases or WAL/shared-memory sidecars in the
project's `.compozy/` directory.

## Migration notes

This is an explicitly approved storage hard cut. Existing `<project>/.compozy/compozy.db` files
are not imported, read, modified or deleted. The new journal starts empty, so old command history
and its recording/artifact index are not available through the journal after upgrading. Retain
the old files if you need that history; never remove SQLite files while an older daemon uses them.
New history persists across restarts and remains isolated by workspace and profile.

##### The desktop app is now Electron

The Tauri/Rust desktop host is replaced by an Electron shell with a narrow preload boundary, and updating became one durable daemon-owned operation exposed identically through the CLI, HTTP, UDS, Settings, and the menubar. The app provisions the bundled daemon from an empty home, or attaches to a compatible daemon that is already running without taking ownership of it, keeping single-instance focus, deep links, safe navigation boundaries, page zoom, window geometry recovery, diagnostics, logs, and the owned-versus-attached quit contract. (#424)

- Runtime and App are separate update tracks with operation progress, holder-aware blocked state, staged-next-launch state, apply and cancel actions, and truthful absence when a track is unsupported.
- A keyboard-accessible menubar indicator appears only when an update is actionable and navigates to Settings. The renderer holds no desktop-only update authority, and the SPA behaves the same in a browser and in the app.
- Desktop artifacts are planned, inventoried, and channel-checked as one release authority, with notarization and signing input checks and packaged smokes provisioned from empty isolated homes. On macOS the ZIP and on Linux the AppImage are the updater artifacts; DMG and DEB are install artifacts only.

Migration notes: this is a hard cut with no compatibility bridge. The Tauri runtime, commands, permissions, capabilities, fixtures, generated bindings, Cargo dependencies, build configuration, scripts, config keys, docs, and tests are deleted rather than deprecated. Install the app from the artifacts published with this release. The installed-app update walk from one beta to the next was not verified for this build, so the App track must be proven by a release owner across a fresh beta pair before it is treated as delivered.

##### The OS Release

CompozyOS v0.3 is a new operating system boundary for agent work. Sessions, tasks, loops, memory,
permissions, automation, the OS shell, and Compozy Network now share one daemon-owned state model.
People can start and inspect that work from the web, CLI, HTTP/SSE, or UDS. Agents can operate the
same runtime through structured tools and extension contracts.

This is a breaking beta. The command, package, environment, storage, API, and tool namespaces move
to CompozyOS, and several v0.2 surfaces have deliberate replacements or removals. Follow the
[v0.3 migration guide](https://compozy.com/runtime/migration/) before replacing an existing install.
The maintained v0.2 line and its collateral remain on `legacy/v0.2`.

Install the beta through the verified hosted installer, `@compozy/cli@beta`, or the explicit
`github.com/compozy/compozy@v0.3.0-beta.1` Go version. The beta channel may change before v0.3.0
stable; production rollouts should pin the version and review each prerelease.

The repository was already MIT licensed. v0.3 corrects stale BSL-1.1 text in distribution metadata;
it does not relicense the code.

##### Twelve long-tail providers leave the built-in registry

CompozyOS now ships only the built-in providers people actually use: `claude`, `codex`, `agy` (Google Antigravity), `gemini`, `opencode`, `kimi-cli`, `qwen-code`, `copilot`, `cursor`, and the `pi_acp` harness with `pi`, `openrouter`, `zai`, `moonshot`, `vercel-ai-gateway`, and `xai`. Twelve providers with no owner and no end-to-end validation leave the registry. With Google Antigravity added, the current catalog contains 15 built-ins. Each still runs as a custom `[providers.<id>]` entry, and existing references keep working for one release. (#761)

- Removed standalone ACP CLIs: `hermes`, `openclaw`, `blackbox`, `cline`, `goose`, `junie`, `kiro`, `openhands`, and `qoder`.
- Removed `pi_acp` API-key providers: `mistral`, `groq`, and `minimax`.
- Removed aliases: `blackbox-ai`, `blackboxai`, `cline-cli`, `goose-cli`, `hermes-agent`, `junie-cli`, `open-hands`, `openhands-cli`, `openclaw-cli`, `qoder-cli`, `minimax-ai`, `minimax-cn`, `mistralai`, and `mistral-ai`.
- Provider lists, provider inspect output, HTTP and UDS provider payloads, the model catalog, Settings, and the provider pickers no longer offer them.
- Hermes and OpenClaw lose their dedicated behavior. CompozyOS no longer treats them as native readers of `.agents/skills`, so the Agents skill source has no native readers and CompozyOS injects those skills for every provider. It also stops managing `HERMES_HOME` and `OPENCLAW_STATE_DIR` for isolated provider homes, stops running live Hermes model discovery, and stops applying the provider-managed runtime strategy to OpenClaw.
- Sessions and transcripts recorded with a removed provider stay readable: history, transcript, and inspector.

Migration notes: until v0.5.0, a reference to a removed ID or alias keeps resolving with the former built-in definition. That covers `defaults.provider` in `config.toml`, a partial `[providers.<id>]` override, an agent definition's `provider:`, Loop and automation runtime defaults, and persisted sessions. The daemon logs one `provider.retired_builtin` warning per ID with `removed_in=v0.5.0` and a `replacement` field that holds the former `[providers.<id>]` entry. The warning never echoes operator-written values. Its `action` field says to add the entry, or, when `[providers.<id>]` tables already exist, to merge it into them by adding each missing key and keeping every value already set. An existing `auth_mode` or `credential_slots` choice is respected: the replacement then adds no credentials. Log redaction masks secret references, so for `mistral`, `groq`, and `minimax` the logged entry omits the `secret_ref` line and the warning's `action` field names the value to add back (`env:<TARGET_ENV>`). Declaring `[providers.<id>]` with its own `command` (plus `harness = "pi_acp"` for `mistral`, `groq`, and `minimax`) makes it a plain custom provider and silences the warning. In v0.5.0 the shim is removed, and an undeclared reference fails like any unknown provider (provider unavailable). To keep Hermes:

```toml
[providers.hermes]
display_name = "Hermes"
command = "hermes acp"
```

To keep Mistral (Groq and MiniMax follow the same shape with `GROQ_API_KEY` / `openai/gpt-oss-120b` and `MINIMAX_API_KEY` / `MiniMax-M2.1`):

```toml
[providers.mistral]
display_name = "Mistral"
command = "npx -y pi-acp@latest"
harness = "pi_acp"
runtime_provider = "mistral"

[providers.mistral.models]
default = "devstral-medium-latest"

[[providers.mistral.credential_slots]]
name = "api_key"
target_env = "MISTRAL_API_KEY"
secret_ref = "env:MISTRAL_API_KEY"
kind = "api_key"
required = true
```

The other former commands are `openclaw acp` (with `session_mcp = false`), `blackbox --experimental-acp`, `npx -y cline@latest --acp`, `goose acp`, `junie --acp true`, `kiro-cli-chat acp`, `openhands acp`, and `npx -y @qoder-ai/qodercli@latest --acp`.

#### Features

##### Agent Plugins install as extensions

CompozyOS ingests [Agent Plugins 1.0.0](https://agent-plugins.org/) packages as extensions with no product-specific manifest. A portable plugin contributes skills plus local or remote MCP servers while keeping the existing extension lifecycle, trust, isolation, diagnostics, Marketplace, CLI, HTTP, UDS, native-tool, and Web management surfaces. (#419)

- Manifest discovery and validation are strict: fixed-location skills and MCP configuration, closed schemas, deterministic diagnostics, native-manifest precedence, and safe rejection of unsupported components.
- Portable skills and stdio or streamable-HTTP MCP servers are synthesized into the canonical extension model, with absolute `PLUGIN_ROOT` and `PLUGIN_DATA` expansion, single-token stdio commands, package-root working directories, remote-header bindings, URL policy, and secret redaction.

Migration notes: end-to-end delivery is claimed only for the provider paths proven end to end, Claude Code and Hermes. OpenClaw's current ACP bridge advertises `session_mcp=false`, so CompozyOS fails closed instead of pretending to deliver session MCP servers.

##### Agents operate commands without the UI

Everything the palette does is reachable from the CLI, HTTP, UDS, and native tools, with the same reasons and the same gates. An agent supervising CompozyOS discovers a command, checks its contract, targets a client, invokes it, and follows the approval — never depending on a browser. (#441)

- Native tools: `compozy__cmd_palette_list` reads the daemon-canonical catalog for the bound workspace, and `compozy__cmd_palette_invoke` runs one command with `id`, optional `args`, and optional `client`. Availability, targeting, single-flight, and approval rules all still apply.
- Every refusal is structured and carries the same text the UI row shows: `command_not_found`, `invalid_arguments` naming the fields, `no_attached_shell`, `multiple_clients` listing every attachment ID, and `already_running`.
- HTTP and UDS expose the catalog, clients, invocation, and stream under `/api/cmd-palette/*`, plus rank signals, usage, pins, and personalization. Approvals are read and canceled through `/api/tools/approvals/{id}`.
- Configuration parity is complete: bindings, aliases, pins, and personalization resets go through the same validated daemon paths Settings uses, and a change made by an agent reaches connected shells without a restart.
- `compozy approvals show|cancel` is a new top-level verb for the tool-approval lifecycle behind any invocation.

```bash
compozy cmd-palette invoke session.new --client <attachment-id> -o json
compozy cmd-palette invoke <destructive-id> -o json   # returns approval_pending + approval_id
compozy approvals show <approval-id> -o json          # pending → terminal
compozy approvals cancel <approval-id>
```

##### See every project at once with All projects

The topbar globe now turns on **All projects**, a real place to work. Sessions, Tasks, Loops and Goals,
Automations, Terminals, Worktrees, Agents, Home, and needs-you badges list every project plus User,
and each row names its project. Items open on the All projects desktop without switching projects,
New session asks which project (and, under All profiles, which profile) it belongs to, and turning
the globe off returns to the project or User exactly as you left it. Listing toolbars gain a
**Project** filter, and the session list gains **Group by** (None, Project, Profile).

- CLI: `--all-workspaces` on `loop runs`, `loop requests`, `loop list`, `task list`,
  `automation jobs|triggers|runs|suggestions`, `worktree list`, `terminal list`, and `agent list`, with
  a `PROJECT` column (`User` for User rows, `?` when unknown).
- HTTP/UDS: `all_workspaces=true` and repeatable `workspace_ids` (`@user` for User) on sessions,
  tasks, the task dashboard, the overview, and automation jobs, triggers, and runs, with their existing
  envelopes and app access. New operator-only aggregates that refuse app tokens: `/api/loop-runs`,
  `/api/loop-requests`, `/api/loops`, `/api/worktrees`, `/api/terminals` (local only),
  `/api/automation/suggestions`, and `/api/agents/aggregate`. Agents need the unrestricted grant to read
  them; others get `agent_scope_denied`. New errors: `workspace_breadth_invalid`, `workspace_reserved`,
  `window_binding_invalid`.
- Automation runs record the project of the job or trigger that started them (`workspace_id`,
  `attribution`); runs whose project cannot be established read **Unknown project**.
- Window, desktop, and layout tools accept `workspace: "global"` for the All projects desktop
  (operator only; every agent is refused).

Breaking: the needs-you bell's `workspace_label` for items without a project changes from `"Global"`
to `"User"`. It is a display string; match on `workspace_id` instead.

Migration notes: `shell.sessions.scope` is deprecated. Through v0.4.0 it stays stored and returned,
old clients may keep writing it, and each write warns and names `shell.sessions.group_by` and the
topbar globe. While `group_by` is unset, `scope = "all-workspaces"` groups the list by project; an
explicit `group_by` wins. In v0.5.0 the daemon turns `scope = "all-workspaces"` into
`group_by = "project"` when grouping is unset, drops the key with a logged notice, and removes it from
`config.toml` on the next apply; it never blocks startup. To migrate now, run
`compozy config unset shell.sessions.scope` and `compozy config set shell.sessions.group_by project`.
Automation run history is kept: older runs whose job or trigger still exists get its project
(`derived`), the rest stay `unknown`. Per-project desktops and saved layouts are unchanged; All
projects uses the profile's existing `global` desktop.

##### Build apps on CompozyOS with TypeScript and Go

External applications can now connect to a running CompozyOS daemon with `@compozy/client` or
`github.com/compozy/compozy/sdk/go/client`, create sessions, call typed operations, and read agent
replies and live events. The daemon continues to own execution and durable transcripts.

- `Compozy.connect()` discovers the local daemon. Generated resource methods cover JSON operations;
  `prompt()` handles streamed and accepted replies, `promptResponse()` forwards a UI message stream
  through your server, and `events()` reads SSE with bounded reconnection. The Node-only
  `@compozy/client/node` entry can start a private daemon and stops only one it owns.
- The standard-library-only Go client discovers the Unix socket first and exposes generated typed
  methods and event streams, plus the prompt stream entry point. Both clients report major/minor
  version mismatches without blocking the connection.
- `compozy app-token create|list|update|revoke` and local `/api/app-tokens` routes manage named bearer
  tokens. Creation reveals the secret once. Exact origin allowlists let browser apps call the
  explicitly allowed operations; management and privileged operations remain local. Revocation
  rejects new requests and closes the token's streams. App tokens never authenticate Gateway
  listeners and remain separate from paired devices.
- `GET /api/openapi.json` serves the running release's valid OpenAPI 3.0.3 document with named
  component schemas, ETag caching, and gzip. Prompt responses now describe their actual stream
  contract. Code generation produces both clients and the SDK samples shown in API reference pages.
- The Web app uses API types from the public package. The new **Build an app** documentation covers
  Node, a server-backed chat UI, browser access, Go, and token administration.

Experimental in this release: names and shapes may change in the next release without a deprecation window. Pin the exact
version. This applies to the client facade/resource layout, Node entry point, Go client, app-token
CLI/HTTP, and browser-access error codes. Existing daemon operations and the runtime OpenAPI endpoint
retain their normal compatibility guarantees.

Migration notes: the app-token schema migration is additive and preserves existing devices,
profiles, sessions, and credentials. Existing local callers and the same-origin CompozyOS Web app
continue to work without an app token. Aborting a client stream only detaches the reader; explicitly
cancel a session prompt to stop its turn.

##### Ask the agent when nothing matches

A query with no strong result no longer dead-ends. The palette offers one visually distinct `Ask agent: '<query>'` row; pressing Enter creates a session with the workspace's default agent and uses the query as the opening prompt. (#441)

- Nothing is sent before Enter. Typing never carries the query to a provider, and a rapid double Enter still creates exactly one session.
- A weak-but-real match keeps both the results and the fallback row; only a query below the served threshold is fallback-only.
- With no workspace default agent, Enter opens the agent picker first. If the session fails to start, the failure names its reason and the palette reopens with your query intact.
- Turn it off in Settings → Palette, or set `fallback_targets = []`. Both report the same desired state, and the row disappears immediately.

```toml
[cmd_palette]
# The current runtime accepts "agent". Use [] to disable the fallback row.
fallback_targets = ["agent"]
```

##### Attention: know which session needs you

CompozyOS has one daemon-owned attention model. Pending input, permission requests, finished-unseen sessions, operator presence, notification delivery, and cross-workspace session discovery are runtime state instead of per-surface guesses. Orchestrator agents get structured wait, spawn, stop, approve, clarify-answer, prompt-cancel, and notify controls across native tools, CLI, HTTP, and UDS, so an agent supervising other agents no longer polls a shell or depends on the web UI to act. (#422)

- The global catalog persists canonical attention revisions, pending interactions, seen and settled state, and cursor-stable attention ordering.
- Presence leases, attention summaries and events, sanitized interaction discovery, generalized waits, prompt cancellation, operator notifications, and session wake propagation are available on every transport, with deterministic CLI exit behavior.
- Desktop shortcuts moved to a daemon-owned, configurable keymap, and the command palette gained nested views including an attention-first Sessions view.

##### Batuta in the Marketplace

Batuta v0.1.0-beta.3 ships as a curated community extension, so operators discover and install it from the Marketplace instead of going through the unverified GitHub-install consent flow. (#432)

- Its agent, skill, and Loop are resource-only and vendored for review, pinned to a deterministic archive digest.
- It installs from the `community` tier and still requires explicit enablement before it publishes its resources.

##### Bundled Tailscale connectivity extension

Gateway reachability ships with a first-party provider. The `tailscale` extension runs a Tailscale
node inside the CompozyOS process through `tsnet`, against the operator's own account — nothing else
to install, and CompozyOS operates no relay, server, or account on anyone's behalf. The private tier
serves `https://compozy-gateway.<tailnet>.ts.net:8443` on the tailnet; the public tier serves the
same hostname over Tailscale Funnel on 443. (#331)

- Bind the auth key once with `compozy extension secrets set tailscale --env TS_AUTHKEY` (hidden
  input); the value never appears in output, status, or diagnostics.
- The extension declares required Live network participation for `gateway.private` and
  `gateway.public`, so enabling asks for a one-time digest confirmation — and asks again only when
  that declaration changes.
- First activation provisions the HTTPS certificate before the Funnel listener opens, verifies
  public endpoints through authenticated DNS-over-TLS (`gateway.verify.public_dns_resolver`), and
  keeps unverified listeners staged with bounded retries instead of tearing them down.
- Third-party providers implement the same `connectivity.provider` contract from the Go and
  TypeScript SDKs, gated by install-source trust and control-digest re-confirmation on every enable
  and boot.

##### Complete Loop node lifecycle

Loops now have a full declarative failure contract at the node level and precise repair controls at the operator level. Authors classify failures, declare retries with backoff, route errors, absorb them with `allow_fail`, set attempt timeouts and deadlines, emit `on_*` effects, and add durable wait nodes. Operators pause, resume, cancel, kill, or requeue individual nodes and list what is waiting, quarantined, retrying, or asking for attention — all from the CLI, HTTP, UDS, native tools, and MCP, without opening the web UI. (#305)

- `compozy loop cancel` drains a run safely and `compozy loop kill` closes it immediately; `compozy loop node pause|resume|cancel|kill|requeue` repairs a single node, and `compozy loop nodes --state waiting|quarantined|attention|retrying` inventories a run.
- Agents get the same controls through `compozy__loop_cancel`, `compozy__loop_kill`, `compozy__loop_node_pause`, `compozy__loop_node_resume`, `compozy__loop_node_cancel`, `compozy__loop_node_kill`, `compozy__loop_node_requeue`, and `compozy__loop_nodes`; `compozy__loop_status` now reports node lifecycle state.
- Repeated failure on one node quarantines that node instead of terminating the run, so independent lanes keep working, and the failure cause is classified rather than matched from a magic string.
- Long-running Loop-bound sessions are no longer killed on elapsed time. Liveness is judged from real evidence, and prolonged silence raises attention instead of ending the work.
- Defaults are tunable through `loops.defaults.delivery.*`, `loops.defaults.watch.*`, and `loops.breaker.*`, and new blocking lint rules reject invalid routes, impossible timing, malformed effects and waits, and watch sources without a stable identity.

Migration notes: `compozy loop stop` is deleted — the CLI verb, the HTTP route, and the `compozy__loop_stop` native tool. Choose `cancel` or `kill` explicitly. Extension watch sources must now declare `event_key`; a source without a stable event identity is rejected before a run starts.

##### Correct one output, repair one lane

Operators can fix a settled node output without rewriting what actually happened, and can act on a single fan-out cell without disturbing its siblings. (#427)

- **Amend output** applies to a settled output while its run, node, or cell is parked, and appears only when the node declares an output shape to validate against. It shows the recorded original read-only beside the corrected value and takes a reason.
- Amendments are append-only: the recorded output is never rewritten, the corrected value becomes what resume and downstream reads see, and both stay visible in history and in a diff. Amending does not re-run consumers — pair it with **Rerun from here**.
- Run detail returns `amendments[]` with bounded, redacted values, or a byte-size and content-hash summary for large data. No API reads an amendment's private output reference directly.
- The control is available as `compozy loop node amend`, `POST /loop-runs/:id/nodes/:node/amend`, and `compozy__loop_node_amend`.
- `--item` (or `item_index`) pauses, resumes, cancels, or kills one fan-out cell without touching the rest of the window.

```bash
compozy loop node amend --run-id <run-id> --node build --item 3 \
  --payload '{"artifact":"dist/app-1.4.2.tgz"}' --reason "wrong tag captured"
```

##### Cursor models come from your account

Cursor used to look curated in CompozyOS but was not truthful to the account that was signed in: a small hand-written list stood in for the real catalog and, worse, acted as an allowlist that rejected valid model ids before Cursor ever saw them. CompozyOS now reads the account catalog from `cursor-agent models` before a session exists, and exact provider model ids are forwarded unchanged. (#320)

- The first catalog read bootstraps Cursor discovery once and persists the outcome; later reads serve the cache, and explicit refresh is the refresh boundary. In the QA account this surfaced 193 real models, including `composer-2.5`.
- Only `id - display name` rows are parsed. Headings, tips, duplicates, and empty output can never become invented models.
- Curated data is metadata again, not membership policy. Sessions and Loops accept ids like `cursor/composer-2.5`, and an unknown _provider_ still fails with a structured `unknown_provider` error.
- `providers.<id>.models.discovery` applies live — no daemon restart. A provider outage records the failure and keeps the rows you already have; disabling discovery clears them and records `disabled`.
- In the web runtime selector, "Use an exact custom model ID…" now opens a dedicated field: empty input cannot be committed, typing turns the action into `Use "<id>"`, Enter and click both commit, and closing returns to normal catalog search.
- Cursor keeps the operator `HOME` its `native_cli` login contract expects.

Migration notes: the curated Cursor allowlist and its session preflight are deleted with no compatibility bridge. If a provider rejects an id, that provider's error is now the authority.

##### Every domain opens inside the palette

> Historical note for #441: Network and Bridges were subsequently removed. Their views and
> command IDs below are no longer available. See the
> [migration guide](https://compozy.com/docs/migration#networks-bridges-and-sandbox-removal)
> for the current product boundaries and upgrade steps.

The palette is not only a launcher — it browses. Sessions, Tasks, Loops, Jobs, Agents, Triggers, Marketplace, Bridges, Knowledge, Vault, Worktrees, Network channels, and Extensions each open as a view without leaving the overlay, and views stack so one selection can push the next. (#441)

- Four view kinds ship: **list**, **detail**, **grid**, and **form**. Lists carry domain chips with truthful counts and single-select semantics; a chip with zero matches names the filter and clears in one keystroke.
- State badges come from the shared status vocabulary and always pair a glyph with a label — never color alone.
- Selecting a row previews its metadata and sanitized text in a detail pane without stealing focus from the list, and the pane clears when the row disappears from another surface instead of showing stale content.
- Form views traverse typed fields in declared order, block an invalid submit on the first failing field, and discard values when you pop the view.
- Vault rows show names and metadata only. A secret value never enters a view, a preview, or a match highlight.
- A cold open shows a loading state, never a blank list dressed up as empty; an oversized list either scrolls virtually or states the exact `showing N of M`.
- Views stream patches, so a list already on screen updates in place as the runtime changes.

```bash
compozy cmd-palette list --source core -o json | grep palette.view.
# palette.view.sessions, .tasks, .loops, .jobs, .agents, .triggers,
# .marketplace, .bridges, .knowledge, .vault, .worktrees,
# .network-channels, .extensions
```

##### Extensions contribute commands and views

An extension can add its own commands and views to the palette from `resources.cmd_palette`, beside its tools. CompozyOS validates the contribution during `extension build`, `extension validate`, install, and development reload, and prefixes every local ID with the extension name — `capture` from the `notes` extension becomes `ext.notes.capture`. (#441)

- The action union is closed: `tool` calls a tool the same extension owns, `view` opens one of its views, `navigate` opens a CompozyOS app, and `url` opens an external link. Extensions cannot declare client operations.
- A declarative view names a **read-only** tool as its source and returns the shared `v1` view payload, which the daemon validates before rendering. A mutating, destructive, interactive, or open-world tool is rejected at validation time, so opening a view never starts an approval flow.
- A programmable view sets `program: true` and is backed by the public `view.provider` surface, with patch streaming for live updates. Start from the template with `compozy extension init notes --template view-provider-ts`.
- A command can ship a `default_shortcut`. If that chord already belongs to something else, the default stays dormant and the conflict is visible in Settings instead of silently stealing the key.
- Destructive extension commands must declare themselves and supply confirmation copy; the same approval gates apply to them as to core commands.

```ts
resources: {
  cmd_palette: {
    commands: [{
      id: "capture",
      title: "Capture note",
      section: "Notes",
      icon: "pencil",
      action: { kind: "tool", tool: "capture_note" },
      default_shortcut: "alt+shift+KeyN",
    }],
    views: [{
      id: "recent",
      title: "Recent notes",
      kind: "list",
      source: { tool: "list_recent" },
    }],
  },
},
```

##### Fan-out settles with an honest count

A fan-out can declare how it settles, and a partial result stays partial everywhere it is read instead of being rounded up to success or down to failure. (#427)

- `strategy` accepts `wait_all` (the default), `fail_fast`, `race`, and `best_effort`. `best_effort` requires both a threshold — a percentage like `66%` or a count like `{ count: 2 }` — and an explicit `missing: acceptable`.
- A collect result is `succeeded`, `partial`, or `failed`, and its output carries `total`, `succeeded`, `failed`, `canceled`, `coverage_rate`, and `partial`.
- Live counts read through `nodes.<fan-out-id>.progress.*` — `total`, `succeeded`, `failed`, `canceled`, `running`, `pending`, `settled`, `success_rate`, `failure_rate` — with the short `progress.*` form inside the fan-out body. Rates are `0` for an empty collection.
- The run page separates lanes that succeeded, lanes that failed, lanes the strategy canceled, and lanes that never materialized because the window did not open them. Partiality is a run-level fact (`completion_state`), so it reads `partial` in the outcome card, the run lists, and a diff. A wide fan-out reports aggregate counts instead of one row per lane.
- The fan-out window has no daemon-wide ceiling; logical width stays bounded by each node's positive `max_fan_out`. Write-time validation rejects a negative `fan_out_width`.

```yaml
- id: inspect_files
  class: control
  kind: fan-out
  collection: "{{ .nodes.changed.output.files }}"
  bind_as: file
  strategy:
    kind: best_effort
    threshold: 66%
    missing: acceptable
```

##### First-class Git worktrees

Git worktrees are runtime objects across the daemon, Web desktop, CLI, HTTP and UDS, native tools, extensions, configuration, generated contracts, and documentation: create, adopt, discover, inspect, reconcile, dismiss, and safely remove isolated checkouts. Sessions, Task runs, fan-out workers, and Loop environments bind to an exact worktree without losing the parent workspace's config, skills, agents, or memory. (#388, #410)

- The new worktree domain owns Git capability detection, canonical repository identity, naming and placement, per-repository mutation locking, and durable lifecycle state.
- Creation is a phased `pending → ready` operation with recorded ownership checkpoints, bootstrap copy and setup support, cancel-safe rollback, and boot recovery.
- Adoption verifies the linked checkout, the common Git directory, main-checkout exclusion, and repository identity before registering it. Discovery merges Git-known checkouts with durable records without turning a discovered row into an adopted worktree.
- Removal fences the record as removing, rechecks session activity and Git safety under the repository lock, preserves branches and history, and requires an explicit second step for dirty or unique-unpushed work.
- Finishing work runs through a truthful assisted-exit ladder for commit, push, pull request, merged evidence, and cleanup. Dismissed tombstones release their reserved name, exit actions resolve caller references to canonical record ids, and CLI mutation output keeps worktree identity.

##### Grouped skill directories

CompozyOS now discovers `SKILL.md` definitions at any depth below each skill root, so teams can organize capabilities under folders such as `marketing/content/` without changing frontmatter identity or normal precedence. `compozy skill create <name> --group <relative/path>` now scaffolds grouped workspace skills safely.

##### Keep sessions alive while observable work is still running

Session supervision now considers agent progress, running tools, active children, Loop runs, task leases, and scheduled waits. A quiet transcript alone no longer means the session is idle. If a work-signal source cannot answer, supervision reports attention and suspends automatic stopping.

Observed silence warns after 30 minutes by default and enters the normal stop ladder after another 10 minutes; fresh work cancels the pending stop. Network Live participation has no aggregate wall-time limit by default, while explicitly configured and other budgets remain effective.

Capacity starvation now escalates visibly. Blocked automation fires defer durably and resume after restart, and scheduler counters distinguish skipped wakes from successful work.

PR: [#557](https://github.com/compozy/compozy/pull/557).

##### Feedback semantics for durable Loops

A rejected Loop generation no longer restarts blind. The rejection is carried into the next attempt as context, only the producers responsible for it are re-run, and an opt-in ratchet keeps the best-scoring generation instead of losing it to a later regression. Every generation now records its origin, its parent, the gate verdict, the score, and the blocking issues inside claim-fenced transactions, so the CLI, HTTP, UDS, native tools, SSE, and the web UI all read the same durable run truth. (#290)

- Loop templates can read `previous.*` (including `previous.generation` and `previous.route_causes`) and `best.*` to steer the next attempt from what actually failed.
- Metric gates take a direction — `maximize` or `minimize` — plus a `min_delta` improvement threshold, so a regression is rejected deterministically. Invalid thresholds fail authoring with `metric_min_delta_invalid`.
- `compozy__loop_status` and `compozy__loop_runs` project score, best generation, gate verdict, and generation origin and parentage; run detail, catalog, and recent-runs views render the same fields.
- `compozy extension list` and `compozy extension status` accept `--workspace`, so agents can inspect workspace dev overlays without dropping to raw HTTP.

Migration notes: this is a greenfield hard cut that discards existing Loop run history. The migration clears Loop runs, run events, gate decisions, generation outputs, goal turns and checkpoints, session bindings, and output blobs, along with the task and automation runs that referenced them. Export anything you need before upgrading.

##### Loop inputs that know what they point at

A Loop input can declare the kind of thing it accepts, and every surface that edits inputs now validates against the real workspace catalog before anything starts. A wrong agent name, a retired skill, or an unsupported model is caught at the field that caused it instead of failing deep inside a run. (#427, #438)

- New input types: `agent` (an exact agent name), `ref` with a closed `ref.kind` of `skill`, `loop`, `worktree`, `session`, `workspace`, or `secret`, and `runtime` (`{ provider?, model?, reasoning? }`, accepting exact custom model IDs). A string-like input may still declare `enum`, and those choices take precedence over a catalog picker.
- Effective values resolve one field at a time: run input, then workspace config, then global config, then the definition default. The daemon validates the winning value immediately before a dry run or a run, including entity existence and runtime support.
- A failure starts no run, creates no task and no external action, and returns the same `input_validation` payload — `{ loop, field, kind?, value?, origin, reason }` — over HTTP, UDS, CLI, native tools, and the web form, which attaches the reason to that field.
- The same typed controls appear wherever Loop inputs are edited: the run form, scheduled automation, event-trigger mappings, fork and amend flows, and human-request answers annotated with `x-compozy-kind`. Every surface submits the exact stored identifier — a display label is never treated as a reference.
- The run form reuses the canonical runtime selector instead of free-text provider, model, and reasoning fields. From the CLI, a runtime input also accepts the compact `provider/model@reasoning` form, with `-` leaving provider or model unset.
- `compozy loop run` prompts in an interactive terminal only for supported required inputs still missing after defaults; `--no-prompt` fails instead, and structured or non-interactive input never prompts, so scripts stay deterministic.
- Secret inputs expose Vault reference names and metadata only — a secret value never enters a catalog or an error payload. Two native tools back the new pickers: `compozy__agent_list` and metadata-only `compozy__vault_list`.
- `params.runtime` binds a declared `type: runtime` input through an exact reference such as `{{ .inputs.worker_runtime }}`. Provider, model, and reasoning are validated at bind time, while literal runtime objects keep compile-time typo detection, and the resolved runtime records `input` provenance.
- If a saved reference is no longer listed, the field keeps the exact value visible so the daemon returns a field-level error instead of silently replacing it.

```yaml
inputs:
  reviewer: { type: agent, default: code_reviewer }
  release_token: { type: ref, ref: { kind: secret } }
  worker_runtime:
    { type: runtime, default: { provider: codex, model: gpt-5.5-codex, reasoning: high } }
```

##### Loops can stop and ask you a question

Two new ways for a Loop to bring a person into a run: an `ask` node parks the run until someone answers a question, and a `review` block parks an action node until someone decides on the arguments it is about to run with. Both are answerable from the web run page, the CLI, HTTP, UDS, and native tools, so an agent supervising a Loop never depends on the web UI to unblock it. (#427)

- `compozy loop requests` lists what is waiting, `compozy loop request` reads one, and `compozy loop respond` answers it. Agents get `compozy__loop_requests`, `compozy__loop_request`, and `compozy__loop_respond`.
- The run page's **Needs you** region presents one question at a time — a "Question 1 of N" header steps through several instead of stacking forms. The bounded redacted context preview and the node and generation that asked sit behind a closed **Details** disclosure.
- The answer form renders only what the daemon authorized. An ask generates its fields from the `expect` schema, with enum values as choices and booleans as Yes or No; a review shows the proposed arguments with that node's own decision allowlist, so an unauthorized decision is absent rather than a disabled button. On `edit`, the fields arrive pre-filled with the proposed arguments.
- An answer that fails the shape comes back with the failure on the field that caused it and the request stays open. A request someone else already answered — or whose run has ended — shows the recorded outcome instead of a form.
- Each fan-out lane carries its own request, named by lane and answerable independently. The waits rail counts pending requests alongside timers and events.

```yaml
# a review block on an action node
review:
  when: inputs.environment == "production"
  prompt: "Review the production release"
  decisions: [approve, edit, reject, respond]
  responders: { agents: deny }
  on_reject: { route: repair_release }
```

```bash
compozy loop respond --run-id <run-id> --node publish --decision approve
```

##### Loops take one path and tell you why

A Loop graph can now pick exactly one forward path with a `route` control node, and a gate verdict can route the same way, instead of forcing authors to encode every choice as nested branches. Each decision is recorded durably, so an operator or an agent reads why a run went the way it did rather than inferring it. (#427)

- A `route` node checks its CEL conditions in declaration order and takes the first match, falling back to a mandatory `default`. Every destination must be a unique direct forward edge.
- A broken condition fails closed with `predicate_evaluation_failed`; it never falls through to the default.
- Gate verdicts (`pass`, `fail`, `error`, `timeout`, `invalid_output`) route to `continue`, `revise`, `next_generation`, `escalate`, `halt`, or an in-body forward target written as `{ route: node_id }`. `approval` accepts only `escalate` or `halt`, so an object route cannot slip past a pending approval.
- Run status carries `generations[].route_causes` — the route node or gate, the selected forward node, the lane index, the cause, and the time. It is read from the durable `route_taken` event, so HTTP, CLI, native-tool status, and SSE replay agree.

Migration notes: the `branch` gate action is removed and is now rejected at authoring time.

```yaml
- id: classify
  class: control
  kind: route
  routes:
    - { when: nodes.score.output.value >= 0.8, to: publish }
    - { when: nodes.score.output.value >= 0.5, to: revise }
  default: reject
```

##### Loops UI and empty catalogs match their design contract

Every Loops surface adopts the approved visual contract's locked review decisions, collapse and section grammar, icon budget, and truthfulness rules, rendering only daemon-backed data and adding no helper copy. Jobs, Triggers, and Tasks share one zero-inventory empty state with the same composition, density, and icon grammar. (#406, #409)

- Automation suggestions and task templates are empty-state affordances again: they render only in the unfiltered zero-inventory state instead of sitting above a populated Jobs catalog.
- The three catalogs compose the same components and differ only in icon, title, support line, action, and panel content.

##### Manage follow-ups without losing them when a turn is interrupted

Queued follow-ups survive interruption of the active turn, including agent- and Goal-owned entries. Edit, remove, steer, or explicitly clear the queue from the session controls. Clearing writes durable actor-attributed records and is also available through `compozy session input clear` and the corresponding HTTP/UDS and native-tool surfaces.

Send identities make retries idempotent: retrying the same message returns its recorded outcome, while reusing the identity with different content is rejected. When an acknowledgment is lost, the client shows Not confirmed and retries the original identity. Daemon-generated follow-ups now use the same durable queue.

PR: [#557](https://github.com/compozy/compozy/pull/557).

##### One Automations window for schedules, events, and links

The Web UI's separate Jobs and Triggers windows are now one **Automations** window. Every automation reads as one sentence — how it starts, optional conditions, what it does — with its last-run result and an On/Off switch on the row, so a failed run is visible without opening anything. One detail page and one "New automation" dialog serve schedules, events, and links; the start you pick decides whether CompozyOS stores a job or a trigger.

- `last_run` (`id`, `status`, `started_at`, `ended_at`, `skip_reason`) is on every job and trigger from `compozy automation jobs|triggers`, `GET /api/automation/{jobs,triggers}` (HTTP and UDS), and `compozy__automation_{jobs,triggers}_{list,get}`. The CLI tables gain a **Last Run** column; `-o toon` adds `last_run_status` and `last_run_started_at`.
- The list commands, routes, and tools accept `target=agent|loop|task` (`--target` on the CLI).
- The dock has one Automations launcher; the command palette gains "New scheduled automation" and "New automation on an event"; Loop pages replace "Add trigger" and "Add schedule" with **Automate ▾**; Settings → Automation uses plainer labels and writes the same `config.toml` keys.
- CLI verbs, HTTP/UDS routes, tool ids, and `[[automation.jobs]]` / `[[automation.triggers]]` are unchanged.

```bash
compozy automation jobs --workspace checkout-api -o json | jq '.jobs[] | {name, last_run}'
compozy automation triggers --workspace checkout-api --target loop
```

Migration notes:

- Saved desktops migrate permanently (window-manager snapshot v5): every Jobs or Triggers window, tab, and recently closed entry reopens as an Automations window on the matching `/automations/…` path, in the same place. No window is closed.
- Exported layout documents and `window_layout` resources at version 4 keep loading: the daemon upgrades them to version 5 and rewrites their Jobs and Triggers windows the same way. Snapshots and layout documents are version 5 from now on.
- Command palette pins, recents, and usage for the Jobs and Triggers commands merge into "Open Automations" and the Automations view; usage counts add up and no pin is dropped.
- Old web links `/jobs`, `/jobs/<id>`, `/triggers`, and `/triggers/<id>` redirect to `/automations`, `/automations/jobs/<id>`, and `/automations/triggers/<id>`, carrying their filters. The redirects are removed in v0.5.0.
- The app ids `jobs` and `triggers` (`compozy window open --app`, window commands, `window_layout` resources) and the palette ids `app.open.jobs`, `app.open.triggers`, `palette.view.jobs`, and `palette.view.triggers` are accepted as `automations` with a deprecation warning (CLI stderr; WARN logs `windowmanager.app_id_deprecated` and `cmdpalette.command_id_deprecated`). They are removed in v0.5.0 and then fail like any unknown id. Use `automations`, `app.open.automations`, and `palette.view.automations`.
- Site docs: the Automation section is now **Automations**, with two tutorials. `/docs/automation/jobs` and `/docs/automation/triggers` moved to `/docs/automation/schedules` and `/docs/automation/events` and redirect permanently.

##### Pin, rename, and bind any command

The palette learns your workspace. Pins float the commands you always want first, ranking signals push the ones you actually use, aliases give a command your own vocabulary, and any command can take a chord — including a system-wide one on the desktop app. (#441)

- Pins and recents are workspace-scoped and shared across every attached client, so a pin made in the desktop shell shows up in the browser tab. `personalization = false` turns ranking and recents off as one desired state.
- An alias is 1–32 characters with no whitespace, unique in the workspace, and searchable alongside the command's title.
- Bindings, aliases, and pins are validated against the complete effective keymap. A conflict names the command that currently owns the chord or alias and stores nothing; `--overwrite` transfers it as one atomic change.
- The desktop shell registers global hotkeys — `meta+shift+Space` summons CompozyOS with the palette open by default — and reports per-machine truth for each one: **active**, **captured** by another app, **permission required** (with a shortcut into macOS Accessibility settings), or **unsupported**. A browser tab shows the section disabled with the reason _requires desktop shell_ rather than pretending.
- Settings → Palette exposes the agent fallback and personalization; Settings → Layouts → Shortcuts owns the keymap, aliases, and the global section.

```bash
compozy cmd-palette pin palette.view.sessions --workspace acme
compozy cmd-palette alias set session.new new --workspace acme
compozy cmd-palette bind palette.view.tasks meta+shift+KeyY --workspace acme
compozy cmd-palette bind palette.summon.global meta+shift+Space --global
compozy cmd-palette personalization show --workspace acme -o json
```

```toml
[cmd_palette]
personalization = true

[cmd_palette.aliases]
"session.new" = "new"

[window_manager.global_shortcuts]
"palette.summon.global" = "meta+shift+Space"
```

##### Reconnect and read long sessions with a truthful live view

Session streams recover from their last delivered position, including an empty catch-up acknowledgment when already current. Brief interruptions stay quiet; repeated failures show Reconnecting, then Disconnected with Try again. Sending while disconnected keeps the draft. Compaction and retention recovery preserve a consistent active turn and replace expired history windows explicitly.

Completed tool work and settled turns fold into readable summaries, interrupted work stays open, and Thinking is explicit. Reading older history or expanding work no longer competes with live scrolling. Large payloads have Show all and Download controls; stop and steering provenance remain visible on the relevant messages.

Bounded agent event ingestion and durable-history recovery prevent a slow watcher from wedging the producer or silently losing accepted output. Streaming redaction was optimized while preserving its output.

PR: [#557](https://github.com/compozy/compozy/pull/557).

##### Remote gateway: reach your daemon from anywhere

A fresh install is still reachable only from the machine it runs on — and now that is a choice
instead of a limitation. The remote gateway adds three independent, off-by-default switches: a
private overlay that serves the full product to devices you pair over your own Tailscale network, a
public delivery ingress that accepts only signed webhook and bridge callbacks, and consent-gated
public operator access for devices that cannot join the overlay. (#331)

- The daemon never binds a public address. Gateway tier listeners stay on loopback and a
  connectivity provider publishes a verified route to them: an address is advertised only after the
  daemon fetches a one-time challenge through it and gets its own nonce back.
- Reaching an address is never authentication. Devices pair with single-use, five-minute artifacts
  written to private `0600` files, credentials are stored only as hashes, and
  `compozy device revoke` cancels live streams before it returns.
- `compozy gateway status|audit`, `compozy pair`, `compozy device`, and `compozy connect` (HTTPS
  profiles plus zero-exposure SSH) operate everything, with the same state in **Settings → Gateway**
  and the `compozy__gateway` native tool.
- Public delivery verifies CompozyOS's timestamped HMAC contract on every request, with replay
  protection and per-source rate limits. There is no store-and-forward while the daemon is offline —
  senders own retries.

Setup guides live in the new Gateway docs section: https://compozy.com/docs/gateway.

##### Reversible session archiving and list actions

A stopped session can now be archived so it leaves the default catalog without deleting anything. History, events, ledger, and the saved runtime choice stay readable, and unarchiving puts the session back exactly as it was — still stopped, so a normal prompt restarts it. Both session lists gained a row menu with state-aware Stop, Archive, Unarchive, and Delete, a delete confirmation, and a separate section for archived sessions. (#309)

- `compozy session archive <id>` and `compozy session unarchive <id>`, plus `compozy session list --archived` for archived only and `--include-archived` for both. Agents get `compozy__session_archive` and `compozy__session_unarchive`, and extensions get `sessions/archive` and `sessions/unarchive` under `session.write`.
- The catalog contract takes `archive=exclude|only|include` and defaults to `exclude`, with exact filtered totals and cursor fingerprints. Archived sessions are excluded from normal metrics.
- Archiving is stopped-only and idempotent. An archived session stays readable, but prompt, attach, and resume are refused until you unarchive it. Hard delete is unchanged, and archive stays catalog metadata rather than a lifecycle state.
- Bridge providers now wait for HTTP route readiness before serving, which closes a startup race across the bundled Discord, Google Chat, GitHub, Linear, Slack, Teams, Telegram, and WhatsApp runtimes.

Migration notes: existing sessions are unarchived, so nothing changes until you archive something.

##### Rewind a session to an earlier checkpoint

You can now rewind an idle session back to one of your earlier messages instead of starting over. The selected message and everything after it leave the active transcript, the message text comes back as a composer draft, and the session continues under the same session ID with a fresh agent context rebuilt only from the part you kept. Rewind touches the conversation only — it does not undo file edits, tool effects, network activity, saved memory, or anything the provider already did outside CompozyOS — and the discarded events stay archived for audit. (#310)

- `compozy session rewind <session-id>` picks the cut point with `--message-id` and reads the current transcript fences for you; scripts retrying a known request pass `--expected-generation`, `--expected-epoch`, and `--expected-max-sequence` together with the original `--idempotency-key`. Agents get `compozy__session_rewind`.
- Retrying the same rewind with the same idempotency key returns the original result, and the response carries the `draft_text` that goes back into the composer.
- A rewind is refused with a clear conflict — and without cutting the transcript — when the fence is stale, the session is busy, input is queued, an approval is pending, or the session is daemon-managed. It is serialized against clear, delete, repair, resume, and other prompt-producing operations.
- In the web UI, the action appears on your own durable messages, requires an empty composer, confirms the side-effect boundary before it runs, and restores the draft afterward.
- Reads take an `archive` selector: `compozy session events` and `compozy session history` accept `--archive active|archived|all`, and the same selector exists on the HTTP and UDS reads.

Migration notes: `session events` and `session history` now default to `archive=active`. They previously returned archived rows alongside active ones — pass `--archive all` to keep the old behavior.

##### Runtime speed is part of the runtime

`speed` joins provider, model, and reasoning as a first-class part of a Loop runtime selection, and reports the same value everywhere it is observed. (#438)

- Speed is accepted on Loop runtime inputs, per-node runtimes, Loop defaults, and `config.toml` Loop runtime defaults, and appears in resolved provenance across CLI, HTTP, UDS, native tools, SSE, and web inspection.
- The web run form reuses the existing runtime selector's Fast control rather than introducing a parallel concept, and the run inspector shows resolved provenance read-only.
- CompozyOS reports whether speed was applied or is unsupported by the chosen provider instead of inventing support it cannot deliver.

Migration notes: the session creation profile moves to v3 as a hard cut, with no v2 branch.

```yaml
runtimes:
  worker: { provider: codex, model: gpt-5.4, reasoning: high, speed: fast }
  judge: { provider: claude, model: opus, speed: normal }
```

```bash
# the compact CLI form; "-" leaves a field unset, so speed-only intent is -/-:speed=fast
compozy loop run --name release --input worker_runtime=codex/gpt-5.4@high:speed=fast
```

##### Search the full conversation and jump between your messages

Find matches in older, unloaded conversation history and jump directly to the containing message or tool result, opening the necessary folds. Search covers text, tool names, filenames, errors, inputs, and outputs. An operator-message outline and a compact message trail make long sessions easier to navigate without losing your place as output streams.

The same reads are available through `compozy session search`, `compozy session outline`, HTTP/UDS, and the corresponding native tools. Search results carry location hints so clients can open the exact matching work row.

PR: [#557](https://github.com/compozy/compozy/pull/557).

##### Session attachments: paste, drop, or pick

The session composer accepts images (PNG, JPEG, WebP) and files (PDF, Markdown, plain text) by paste, drag-and-drop, or file picker. Attachments persist before the prompt is accepted, ride the prompt as provider-neutral references, and reach multimodal agents as protocol-conformant ACP content blocks gated by the capabilities that agent negotiated at initialization. Saving a screenshot to disk and describing its path is no longer the workaround. (#412)

- The daemon keeps the agent's prompt capabilities from the initialize handshake instead of discarding them, so unsupported content is refused in place rather than sent to an agent that never advertised it.
- Attachments render durably in the transcript across reload, live streaming, recap, and archive, and they are deleted with their session.
- The capability gate lives inside the composer's attachment strip. Steering a running prompt stays text-only.

##### Session-aware slash commands

Slash commands in the composer are now backed by a single daemon-owned catalog scoped to the exact session, and they work anywhere in a prompt rather than only at the start. Built-in and ACP control commands stay standalone, while a skill command can be dropped inline, repeated, and mixed with the text you already typed; the matched skill's full instructions are injected into that same turn. The same catalog is readable from the CLI, HTTP, UDS, and a native tool, so agents can discover what a session can actually run. (#311)

- `compozy session commands <session-id>` lists the catalog, and agents read it with `compozy__command_list` in the `compozy__catalog` toolset. `compozy__skill_view` accepts a source-qualified `command_id` from that list.
- The catalog groups Built-in, Agent, and Skills at the start of a prompt and shows only effective skills inline. A bare `/skill` resolves the effective winner across bundled, global, additional, workspace, and agent-local sources; extension skills use `/extension-id:skill` and marketplace skills use `/registry-id:skill`.
- What is effective respects global and workspace scope, agent activation and disable lists, runtime disable overlays, enabled and disabled extension resources, workspace and session ownership, and live resource revisions. A `session_commands_changed` stream frame refreshes only the affected session.
- Injection is bounded at 24 KB per skill and 64 KB per turn, and repeating the same skill activates it once. Invocations persist through admission, queueing, replay, transcript storage, and the UI, and queued ones are revalidated against the exact source before dispatch.
- Slash activation is limited to human operator input. Agent-authored prompts and `compozy__session_prompt` keep slash-shaped text literal, and hooks can remove an admitted invocation but never add one.

##### Session messaging that holds up in long orchestrations

Messages between agent sessions now reach long-running targets, stay behind the operator, and no longer exhaust a conversation after a few exchanges. (#760)

- Operator input always runs ahead of messages from other sessions, which have their own queue cap, so agents cannot fill the operator's slots. `queue_position` is the real dispatch rank.
- An agent's `mode: "interrupt"` is delivered as steer, and an agent steer never cancels another session's turn: when the target cannot take an injection, the message waits in the queue.
- `supersede: true` replaces your own older message still queued for the same target. Consecutive queued messages and reply wakes from other sessions run as one turn (up to 8), each kept as its own message; operator input is never merged.
- When a target has been in one turn longer than `session.messaging.queue_promote_after` (2 minutes by default), waiting agent messages are injected into the live turn. A failed injection falls back to after-turn delivery; nothing is dropped and nothing is interrupted.
- Hops count forwarding only: answering the session that started your turn, or replying with `in_reply_to`, keeps the hop, so a back-and-forth stays at hop 1. The flood guard is now a per sender→target rate budget; a send past it returns `message_rate_limited` (HTTP 429) with the limit and retry delay.
- `in_reply_to` links an answer to the original message. It never releases the sender's reply watch, so the completion wake still arrives.
- Reply watches now expire after 24 hours by default with a **No reply** outcome, so a forgotten watch no longer keeps its sender awake. Set `reply_watch_ttl = "0s"` to keep the previous never-expire behavior.
- `compozy session prompt` gains `--from-session auto|<id>`, `--in-reply-to`, and `--supersede`. Origin stamping is opt-in: without `--from-session`, a prompt stays operator input and a hint is printed on stderr. `--in-reply-to` and `--supersede` require a sending session.
- The operator can Steer (promote) an agent-authored queue row; editing it is still refused.
- The Web UI shows an **In reply** chip, groups consecutive messages from one sender, and says why a session needs attention.
- New `[session.messaging]` keys: `rate_limit_messages` (default 30, `-1` disables), `rate_limit_window` (default `10m`), `reply_watch_ttl` (default `24h`), and `queue_promote_after` (default `2m`, `0s` disables).

Migration notes: migration 00138 is applied automatically on daemon start and preserves all queued inputs and reply watches.

##### Spawned workers get their own worktree, the parent's grant, and a first prompt

`compozy spawn`, `compozy__session_spawn`, and `POST /api/agent/spawn` can now:

- bind the child to a worktree with `--worktree <ref>` or `--new-worktree[=name] --base --branch`.
  The checkout becomes the child's working directory and provider sandbox root.
- keep the parent's permission grant with `--inherit-permissions`, and select parent-granted tools
  by toolset with `--toolset`. Neither widens the parent.
- send the first prompt with `--prompt`. The parent's reply wake then carries the child's final
  answer.
- target another registered workspace with `--workspace` together with a worktree. The daemon
  authorizes the workspace before it resolves or creates the worktree there.

In a session, `compozy__workspace_list` now also lists the other workspaces the session's
permission mode lets it address. A refused spawn now names the field, value, and rule that
refused it, and a worktree created for it is removed again. An exhausted `max_children` budget
fails with `spawn_budget_exhausted` and the live count instead of a generic conflict; subagents no
longer count against it. The native session tools' output schemas now match the session runtime they
return, so `compozy__session_create` no longer reports a schema mismatch for a session it created.

##### Steer a working session and see when Stop has actually finished

Follow-ups now default to steering. Runtimes that advertise live steering receive the guidance inside the active turn; other runtimes report an explicit interrupt-and-replace fallback. The composer shows what happened, restores refused drafts, and Settings lets you choose queueing instead. CLI and native-tool responses expose the send outcome and steering capability.

Stop uses cooperative cancellation, forced stop, and process-group termination with process identity checks. The UI stays at Stopping until the runtime can verify the outcome; an unverifiable stop remains visible with attention. Canceling a turn keeps the session promptable, including when escalation needs to replace its process. Restart reconciliation identifies crashed agents and stale decisions instead of leaving phantom activity.

PR: [#555](https://github.com/compozy/compozy/pull/555).

##### Terminals stay with the workspace and welcome people and agents

Open real terminals inside CompozyOS, watch an agent's deliberate command run live, and reconnect after closing a window or reloading the app while the daemon keeps the process running. Visible agent terminals appear without taking focus. The same terminals are available through the Web and Desktop apps, CLI, HTTP/UDS, and native tools.

Authorized people and agents in the same workspace and profile can type, resize, answer input, signal, and close concurrently. Each submitted write stays whole and actor-attributed; there is no control handoff. Explicit read-only attachments remain available. Agent execution uses the approval policy, and hidden input is redacted from retained terminal surfaces.

A command journal records who ran what, approval, outcome, and boundary-detection confidence. Recording is opt-in with retention limits. Local macOS, Linux, and Windows support interactive terminals; remote sandboxes support command execution and journaling without interactive attachment.

PRs: [#490](https://github.com/compozy/compozy/pull/490), [#552](https://github.com/compozy/compozy/pull/552).

##### The command palette runs CompozyOS

⌘K (or ⌘⇧P) opens a palette the daemon owns. Every command — shell actions, window and desktop moves, domain views, settings, and extension contributions — is registered once in the runtime and projected to every surface, so the web app, the desktop shell, the CLI, HTTP, UDS, and native tools read the same catalog with the same availability truth. (#441)

- A row is available or it is not, and the daemon says why. A command that needs an attached shell reports `requires an attached shell` in the row itself instead of failing after you press Enter.
- Commands that need input collect it inline as typed arguments — `text`, `password`, `dropdown`, `checkbox` — before anything runs. A destructive command carries its own confirmation title and confirm verb.
- Execution is single-flight per command: a second invocation while one is still running returns `already_running` until the first reaches a terminal result, so a double Enter cannot run something twice.
- A destructive command goes through the existing tool-approval path and returns `approval_pending` with a stable approval ID. `compozy approvals show|cancel <id>` follows or ends it; approve runs exactly once, deny or cancel ends it with no effect.
- A command that acts on a shell targets one attached client. With a single attachment it auto-selects; with several it asks for an explicit client and lists every attachment ID instead of guessing.
- ⌘K on a selected row opens a filterable action panel anchored to that row: the runnable action plus Pin, Set alias, and Set shortcut. Unavailable rows expose only those meta-actions and the daemon's reason.
- The catalog is live. Installing an extension, changing a binding, or pinning from another window updates open palettes without a reload.

```bash
compozy cmd-palette list --available=false -o json   # every command with the daemon's own reason
compozy cmd-palette inspect session.new -o json      # action, arguments, execution policy, risk
compozy cmd-palette clients -o json                  # the targeting source of truth
```

##### The interface speaks plain words at a legible size

> Historical note for #440: Bridges and managed Sandbox were subsequently removed, including
> the Connections and Permissions dock entries and `compozy bridge list` example below. These
> are no longer current commands or UI labels. See the
> [migration guide](https://compozy.com/docs/migration#networks-bridges-and-sandbox-removal).

Every end-user surface moved one step up the legibility ramp and one step toward ordinary language. Body text goes from 13.5px to 15px, item titles from 15 to 16, buttons and rows get real height, the radius ladder rebases on 8, and the canvas warms up — so the interface stops asking for a magnifying glass. (#440)

- Home's first run tells the truth. Instead of seven zones filled with zeros, a fresh install shows one heading and the three starts that actually exist. A machine with an agent already running is never told nothing has happened.
- Some labels now use the word people say, while the runtime keeps its canonical noun: the dock reads **Connections** (bridges) and **Permissions** (sandbox); Settings reads **Remote access** (gateway), **Notifications** (attention), **Diagnostics** (observability), and groups them under **Personal**. The old names stay searchable.
- An alias is a label and nothing more. Code, wire payloads, CLI verbs, config keys, and generated references keep the canonical name, and the canonical noun is always one step deeper in the UI.
- "Daemon" leaves the end-user surfaces for "CompozyOS" or "this machine" across gateway, sessions, onboarding, marketplace, automation, tasks, vault, loops, and settings. Sessions get a conversation glyph instead of a terminal one.
- Small caps labels become sentence case by default, with uppercase available as an explicit variant.
- Plain language never hides the machine: install, setup, and `config.toml` still run through a terminal, and this release makes no claim of a no-terminal path.

```bash
compozy bridge list      # the dock reads "Connections"
compozy gateway status   # Settings reads "Remote access"
```

##### The workspace switcher works like Command-Tab

The fullscreen workspaces overview is rebuilt as a Command-Tab style switcher over the live shell: a glass tile strip, a frosted focus plate, an identity caption, an always-visible vertical worktree menu, a full keyboard model, and a registered `⇧⌘W` shortcut. It switches workspace identity only; window arrangements stay with the Desktops overview. (#410)

Migration notes: the previous 264 px dossier grid, with its member stacks, path footers, and "Enter →" row, is deleted rather than kept behind a flag.

##### Time travel — compare, rerun, and fork a Loop run

Durable Loop history became something you can act on. `diff` reads what changed, `rerun` opens a new generation from a settled node in the same run, and `fork` starts a linked run from a historical generation without changing its source. (#427)

- `compozy loop diff --run-id <id> --generation 1 --against-generation 2` compares two generations; `--against-run` compares two runs of the same Loop and marks different pinned definitions. Large values return their byte size and SHA-256 content hash instead of an oversized inline payload.
- `compozy loop rerun --from-node verify` re-runs the selected node and its transitive dependents while unrelated settled cells carry forward; `--item` addresses one fan-out lane. The new generation has origin `operator_rerun`.
- `compozy loop fork --generation 2` pins the source run's executed definition: generation 1 is a settled `fork_seed` baseline and generation 2 executes the body with the source inputs plus any validated overrides. Lineage is two-way — the child carries `forked_from`, the source lists `forks`.
- In the web UI, **Compare…** on an Inspect generation row opens a deep-linkable comparison page whose node rows group by the same `changed / rerun / skipped / carried / verdict` vocabulary the CLI prints, and **Fork from here** pre-fills the source run's declared inputs. Two identical generations render an explicit "nothing changed" state.
- Pass `--request-id` to retry a rerun or fork after a transport failure: the same key with identical inputs returns the committed result, and a changed request under a reused key returns `timetravel_key_reuse`.
- Agents need the `loops.timetravel` capability and get `compozy__loop_diff`, `compozy__loop_rerun`, and `compozy__loop_fork`. Diff is an ordinary workspace-scoped read. An agent cannot rerun its own executing run, but it may rerun its own terminal run.

```bash
compozy loop diff  --run-id <run-id> --generation 1 --against-generation 2
compozy loop rerun --run-id <run-id> --from-node verify --reason "retry verification"
compozy loop fork  --run-id <run-id> --generation 2 --input service=payments
```

##### Trigger detail is a rule page

A trigger now reads as the rule it is, not as a job inspector with the cron stripped out: a plain-language sentence of what the trigger does, a labeled Enable switch opposite it as the only accent on the page, one When / If / Then card, a single-open Recent-runs accordion, a four-card rail, and an Inspect sheet for runtime internals. (#411)

Migration notes: the shared automation detail panel is jobs-only again, and triggers render through their own component family.

##### Unified docs and Marketplace

`compozy.com` now serves a single `/docs` experience with reworked navigation, breadcrumbs, responsive layouts, generated CLI reference pages, and API references that include Go examples. A new `/marketplace` section lists skills, extensions, MCP entries, bridge providers, and bundled capabilities with search, install commands, and detail pages. (#277)

Migration notes: two CLI verbs were renamed and their old spellings removed — `compozy mcp authorize <server>` is now `compozy mcp auth login <server>`, and `compozy memory extractor list-pending` is now `compozy memory extractor list-failures`. The `compozy network work status` alias was removed in favor of `compozy network work lookup`, and `compozy network send --body` accepts a kind-specific JSON value rather than requiring an object.

##### Window tabs in the OS shell

The OS shell now groups windows into first-class tab frames instead of assuming one window per app. Tabs carry ordered members, an active member, per-tab navigation stacks, pinning, scoped close and reopen, and bounded history. The same topology is exposed through Web, CLI, HTTP, UDS, native tools, streams, hooks, resources, layout profiles, and the bundled CompozyOS skill, so agents operate windows with the same semantics people see. (#287)

- Run multiple instances of the same app, discover their tabs from the dock and the command palette, and drag to group, reorder, or tear out a tab.
- Move, swap, and zoom by frame instead of by single window, and adjust Window Manager behavior directly from Settings.
- `compozy config set window_manager.*` applies through the canonical Settings section endpoint, so a live apply projects only that section and unrelated restart-required drift stays pending and truthful in `compozy status`.

Migration notes: persisted window layouts move to v3 as a hard cut — v2 layout compatibility paths and singleton-window assumptions were removed from the runtime, generated contracts, and layout profiles.

##### Work outside a project in User

Sessions, Loops, Goals, terminals, tasks, and automations can now run in **User**, a scope for work
that belongs to no project. Each profile has its own User scope. It runs in your home folder (set
`[user_scope] work_dir` to change it), loads your personal configuration, and never registers a
project. Pick **User** in the workspace switcher, between **All projects** and your projects, to see
only User work on its own desktop.

- CLI: `compozy session new --user`, and `--workspace @user` on every command that takes
  `--workspace`. HTTP/UDS: `POST /api/sessions` with `{"scope":"user"}`, `@user` in workspace paths and
  selectors (`/api/workspaces/@user/...`, `workspace_id=@user`). Native tools accept
  `"workspace": "@user"`. Session payloads add `scope` and `effective_workspace_access`.
- The new AGENT.md field `workspace_access: unrestricted` lets one agent read and act on every project,
  User, and every profile, including All projects aggregates. Only the operator can set it; agents
  that try get `workspace_access_operator_only`, and marketplace or extension agents cannot ship it.
  Sessions started by other agents never get more than their creator. Tool approvals still follow
  `permissions`. Every allowed decision is logged as `workspace.access_granted` with source
  `agent_grant`, and granted sessions show an **Unrestricted** badge. This deliberately reintroduces a
  grant for this one field, superseding the earlier "no grant vocabulary" rule for cross-workspace
  access.
- New errors: `session_create_scope_conflict`, `user_scope_unsupported`,
  `user_scope_worktree_unsupported`, `user_scope_work_dir_invalid`, `workspace_name_reserved`,
  `workspace_access_operator_only`. Registering `COMPOZY_HOME` now fails like the home folder
  (`workspace_home_forbidden`). User work has no worktrees.

Migration notes: the first start moves the hidden `COMPOZY_HOME` project (and any leftover
home-folder registration) into the User scope of each profile that owns its work. Tasks, automations,
Loop judges, and managed Goals that ran there now run in User; automations that target a project Loop
keep running in that project. Session identities and creation stamps are unchanged. Terminal history
and retained recordings are copied per profile and verified before the old journal folder is renamed
with `.migrated`; keep those folders for recovery. Layouts are copied when no User layout exists yet.
The hidden project is removed only after every store finishes and no row still references it; an
interrupted upgrade resumes on the next start. A hidden project with worktrees, or targeted by a
Loop automation, stays an ordinary project, addressable by its ID or name, and the log says so.
Nothing is deleted: colliding rows and project-only data (coordination, extension bindings and dev
links, model discovery contexts) are kept in `user_scope_migration_archive` with their original JSON;
`user_scope_migrations` records progress. Projects named `user`, `global`, or starting with `@` are
renamed (leading `@` stripped, `-project` appended when needed); the old name keeps working with a
deprecation warning through v0.4.0 and is removed in v0.5.0. `@user` always means User; on window
surfaces `global` always means the All projects desktop. Daemons older than v0.3.0 reject `AGENT.md`
files that contain `workspace_access`, so upgrade every daemon that reads them before adding it.
Records saved before this release carry no grant ceiling; save them again as the operator to let a
granted agent's tasks, automations, or Loop runs keep the grant.

#### Fixes

##### A burst of tool updates no longer drops the provider

An ACP provider can emit hundreds of state-equivalent updates for a single tool call. Those duplicates filled the active prompt's bounded event channel, stalled delivery, and disconnected an otherwise healthy provider. CompozyOS now keeps one canonical projection per tool call for the duration of the prompt. (#442, fixes #439)

- Only redundant nonterminal updates are suppressed. A new title, name, kind, input, or prechecked state still comes through, and terminal results and prompt completion keep their order.
- The projection is prompt-scoped and keyed by the current `tool_call_id`; it is discarded when the prompt ends and never enters a session, workspace, or global store.
- Public event shapes are unchanged — nothing about the session transcript contract moved.
- Verified against 1,100 identical in-progress updates followed by a terminal one: both the original prompt and a follow-up completed with a single call/result pair and no disconnect.

##### A crashed agent no longer looks like a finished one

When an agent process disconnected mid-answer, the stream simply ended — and everything downstream read that silence as success. A CLI consumer reached end of file and exited zero, `compozy__session_prompt` returned a result, and the only evidence left behind was stderr with no exit code. Streams are now fail-closed: success requires an explicit completion event, and disconnect, terminal error, and process exit stay three distinct outcomes. (#315, #319)

- Chunks already received stay persisted and visible. CompozyOS never synthesizes a completion for them.
- A stream that ends after partial output without a completion event fails the CLI with a clear non-zero exit, and terminal error frames are forwarded before the error is returned so machine-readable diagnostics survive.
- `compozy__session_prompt` classifies a subprocess exit as `tool_backend_failed` with `backend_dead` instead of reporting success; the partial events remain readable in the session transcript.
- Crash evidence now carries the subprocess exit code and, where the operating system exposes it, the terminating signal.
- Fatal cleanup gives the process a bounded grace period to exit on its own before being stopped, so the real exit result is no longer lost to a race with forced teardown.
- CompozyOS does not replay a prompt automatically, because a prompt may already have caused external side effects. Sending the next prompt restarts the agent process and continues the same session and transcript.

Migration notes: crash bundles move to `compozy.session_crash_bundle.v2` with structured `exit_code` and `signal`, with no v1 branch. Any consumer that treated a closed stream as success will now correctly see a failure unless a completion event was sent.

##### A finished Loop leaves nothing running

A completed or failed Loop run could leave live descendant work behind — including a next-generation source task sitting in `ready` with no task run attached. The terminal transaction now drains every open descendant, covering ready-only tasks and `needs_attention` runs, on both normal terminal settlement and coordinator execution failure. (#438)

- The public reproduction ends with zero open tasks: the run reports failed, its next-generation task is canceled, and no descendant survives.

##### A guarded history reference no longer crashes generation 1

A Loop that referenced `previous.*` defensively still failed on its first generation, because the history namespace did not exist yet when templates were evaluated. The complete shape of `previous.*` and the generation history namespaces is now defined before evaluation, so documented guarded references validate and generation 1 runs. (#438)

- History construction is topology-aware, so a node sees the namespaces its position actually implies.
- Template and materialization failures stay inside the node lifecycle instead of escalating into an opaque coordinator failure.
- Canonical compiler, linter, namespace, coordinator, and control-flow suites cover the behavior.

```gotemplate
{{ if .previous.generation }}
The prior quality gate returned {{ .previous.verdicts.quality.outcome }}.
Blocking issues: {{ .previous.verdicts.quality.blocking_issues }}
{{ end }}
```

##### Autonomous extraction stays out of curated memory

The autonomous memory extractor could write operational chatter into curated memory, and a generated slug collision could overwrite an unrelated entry. The deterministic scanner now rejects Memory v2 operational identifiers — `memory_propose`, native `compozy__memory_*` tool names, controller event names, and scanner rule IDs — and extractor, provider, and dreaming candidates no longer update an existing memory solely because their generated slug collides. Explicit filename-collision updates from direct CLI or user writes keep working. (#396)

##### Carry the selected Profile through Loop compilation and worker sessions

Profile-scoped Agents, Skills, Loops, and Session references now resolve consistently through validation, persisted responses, and execution. Orchestrated implementers and nested daemon-issued Session commands retain the validated caller Profile while preserving workspace and identity checks.

Lifecycle extension tools are authorable only in the workspace and Profile where they are enabled. Compilation sees the same tool schema and placement as execution, with normal validation and permission policy still enforced.

Loop-managed sessions also inherit configured ACP options and speed, with explicit runtime options taking precedence. This prevents session creation-profile mismatches before the provider starts.

PRs: [#527](https://github.com/compozy/compozy/pull/527), [#531](https://github.com/compozy/compozy/pull/531), [#542](https://github.com/compozy/compozy/pull/542).

##### Updated runtime dependencies and preserved profile icons

Upgrade Go runtime dependencies and the web/desktop toolchain, including the native TypeScript
checker, Bubble Tea installation wizard and CEL expression engine. Source builds require
Go 1.27.1. Existing profile icons retain their appearance when Lucide renames their symbols.
Restored desktop window frames appear before layout-heavy contents finish mounting.

Migration notes: profile reads and writes translate `album`, `book-marked`, `building-2`,
`flip-horizontal-2`, `flip-vertical-2` and `trash-2` to their canonical Lucide names without
discarding profile state. The boundary decoder is scheduled for removal in v0.5.0 after the
persisted names have been migrated. No operator action is required for this release.

##### Dry-run proves the run you are about to submit

A Loop could validate, dry-run cleanly, and then fail at submission with `executed definition template manifest changed`. The compiler folded default values into the definition it stored, but compiled templates from the definition _before_ those defaults — so a persisted run carried more template keys than its own snapshot, and hydration rightly refused it. Compilation now uses one canonical definition throughout, and dry-run exercises the exact snapshot boundary a real submission uses. (#313, #317)

- Defaults are folded once at the start of compilation and used for linting, contracts, nodes, watch events, graph metadata, and child Loops alike — so omitted child `mode` values no longer appear out of nowhere during hydration.
- A snapshot must load through the production loader before its bytes or digest are returned; one that cannot round-trip can no longer reach storage.
- `compozy loop run --dry-run` and `compozy__loop_run` with `dry: true` run that same check, so a preview can no longer approve a definition that submission would reject.
- A mismatch now names the manifest kind, the exact key, and its source instead of reporting a generic failure.

Migration notes: no storage, API, CLI, or configuration contract changed. Integrity checks were not relaxed — inconsistent definitions are still rejected, just earlier and with a readable reason.

##### Restart a stopped session and keep its runtime

A stopped session used to be a dead end: the UI went read-only and the only way forward was creating a new one. Sending a normal prompt to a stopped session now restarts its agent process, reloads the retained provider history, and continues under the same session ID and transcript. The provider, model, reasoning effort, and speed you picked are stored on the session itself, so they survive a stop and a daemon restart instead of silently reverting to the default. (#307)

- The lifecycle gained a `starting` state, and a normal prompt is the only operation that moves a stopped session back toward execution. `session resume` stays attach-only, and queue, steer, interrupt, and attach do not restart a session.
- `compozy session runtime set <id>` takes `--provider`, `--model`, `--reasoning-effort`, and `--speed`, and `compozy session runtime clear <id>` drops the choice. Both fence on `--expected-revision` and report a conflict on a stale one. Agents get `compozy__session_runtime_set` and `compozy__session_runtime_clear`; extensions get `sessions/runtime/set` and `sessions/runtime/clear` under `session.write`.
- Session reads expose `runtime.selected`, `runtime.effective`, and `runtime.selection_revision`. A prompt resolves its runtime from an explicit snapshot first, then the stored selection, then the current effective values, and an already-queued prompt keeps the snapshot it was accepted with.
- The composer stays enabled for a stopped session, and closing a session window during a live turn no longer breaks the transcript view.

Migration notes: the `Use as Goal` action on settled assistant messages is removed. `/goal` is the single entry point for Goals.

##### Durable inputs for busy sessions

Queue, Steer, and Interrupt are now daemon-owned durable operations instead of client-side intent that could quietly disappear. An input is persisted before it is acknowledged, survives a refresh and a daemon restart, dispatches exactly once in FIFO order, and can be listed, edited, canceled, or promoted to steering by its entry ID from the CLI, HTTP, UDS, native tools, or the extension host. Disruptive changes are fenced against the turn you meant to change, so a stale client cannot interrupt a newer turn. (#304)

- `compozy session prompt` accepts `--queue`, `--interrupt`, and `--steer`; `compozy session input list|edit|steer|cancel` manages pending input by its persisted ID.
- The queue is readable and mutable over HTTP and UDS at `/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue`, including per-entry replace, steer, and cancel.
- Agents get `compozy__session_inputs_list`, `compozy__session_input_replace`, `compozy__session_input_cancel`, and `compozy__session_input_promote`.
- The composer clears only after the daemon acknowledges, a failure keeps your draft, and a refresh reconstructs pending input from the daemon. Queued, steered, interrupted, canceled, accepted, and dropped markers no longer render as warnings, and an expected ACP cancellation no longer appears in the transcript as a provider failure.

Migration notes: the dedicated interrupt endpoint is removed — interrupt is now a prompt mode plus a fenced queue operation. The legacy ACP steer handler and the runtime steer source are removed, and the web client no longer mirrors the queue in local state.

##### Durable session messaging

Session prompts no longer duplicate, reorder, or disappear when an optimistic Web message settles, when a client reconnects, or after a cold reload. Every externally authored prompt now carries two durable identities — `message_id` for the rendered message and `idempotency_key` for the command execution — and both survive Web rendering, HTTP/UDS/CLI/native-tool ingress, queueing or steering, ACP dispatch, transcript projection, replay, and reload. (#288)

- Retrying the same prompt across supported transports is at-most-once when the original identities are reused: an exact retry returns the original result with `replayed: true` without re-running hooks or the provider.
- Divergent reuse of an identity returns a typed conflict, and uncertain post-dispatch recovery is reported as indeterminate instead of silently resending.
- Goal retries preserve the original result and the original HTTP status.
- Provider-originated ACP `user_message_chunk` echoes no longer appear as a second authored message, while locally authored steer events are preserved.
- The CLI, the Extension Host, and `compozy__session_prompt` expose the retry identities.

Migration notes: external prompt and steer inputs now require both `message_id` and `idempotency_key`, and Goal prompt responses use the standard wrapped prompt-result envelope.

##### Fan-out filters actually filter

A `filter` on a fan-out node was accepted at authoring time but never applied, so batching and `max_fan_out` still saw the whole candidate list. Each filter is now evaluated against the raw candidate before batching and branch limits. (#438)

- The candidate `item`, its original `index`, the fan-out alias, and outer fan-out aliases are all available during compilation and evaluation.
- Original order and candidate indexes survive filtering.
- Zero matches is a valid zero-branch materialization, not an error.
- A predicate failure routes through the existing `on_eval_error` policy instead of being silently ignored.

```yaml
- id: inspect_files
  class: control
  kind: fan-out
  collection: "{{ .nodes.changed.output.files }}"
  filter: "item.endsWith('.go')" # now decides what gets batched
  batch_size: 1
  max_fan_out: 8
```

##### Four runtime regressions around prompts, permissions, and settlement

A cluster of failures where the runtime reported the wrong thing about its own state. (#447)

- **Prompts stop replaying history** (fixes #399). Submitting a message sent the entire persisted chat transcript to the session prompt endpoint. Only the newest user message goes now, with its original message ID and retry idempotency preserved.
- **Permissions follow the live agent** (fixes #415). The observer carried a duplicate permission-mode resolver instead of the resource-backed agent catalog the daemon uses. Live snapshots are built from effective permissions and cached by runtime identity and revision, so a revision change can no longer leave stale permissions in place; a stopped session's fallback snapshot stays deliberately shallow.
- **A committed result survives a failed publish** (fixes #435). A pre-commit lease failure and a post-commit publication failure looked identical, so an already-settled run could be failed and settled a second time. A claimed run fails only when completion returned no committed run.
- **A crashed process is reported as crashed** (fixes #436). A non-zero exit code or a signal is now classified as a process failure and maps to the process-exited stop cause. A clean exit with code `0` after a transport failure stays on the transport path and keeps `error`, so `agent_crashed` means the subprocess actually died.

##### Idle sessions no longer warn or stop

A session whose agent had finished and was simply waiting for you used to show a large yellow "This session stops in …" notice after 30 minutes and then turn into a stopped session. Quiet supervision is now a watchdog for turns that hang, the way other agent harnesses handle it: a session waiting for you is never warned about or stopped. (fixes #782)

- `session.supervision.quiet_after` and `stop_grace` now only count silence while a turn is in flight and waiting on the agent. A turn waiting on your answer to a permission or clarify request does not count. A hung turn still warns and then stops with the `inactivity` cause, so task recovery, Loop recovery and reply wakes behave as before.
- New `session.supervision.idle_release_after` (default `30m`, `0` disables) frees the agent process of a session that has been idle that long, but only when the agent supports ACP `session/load`. The session stays active and idle in every list, and your next message reloads the same conversation. If the agent can no longer load it, CompozyOS starts a fresh agent session and replays the recent transcript.
- A released runtime records no stop and fires no `session.post_stop` hook. The process-level `agent.stopped` hook still fires, as it does when a runtime is replaced.
- The quiet-warning notice and its "Stop now" button are gone. A turn that has gone quiet now shows "quiet for 12m" on the working status line, and Stop stays where it was.

##### Keep skipped Loop branches and unresolved review findings honest

Exclusive routing no longer executes a dominated branch later in the same planning pass. Skipped downstream and fan-out steps settle as Not taken instead of appearing permanently pending after the run ends; work that ran in earlier rounds keeps its history.

Review-and-fix findings that are valid but blocked or unresolved remain pending and retain their status. Invalid findings remain invalid. Finalization no longer counts those findings as resolved simply because the review round finished.

PRs: [#529](https://github.com/compozy/compozy/pull/529), [#543](https://github.com/compozy/compozy/pull/543), [#544](https://github.com/compozy/compozy/pull/544).

##### Keep terminal output and session activity visible through lifecycle races

A short-lived terminal that exits while the browser is attaching now keeps its exited state when an older catalog response arrives late. The exit bar and retained output remain discoverable. Terminal selection controls no longer resize the process and clear the selection, hidden panes no longer publish invalid dimensions, and a completed CLI detach no longer causes an unintended reconnect.

Session stream closure drains the persisted stop marker. The pending-reply indicator also appears when a delayed React effect has already consumed its initial guard interval, instead of staying hidden indefinitely. Delayed Settings navigation and runtime-selector closing focus no longer override a newer operator action.

PRs: [#547](https://github.com/compozy/compozy/pull/547), [#557](https://github.com/compozy/compozy/pull/557). CI follow-ups: [862e138](https://github.com/compozy/compozy/commit/862e138113f438e532777421ae3b85343162360e), [52d2c4a](https://github.com/compozy/compozy/commit/52d2c4a63f8dbaa429ff61f31671f52bee8a518b).

##### Preserve terminal cleanup ownership when canceling a lane

Canceling a run-agent lane now records terminal session cleanup before generic cancellation
cleanup, preserving the exact session and binding epoch throughout settlement.

##### Live changelog and composer fixes

The changelog on `compozy.com` now reads published releases directly from GitHub at request time instead of depending on a bot pushing a generated page back into `main` after every release. Each release gets its own page with rendered Markdown, category sections, evidence, compare links, and downloadable assets, plus an RSS feed at `/changelog/feed.xml`, and releases now appear in site search, the sitemap, and the text feeds that agents read. (#292)

- Typing in the session composer no longer swallows spaces.
- A window-manager WebSocket upgrade that fails for a missing workspace now returns a proper preflight error frame, and the web client refreshes a stale workspace list when it sees that error instead of staying stuck.

Migration notes: the release workflow no longer publishes a site changelog receipt commit, and the generator scripts behind it are removed.

##### Loop runs keep their lineage, permissions, and results

Three Loop defects that broke supervision of long runs are fixed. (#420, #407, #408)

- Loop-owned Goal sessions retain the trusted provenance of the session that started the current or nearest ancestor Loop Run, so session catalogs and the Web group Goal work below its originating session. The relationship stays informational: Goal sessions remain `type=system` with no inherited TTL, auto-stop, spawn budget, or permission narrowing, provenance is derived server-side within the same workspace, and spawn limits still count only contiguous spawned ancestry. (#420)
- Daemon-owned terminal tool effects are authorized correctly. The native policy path treated the synthetic `loop-effect` audit label as an authored workspace agent and failed the lookup before the declared tool could run. The trusted daemon actor kind is now preserved through policy resolution, the label survives for attribution, and workspace policy still denies foreign targets. (#407)
- Terminal effect results stay visible in run details. The Web hook closed its event stream as soon as it received the terminal status, so a later retained or live effect-results frame never reached the run timeline, and reloading repeated the race. Successful and denied effect results now arrive in order while replacement, deactivation, navigation, and unmount keep the normal cleanup path. (#408)

##### Loop runs you can debug from the run page

A Loop run that failed used to be a dead end: every attempt died with "The agent output did not satisfy the action output schema", the node was quarantined, "Open quarantine entry" opened an empty sheet, "Open session" returned 404, the cell task sat in "Queued · attempt 1 of 10" forever, and Usage confidently reported `0 / ~$0.00`. The agent had actually answered correctly every time — the daemon joined streamed text fragments with a newline, which landed inside a JSON string and corrupted a valid reply. That joiner is fixed, and so is every surface that made the failure impossible to read. (#324)

- The agent now sees the authored `output_schema` in its prompt instead of prose that never said "JSON", extraction validates every candidate object newest-first (a quoted `package.json` no longer shadows the real answer), and the failure cause carries the underlying detail instead of one generic sentence.
- Quarantine is routed to the node that actually failed. Parked consumers collapse into a single row — "**execute task is quarantined** — collect, review, verify and approve are parked behind it until it is requeued" — with one button that opens the producer's entry, and `node_attention_flagged` is finally emitted when a run parks.
- Loop cells no longer stall in `ready` after a failed run: quarantine parks them as needs-attention and requeueing clears the park. The misleading `of 10` attempt ceiling is gone, since the Loop owns the retry budget.
- Daemon-claimed runs stop writing placeholder session ids, the real ACP session is bound to the lease under a claim token, and run detail exposes `generations[].outputs[].session_id` — so "Open session" works from the hero and from every node row that has one.
- The task list nests Loop cells under their coordinator with an escalation-first summary ("9 subtasks · 1 needs attention · 2 running") and readable identities like `g2.execute_task` instead of `loop.lo`.
- When a provider reports no tokens, Usage now reads "not reported" and "—" instead of a confident zero; the cost estimate returns only when tokens exist.

Migration notes: adds the `attention_producer_node_id` column to `loop_node_controls` through migration `00055`; run-detail payloads gain `node_controls[].attention_producer_node_id` and `generations[].outputs[].session_id`.

##### Managed run-agent workers keep their lineage and let go

Two lifecycle bugs in Loop `run-agent` actions, both reproduced against `v0.3.0-beta.18`: a managed worker lost the trail back to the session that started it, and a worker could outlive the Loop cell it belonged to. (#446, fixes #444 and #445)

- A managed worker now records the nearest originating session as informational parent lineage — parent and root are readable from the session — without borrowing or hijacking that origin session.
- When a Loop cell settles successfully, the run-owned worker binding closes and durable terminal cleanup is enqueued in the same atomic step. Cancellation and terminal failure follow the same path, and cleanup cannot run twice.
- A retryable output failure keeps the same worker session active instead of orphaning it, so a retry reuses the worker and only terminal settlement ends it.
- No public API, schema, migration, or config key changed; existing Loop and session reads simply expose corrected stored state.

##### Skills load through the native seam inside managed sessions

Managed sessions load installed skills through the native `compozy__skill_view` tool only — including skills that are not listed in the prompt catalog. The earlier attempt to give managed agents a private CLI socket is removed rather than kept as a fallback: provider code runs as the daemon user, so environment values, headers, process ancestry, and file modes cannot tell those requests apart from an operator's. (#314, #323)

- If session policy denies the native tool, the agent reports the skill unavailable instead of shelling out or reading skill files directly.
- Every `compozy skill` verb detects managed-session markers before doing any client, socket, registry, or filesystem work and points the caller at `compozy__skill_list`, `compozy__skill_search`, and `compozy__skill_view`. This is documented as a support guard, not an authorization boundary — same-user code can still clear those markers.
- Hosted-MCP bind windows now start after ACP initialization and immediately before session negotiation. A cold provider launch that takes longer than the bind window no longer expires the tool seam before the agent can use it; a bind attempted before activation still fails closed.

Migration notes: the managed CLI transport is deleted — the socket, `COMPOZY_AGENT_TRANSPORT_SOCKET`, the managed identity headers, and the managed skill API scope. Operator CLI behavior from a normal shell is unchanged.

##### Memory and dreaming require explicit opt-in

CompozyOS is a control plane, so it no longer starts persistent memory extraction or background
dreaming from omitted settings. `memory.enabled` and `roles.dream.enabled` now default to `false`.
To enable memory, set `memory.enabled = true` in `config.toml` and restart the daemon. Dreaming
requires the separate `roles.dream.enabled = true` opt-in; enabling memory alone leaves it off.

The enabled extractor now requests an explicit no-candidate result, accepts conventional empty
responses and JSONL fences, and preserves valid candidates from mixed output. Malformed lines
remain diagnosable failures instead of silently disappearing. Extraction failures and timeouts
appear in the configured DLQ and extractor failure listing. Child-stop details distinguish failed
or timed-out extraction from a parsed child response; successful inbox production owns the
`memory.extractor.completed` event.

Session pressure compaction remains independently controlled by `session.compaction.enabled`.
It reuses checkpoint coverage and may launch a summary child when an active session reaches the
pressure threshold, even with persistent memory disabled. Idle sessions and session-end memory
updates do not start that work. An explicit checkpoint-role opt-out or a failed summary leaves
uncovered events unarchived.

### Migration notes

No configuration is rewritten and no stored memory is deleted. Existing explicit `true` or `false`
values retain their meaning; omitted values use the new disabled defaults. Profile and workspace
role overrides keep their precedence under the daemon memory master switch. Existing public keys,
tools, routes, and response shapes remain available. Raw extraction failures require a new
extraction; replay remains limited to normalized candidate inbox failures. (#561)

##### One owner per Loop run, and cancellation that sticks

Loop action runs now have exactly one daemon-owned worker, cancellation survives a restart, and a session that needs CompozyOS tools fails before the provider starts instead of running without them. Fresh CompozyOS homes also start with the bundled `dev-cycle` extension already enabled, while a home that has been booted before keeps whatever you chose. (#321, #322, #326)

- Coordinators and ordinary task-role sessions can no longer activate or bootstrap a run that the dedicated `loop-action` executor already owns.
- When the effective agent or lineage policy requires concrete tools and hosted MCP cannot provide them, session startup fails closed with `ErrHostedMCPUnavailable` before the provider process is launched.
- Loop cancellation is durable: delivery state is persisted, delivery is idempotent, the run advances to draining once acknowledged, and anything still pending is retried from daemon boot and from scheduler sweeps — no restart required to converge.
- Resuming a stopped session discards the stopped ledger projection first and restores it if provider startup or the clear rolls back, so forensic projections stop conflicting and the full history is rematerialized on the next stop.
- Enablement of a bundled extension is a fresh-home default, not an override: generic local and marketplace installs stay disabled by default, and stored state survives restart and update.

##### One profile choice for every workspace, and agents keep their profile

Profiles are shared by all workspaces, and now the selected profile is too. Switching workspaces in the Web app keeps the profile you picked, and choosing another one in any workspace changes it everywhere. **All profiles** also stays selected when you switch workspaces or reload. While **All profiles** is selected, new work is created in the last profile you picked, which the destination chip shows.

Sessions an agent creates now land in that agent's profile. Before, a session created with `compozy__session_create` from an agent in another profile went to `default` and was only visible under **All profiles**. Child sessions from `compozy__session_spawn`, `compozy__subagent_delegate`, and `compozy session new` run inside a session already stayed in the caller's profile.

- `compozy profile use` and `compozy profile create` set the choice for every workspace. `compozy profile current` reports `remembered choice` without naming a workspace.
- Settings → Profiles no longer shows **Where each profile is active**, because there is now one choice.
- Choices remembered per workspace by earlier releases are deprecated. Until v0.5.0, a CLI command run inside such a workspace still uses its choice and prints a warning, and `PUT /api/profiles/selection` with `scope: "workspace"` returns a `Warning` header. Both stop applying in v0.5.0.

Migration notes: upgrading keeps every per-workspace choice and seeds the shared choice from the one you set most recently, so the Web app opens in the profile you used last. Picking a profile with `compozy profile use`, `compozy profile create`, or the Web switcher sets the shared choice and clears the per-workspace ones. Scripts that write `scope: "workspace"` selections should send `scope: "global"` before v0.5.0.

##### The idle-session setting now does what it says

Settings → General had an "End idle sessions after" control that did nothing: it wrote `session.limits.timeout`, which no session enforced, so no session ever ended. The row is now **Pause idle agents after**. It controls the idle runtime release added for #782: when a session has been idle that long, CompozyOS frees its agent process. The session stays open, and your next message picks up where it left off. Agents that can't resume a conversation keep running.

- The choices are Never, 15 minutes, 30 minutes (the default), 1 hour, 4 hours, and 1 day. A different value set in `config.toml` is shown as it is. Changing it requires a daemon restart, like other `session.*` keys.
- The general settings HTTP/UDS DTO gains `config.idle_release_after`, which maps to `session.supervision.idle_release_after`. Leave it out of an update to keep the current value.
- `session.limits.timeout` and the DTO field `config.session_timeout` are deprecated and still enforce nothing. Both stay readable and writable in this release, with the same meaning as before. A non-zero `session.limits.timeout` logs a deprecation warning when config loads, and a PATCH that sends a non-zero `session_timeout` returns a `Warning` header naming `idle_release_after`. Both are removed in v0.5.0.

Migration notes: if you set `session.limits.timeout` to limit how long sessions run, it never had an effect. Remove it, and use `session.supervision.idle_release_after` to free idle agents. Scripts that PATCH `/api/settings/general` should send `idle_release_after` before v0.5.0 removes `session_timeout`.

##### Pi providers receive the secret, not its variable name

CompozyOS wrote a Pi credential slot's target environment name, such as `ZAI_API_KEY`, straight into the session `models.json` `apiKey` field. Pi reads a bare uppercase value as a literal API key, so the provider received the variable name instead of the secret, the upstream request failed, and the session could finish without an assistant message. The Pi runtime now writes `$ZAI_API_KEY`-style references, which Pi resolves from the secret CompozyOS already injects into the provider process. (#404)

Migration notes: this covers the built-in `pi_acp` bound-secret providers — z.ai, OpenRouter, Moonshot/Kimi, xAI, MiniMax, Mistral, Groq, and Vercel AI Gateway.

##### Recover profile entry during daemon reconnection

Fixed a Web route error when daemon reconnection replaces an in-flight profile-selection read. Navigation now waits for the current workspace's profile before loading scoped work, including when the workspace changes during reconnection.

##### Keep profile recovery guidance visible during retries

Profile recovery details now remain visible while the browser retries its window-manager registration. A successful registration or an explicit context switch clears the previous failure.

##### Recover a Loop-owned task run without losing its place

A Loop worker task run parked in `needs_attention` had no honest way back. Generic subprocess-health escalation swallowed Loop-owned crashes, and `task run recover` re-enqueued a run that no longer belonged to its Loop. (#447, fixes #437)

- A confirmed agent crash inside a Loop-owned task run stays out of the generic escalation path and projects into the Loop's own node control and event model as worker attention.
- `task run recover` now fails the parked source run, creates and links a child run, and rebinds it to the exact same Loop node and item with the next attempt and epoch — all atomically. Workspace, runtime selection, designation, worktree, network, capabilities, and metadata stay attached to that cell, and attention plus death-streak state is cleared.
- Recovery diagnostics point where they should: a run that needs attention names `task run recover`, while an active run names cancellation.
- No schema, migration, or config key changed — recovery reuses the existing `wait_intervention` attention flag and the existing Loop event vocabulary.

```bash
compozy task run recover <run-id> --reason "operator recovery" -o json
```

##### Recover Loop runs without losing results or reporting an old failure as current

Carried external results with identical descriptors are deduplicated, fixing task-result reads and daemon startup during recovery while retaining corruption checks for conflicting content. Current-generation activity and blockers no longer inherit an earlier generation's failure or quarantine.

Reruns respect immutable generation lineage and allocate fresh Goal binding epochs. Completed generation outputs reject stale nonterminal overwrites, and new rounds emit one generation-start event. Built-in command judges use the daemon-matched executable and environment.

The run page leads with outcomes and action results. It previews a few outputs, keeps Details available, folds quiet control and skipped steps, and shows terminal retry guidance only when the existing planner accepts that recovery.

PRs: [#547](https://github.com/compozy/compozy/pull/547), [#554](https://github.com/compozy/compozy/pull/554).

##### Reliable session stops on slower disks

Stopping or deleting a session now completes reliably when the disk takes longer to save its shutdown history. Shutdown deadlines stay bounded, and real persistence failures remain visible.

##### Removing the suggested Home folder no longer breaks the desktop

Onboarding seeded every daemon registration into the selectable project draft, including the internal operator-home registration that Global runs on. Removing the suggested Home folder deleted that registration and left a desktop where dock apps took focus but opened nothing. (#440)

- Onboarding now partitions project workspaces from the operator home, so that row can never be seeded, added, or deleted as a project.
- The fix is covered by the canonical onboarding suite, with three cases that fail against the previous behavior.

##### Report provider failures clearly and clear stale settings when switching providers

Loop actions preserve quota, authentication, transport, timeout, and refusal failures before validating the model's output. An expired login or usage limit is no longer disguised as an invalid JSON result; genuine malformed model output still fails schema validation.

Changing an Agent's provider with `compozy agent update` clears the previous provider's model, command, reasoning effort, and ACP options unless you explicitly supply replacements. Providers that do not support reasoning configuration reject it during resolution instead of failing later at session startup.

PRs: [#545](https://github.com/compozy/compozy/pull/545), [#546](https://github.com/compozy/compozy/pull/546).

##### Resource-only extension manifests retain their declared paths

Extension manifests using the published string-array syntax for skills, agents, Loops, automation,
and layouts load again in TOML and JSON. The decoder translates each string into an unplaced path;
explicit profile placements and strict unknown-field validation remain intact. Build output uses
the current path/profile object form.

Migration notes: string-array input is accepted through v0.3.0-beta.30 and removed in
v0.3.0-beta.31. In handwritten sources, replace `agents = ["agents"]` with
`agents = [{ path = "agents" }]`, or `[[resources.agents]]` followed by `path = "agents"`.
Apply the same conversion to the other static resource families. Omit `profile` to preserve
all-profile visibility. Existing source files and installed resource state are not rewritten.

##### Resource-only extensions need no toolchain

An extension that ships only declared resources — agents, skills, Loops, automations, layouts — can now use `build`, `dev`, `reload`, and `dev --watch` without installing a Go or TypeScript toolchain. The passive build path validates and publishes those resources without running build or describe subprocesses, and active development links project them into the linked workspace while preserving deterministic generations, atomic reload, and last-good fallback. The Go and TypeScript paths are unchanged, and the resource-only path fails closed. (#423)

##### Previous-release sessions remain readable after upgrade

Sessions created by 0.3.0-beta.21 remain readable after upgrading. The persisted
creation-profile codec accepts versions 4 and 5, validates their fields, and keeps
historical profile references, policy digests, and creation digests unchanged.
New runtime profiles continue to use version 5.

Unreadable session metadata now produces a bounded scan summary with at most five
examples. An unchanged set repeats at most once every five minutes per scanner;
changed failures are reported immediately. `compozy doctor --only
runtime.session_metadata -o json` reports live counts and a bounded sample,
including missing or invalid catalog creation witnesses.

Migration notes: the version 4 to 5 change added optional ACP selections. Version
4 profiles upgrade through the persistence codec with no selections, preserving
their original bytes and hashes instead of rewriting immutable witnesses. No SQL
migration, config change, session deletion, or manual reset is required. Unknown
versions and corrupted witnesses remain rejected and unchanged. This does not
change dreaming defaults or claim to reproduce the reported CPU/disk measurements.

##### Run the Linux AppImage without installing libfuse2

Linux AppImages now embed the static runtime, allowing distributions with FUSE 3 to launch the app without installing `libfuse2`. Release, local, and update-test packaging share the same runtime selection. The extraction fallback remains available for environments without kernel FUSE support.

PR: [#548](https://github.com/compozy/compozy/pull/548).

##### Keep shutdown history moving during database maintenance

Background database maintenance now yields when a protected database open is busy, allowing queued shutdown history to be saved without waiting for maintenance to finish. Deferred maintenance retries automatically, and real write failures remain visible.

##### Preserve successful SQLite commits during cancellation

A request or persistence deadline arriving during a successful SQLite commit no longer reports that committed write as failed. This prevents persistence retries from duplicating completed tool events. Cancellation observed before commit still rolls back the write.

##### Keep palette actions open during refresh

The command palette keeps the selected row and its actions open when recent or pinned commands refresh at the same moment you open the action panel.

##### The daemon owns a managed worker's outcome

A managed Loop worker session could call complete or fail and race the daemon's own validated action result, so what a generation recorded depended on which side got there first. The daemon is now the single terminal authority for managed workers. (#438)

- A worker session may heartbeat while it holds the lease, but terminal settlement calls are denied by session lineage.
- A generation settles as succeeded only with schema-valid structured output; an invalid capture terminates as `invalid_output` instead of passing.
- The exact validated object round-trips through inline and content-addressed storage, including downstream template and CEL hydration, so a large output no longer loses required fields.

##### The desktop stays responsive with a large session catalog

Long-running sessions with a large internal session catalog put the macOS desktop into a request-and-reload feedback loop that made it unusable. The two-second liveness probe now targets a bounded `GET /api/status/identity` surface over HTTP and UDS instead of the full status aggregate, and internal sessions stop inflating the public catalog. (#414)

- Memory-extractor, auto-title, and dream sessions no longer publish wake events to the public session catalog.
- Built-in background agents, including `dreaming-curator`, resolve through effective workspace configuration instead of being reported as missing workspace-authored agents.
- The identity contract ships in OpenAPI and the generated TypeScript types.

##### Restore saved windows after layout configuration is ready

Fixed desktop restoration briefly mounting an empty composer before saved window layout configuration was ready.

##### Zoom a window without covering its tiled neighbors

Zoom now moves a window or its entire tab frame to a separate regular desktop when needed, preserving the other windows. Unzoom returns the unit through its saved layout anchors and removes an empty desktop created for zoom. Tiling another window ends zoom and gives the new neighbor its own space.

Persisted version 3 layouts migrate losslessly to the current layout shape, preserving tab order and the active tab. Layout streams now use heartbeats, stalled-stream recovery, and authoritative reconnect fences so the browser catches up after a disconnect.

Moving one window no longer forces unchanged windows to render again, reducing work during layout updates from another browser or the CLI. The existing 12-window drag, restore, and peer-convergence performance limits remain enforced.

PR: [#525](https://github.com/compozy/compozy/pull/525).

#### Highlights

##### A calmer desktop shell with light and dark themes

The CompozyOS desktop is redesigned around flat chrome and edge-to-edge windows, and it now comes in
light and dark.

- The dock moves to a slim rail on the left. Its foot holds your profile, the theme toggle, and
  Settings. Below 960px it becomes a bottom tab bar with the same controls.
- The top bar runs the full width. Desktop dots and an **All desktops** button sit in its tray, next
  to the bell and the command palette.
- Windows tile edge to edge with no gaps. A single hairline separates them: drag it, or focus it and
  use the arrow keys (hold Shift for bigger steps), to resize the panes on both sides.
- New windows open as a tab in the window you are working in instead of floating on top of it; on
  an empty desktop they fill it. Option-click a rail icon to open it split beside your window,
  Shift-click to open it on a new desktop, or right-click it for every destination, including a
  floating window. `compozy window open --floating` and the `floating` input of
  `compozy__window_open` ask for a floating window explicitly.
- **Window › Arrange** offers Main and stack, Columns, Grid, and Balance sizes, and **Window › Move
  window to** sends a window to another desktop by name. `compozy layout arrange` and the
  `compozy__layout_arrange` tool accept the new `main_stack` arrangement, and an optional
  `--keep-frames` / `keep_frames` that arranges each named tab deck whole. Without it, every named
  window is still its own participant.
- Tabs look and behave like browser tabs, and window controls are quiet icons at the end of the head.
- An empty desktop asks "What should we work on?" above the session composer. Type a prompt and press
  Enter to start a session right there, with your project's default agent already picked.
- Sessions use the full width of their window again, tool calls read as quiet rows, and the list of
  sessions is open by default.
- Choose **Light**, **Dark**, or **System** in Settings › Appearance, or flip the theme from the dock.
  Dark stays the default. The choice is saved in this browser and applied before the first frame,
  and the terminal follows it.
- The interface uses Inter for text and Geist Mono for code, with higher-contrast secondary text in
  both themes.

### Migration

Three `[window_manager]` defaults change. Your saved layouts, profiles, and any value you set
explicitly in `config.toml` are kept as they are; only unset values pick up the new defaults.

| Setting                                            | Old default                   | New default |
| -------------------------------------------------- | ----------------------------- | ----------- |
| `gaps.inner` / `top` / `right` / `bottom` / `left` | `8` / `8` / `10` / `8` / `10` | `0`         |
| `new_window_policy`                                | `floating`                    | `tab`       |
| `bindings.bottom_center`                           | `reserved`                    | `zoom`      |

`new_window_policy` now accepts `tab` (the new default) and `beside_focus` (tile new windows beside
the focused one) alongside `floating`. To keep the previous behavior, set the old values explicitly:

```toml
[window_manager]
new_window_policy = "floating"

[window_manager.gaps]
inner = 8
top = 8
right = 10
bottom = 8
left = 10

[window_manager.bindings]
bottom_center = "reserved"
```

Or apply them from the CLI, for example
`compozy config set window_manager.new_window_policy floating`. Changes apply live. The theme is a
per-browser preference, not a `config.toml` key, so there is nothing to migrate for it.

##### Gateway docs: zero to GitHub webhooks

compozy.com gains a dedicated Gateway section written for first-time operators: a ten-minute
quickstart from `gateway.enabled` to a paired phone, a step-by-step "Receive GitHub webhooks"
tutorial verified end to end — including why a native repository webhook cannot sign CompozyOS's
generic trigger contract and the GitHub Actions workflow that can — a Tailscale extension page
covering tailnet prerequisites through clean removal, a remote CLI/SSH/public-access guide, a
devices-audit-teardown runbook, and a plain-language security page. (#331)

Migration notes: `/docs/operations/remote-gateway`, `/docs/operations/gateway-threat-model`, and
`/docs/configuration/gateway` moved into `/docs/gateway/*` as a hard cut — update saved links.

##### MCP catalog, session runtime, and extension management

CompozyOS beta expands how people and agents configure the runtime across MCP, sessions, extensions, workspace boundaries, and the session UI.

- Install, authorize, repair, inspect, and remove curated MCP servers through the CLI, HTTP/UDS APIs, Web, and the official CompozyOS skill. The catalog now uses manifest version 2, the runtime uses the official MCP SDK, and public MCP transport no longer accepts SSE. (#284)
- Choose the provider, model, reasoning effort, and speed for each session prompt, switch runtime within a session, and create sessions before their first prompt. (#283)
- Create, build, validate, develop, distribute, install, and inspect extensions through the daemon, CLI, APIs, native tools, Web, and SDK contracts. Extension manifests now use version 2. (#278)
- Apply existing session permission modes to explicitly targeted cross-workspace agent access, including session-scoped consent where a native-tool prompt is available. (#275)
- Read session transcripts through a calmer timeline with clearer tool results, failures, permissions, clarifications, and goal controls. (#271)
- Run the daemon on Windows with corrected process locking, SQLite paths, detach behavior, process timestamps, and sync-directory handling. (#274)
- Automation jobs can target Loops with workspace inputs and mappings, unresolved tool calls now fail explicitly, and Loop/session recovery paths report clearer state and errors. (#276, #279)

Migration notes: update MCP catalog manifests to version 2 and replace public SSE transport; create a session before submitting its first prompt and runtime selection; update extension manifests to version 2.

##### Spend less time repeating development and verification work

Repeated development startup and verification reuse successful evidence when source, generated artifacts, toolchain, and build settings still match. Development entry points avoid unchanged generation, and Air avoids relinking an unchanged daemon while preserving atomic publication and failed-build recovery. Explicit generation and drift checks remain available.

Web tests use the existing worker bound with a threads pool; migration fixtures reuse an empty historical prefix while still exercising real upgrades. Active lint-plugin tests are included in normal verification. The full-checkptr audit now installs its Bun dependencies and uses the existing eight-way Go partitioner without reducing instrumentation or timeouts.

Marketplace MCP configuration no longer waits for unrelated model-catalog discovery. Provider and catalog changes still reconcile normally.

PRs: [#536](https://github.com/compozy/compozy/pull/536), [#556](https://github.com/compozy/compozy/pull/556).

##### Upgrade defaults and compatibility for session control

Persisted database state and layouts upgrade through their owning migrations. Review these session defaults when upgrading:

- `session.busy_input.default_mode` is now `steer`; choose `queue` to defer follow-ups. Live injection depends on runtime capability, and unsupported runtimes report the interrupt fallback.
- New supervision settings are `session.supervision.quiet_after` (30m) and `stop_grace` (10m). Existing `inactivity_warning_after` and `inactivity_timeout` settings retain their legacy timer behavior during the v0.4 compatibility window. For ordinary positive thresholds, migrate the warning threshold to `quiet_after` and the difference between stop and warning thresholds to `stop_grace`; check the documented zero semantics before changing disabled timers.
- `network.live.max_total_wall_time` defaults to `0`, disabling that aggregate wall budget. Set an explicit duration if you need a limit.
- Prefer `--expected-turn` over the deprecated `--expected-turn-id`. The old flag and the historical `interrupt` default remain accepted with warnings until their planned removal in v0.5.0; explicit per-send interruption remains supported.
- `compozy__session_prompt` defaults to `wait: false`. Request `wait: true` explicitly when you need a synchronous native-tool call.

PRs: [#525](https://github.com/compozy/compozy/pull/525), [#555](https://github.com/compozy/compozy/pull/555), [#557](https://github.com/compozy/compozy/pull/557).

## Unreleased

### Breaking & migrations

The Marketplace catalog moves to one extension catalog. Global migration `00111`
preserves existing extension catalog rows under `compozy-catalog` and removes
only the cached MCP and skill listings (ADR-001). Installed extensions, manual
MCP server configuration, and installed skill files remain intact. Provenance
receives `catalog:compozy` origin only when an existing marketplace installation
records a non-empty catalog entry ID; other installations stay unclassified.
The migration also creates storage for scoped extension inputs and MCP overrides.
Migration `00112` adds input identity and activity to extension secret bindings.
Existing bindings remain active with their references, scopes, timestamps, and
header mappings preserved. Removing an input from a manifest deactivates its
stored value; reintroducing the input can reactivate that value.
Migration `00113` includes the credential owner in both MCP OAuth token and
client-registration keys. Existing rows become `manual`; their token references,
registration metadata, and encrypted vault values remain unchanged. Extension
credentials use a separate `vault:mcp/ext/<extension>/` namespace.
Migration `00114` separates stored extension packages from their profile/workspace
installation attachments. Existing packages receive one global, all-profiles
attachment with their original installation timestamp; enablement exceptions,
package files, provenance, and credentials are preserved.
Migration `00115` removes the fixed extension discriminator from catalog rows;
source/entry identity and all catalog content and installed extension state are preserved.

The Marketplace switches directly to the extension catalog contract. Retired kind routes,
remote skill acquisition and MCP catalog installation are removed without aliases.
Browse uses `GET /api/marketplace`; detail uses `/api/marketplace/entries/{entry_id}`.
Refresh accepts no `kind` selector and reports `sources[]` outcomes.
Existing extension packages, acquisition references, installed skills and manual MCPs remain.
CLI callers remove `--kind` and the first kind argument to `marketplace info`.
`compozy mcp install` and remote `compozy skill search|install|update|remove` are removed;
local skill inspection and management remain. Native `compozy__marketplace_search`
rejects the removed `kind` argument. See [migration steps](MIGRATION_GUIDE.md#marketplace-acquisition-hard-cut).
MCP declarations embedded in previously installed ClawHub/Marketplace skills are now disabled.
The skill files and provenance, manual MCP configuration and credentials, and extension-provided
MCP servers remain intact. Existing extension removal still retires its instance bindings and
exclusive secrets while preserving shared or foreign secrets and compensating failed removals.
Retired `skills.marketplace.registry`, `skills.marketplace.base_url` and `skills.allowed_marketplace_mcp` settings
are archived as inactive comments in the same config file on load. The archive
and active configuration are written atomically, once; unrelated settings and
extension configuration are preserved. Settings and `config set` reject new
writes of these acquisition fields.

`tools.clarify.timeout` now defaults to no automatic expiration. An omitted key
or an explicit `timeout = "0s"` means a pending clarification waits until it is
answered, explicitly canceled, or stopped with its owning context; explicit
`1s`–`24h` values keep the existing deadline, fallback answer, and `timed_out`
outcome. Installations that want the previous behavior set `timeout = "5m"`
explicitly and restart the daemon (the key keeps its TOML duration shape, user
scope, and restart-required lifecycle). An unbounded pending clarification
reports `deadline: null` on every surface, and the daemon holds the agent's
blocked call open with `_compozy/clarify_ping` keepalive notifications every
30s until the request resolves. Out-of-range durations are rejected
with `tools.clarify.timeout must be between 1s and 24h, or 0s for no
expiration: <value>`; malformed durations fail at TOML parse. The last valid
policy stays in both cases.

### Features

- Client plugins with manifests under `.claude-plugin/`, `.codex-plugin/` or
  `.cursor-plugin/` load through the extension lifecycle. Supported skills and
  MCPs are adapted without rewriting packages; ignored client commands, agents
  and hooks produce diagnostics. Installed provenance records the actual layout.

- Extension MCP runtime names are allocated automatically and remain stable.
  Install requests no longer accept `--runtime-name` or `runtime_name`; failed
  installs restore prior allocations. Extension inputs accept secrets owned by
  the same extension instance, without importing manual MCP vault references.

## 0.0.9 - 2026-07-04

### ♻️ Refactoring

- Tasks orchestration (#269)

### 🐛 Bug Fixes

- Network optimizations (#263)
- Native tools (#266)
- Align release-gated network integration tests with #263 behavior

### Release Notes

#### Features

##### Network delivery policies, subscriptions, and thread-to-task promotion

CompozyOS network channels gain durable delivery control. Each channel now carries a fan-out policy — deliver to all members, route to a designated coordinator peer, or match by capability (the default) — managed with `compozy network channels create` and `compozy network channels update`. Peers and tasks can subscribe to channels: inspect subscriptions with `compozy network subscriptions` and manage per-task subscriptions with `compozy task subscribe <task-id>`. Executable thread messages can be promoted into durable workspace tasks straight from the CLI with `compozy network promote`, or by an agent through the `compozy__task_promote_from_thread` native tool, and designated sibling task runs can be fanned out as part of a workflow. Network and task views now surface task links, peer and coordination cost, and delivered size and token metrics, while mentions are normalized (trimmed, empties removed) and size and token limits are enforced as non-negative.

##### Task blocking, recovery, and needs-attention triage

Tasks are now first-class to block, triage, and recover. A task can be explicitly blocked and unblocked with `compozy task block <id>` and `compozy task unblock <id>`, and every block is kept as durable history you can inspect with `compozy task blocks <id>`. A new `needs_attention` status surfaces tasks that stalled and need a human or coordinator to step in — task details now carry the blocked reason and the wake creator so it is clear why a task is waiting and who nudged it. Clear the state with `compozy task recover <id>`, recover a specific stalled run with `compozy task run recover <run-id>`, or let an agent do it through the `compozy__task_recover` native tool and the HTTP/UDS API. Task completion now returns the IDs of any tasks it created, and stronger validation rejects invalid created-task references before they are persisted. Claim tokens are redacted across task outputs and hook payloads, and the new `needs_attention_after` setting controls how long a task may wait before it is flagged for attention.

#### Fixes

##### Clearer native tool errors and availability diagnostics

Native and hosted tool calls now fail legibly. Hosted MCP tool calls return richer, structured JSON error details — the tool ID, an error code, and any denial reasons — instead of opaque failures, and advertised tools carry improved metadata and descriptions. When runtime diagnostic data cannot be retrieved, native tool lookups report a clear "unavailable" diagnostic rather than a silent miss. Hosted and session MCP availability handling is safer overall, with clearer informational and warning logs and graceful fallbacks when a feature is disabled. Documentation and the runtime envelope now consistently direct agents to the canonical `compozy__*` tool IDs and the harness-returned tool references.

## 0.0.8 - 2026-06-22

### 🐛 Bug Fixes

- Acp update and general fixes (#256)
- Make docs markdown copy retryable

### 🧪 Testing

- Remove not needed test

## 0.0.7 - 2026-06-04

### ♻️ Refactoring

- Improvements on create modals (#252)

### 🐛 Bug Fixes

- Repair daemon-served e2e flows

## 0.0.6 - 2026-06-03

### 🎉 Features

- Dependency-driven auto-enqueue (opt-in) (#232)

### 🐛 Bug Fixes

- Wake coordinator sessions reliably (#240)
- Enable runtime evidence profiles (#242)
- React doctor fixes (#245)
- Verify marketplace skill installs (#244)
- Persist active workspace and redirect on session/workspace mismatch (#238)
- Safe workspace delete and compozy session remove command (#239)
- Unblock release CI (bootstrapRun complexity, stale gate tests) (#249)

### Release Notes

#### Features

##### Dependency-driven auto-enqueue

Tasks can now opt into dependency-driven auto-enqueue. When a task is marked `auto_enqueue_on_ready`, CompozyOS enqueues its next task run automatically as soon as a blocking dependency completes and the task reconciles to `ready` — so a dependency graph advances without a manual `compozy task enqueue` at each step. The behavior is conservative: only a successful completion satisfies a `blocks` edge, paused dependents are skipped, and the queued-run reservation keeps at most one open run per dependent under concurrent or retried completions. Enqueue happens only after the completion has durably committed and is best-effort — a failed enqueue is logged, never rolled back onto the completing run. It is off by default; enable it per task with `--auto-enqueue-on-ready` on `compozy task create` / `compozy task child create`, toggle it with `compozy task update`, or set the `auto_enqueue_on_ready` field over HTTP/UDS and the extension SDK.

##### Runtime evidence mode for task execution profiles

Task execution profiles can now drive worker startup and opt into runtime evidence mode. A task with no pool owner but a `worker.mode = "select"` profile now starts the selected agent, provider, and model and propagates the profile's required capabilities into its claim command. Setting `runtime.mode = "evidence"` boots that worker with guidance to run browser, simulator, and local-app validation and to capture runtime evidence. CompozyOS elevates the session to auto-approve permissions only when the profile also pins an explicit sandbox reference (`sandbox.mode = "ref"`); otherwise the configured permission policy stays in force, and evidence mode grants no extra task authority. The profile's new `runtime` block is surfaced through the execution-profile CLI, the HTTP/UDS endpoints, and the native task tools.

#### Fixes

##### Coordinator sessions wake reliably on new work

Coordinator sessions now wake reliably when new work arrives. When a task run is enqueued for a workspace that already has a running coordinator session, CompozyOS delivers a synthetic wake to that session — interrupting the agent's current turn if it is idle and waiting — so queued runs are picked up promptly instead of stalling. The same interrupt-if-waiting delivery now applies to harness re-entry and heartbeat wakes, force-retried and force-recovered runs re-trigger a coordinator wake, and heartbeat wakes skipped for non-transient reasons are recorded as dropped rather than silently lost. Wake delivery is de-duplicated per session and run and drained safely across daemon shutdown.

##### Marketplace skill installs are verified end-to-end

Marketplace skill installs are now verified end-to-end. After downloading and writing a skill, CompozyOS confirms the runtime can actually discover it as an enabled marketplace skill with matching provenance, instead of reporting success for an install that would never resolve. Installs that are disabled, shadowed by a higher-precedence skill of the same name, missing provenance, or resolved to a different slug now fail with a clear, terminal error and remediation guidance across `compozy skill install` and the daemon API. Use `compozy skill where <name>` to inspect the winning source before retrying.

##### Safe workspace deletion, plus compozy session remove and compozy open

Workspace deletion is now safe: CompozyOS refuses to delete a workspace while any of its sessions are still active — returning a 409 that names the blocking sessions — and cleans up the workspace's stopped session history transactionally when deletion proceeds. Two agent-manageable CLI commands ship alongside it: `compozy session remove <id>` deletes a single session and its persisted history, and `compozy open` opens the CompozyOS web UI in your default browser. The CLI reference also gains documentation for `compozy open`, `compozy session remove`, and the existing `compozy onboarding` command group.

##### Web UI remembers your active workspace

The web UI now remembers your active workspace across reloads and browser restarts, so a refresh no longer snaps you back to the first workspace. Direct and shared session links resolve a session's owning workspace from its ID and load reliably regardless of which workspace is selected, and the UI redirects to the agent page when an opened session belongs to a different workspace than the active one.

## 0.0.5 - 2026-05-29

### ♻️ Refactoring

- Optimize prompt consumption (#222)
- Orchestration improvements (#230)

### 🎉 Features

- Decouple worker concurrency from coordinator uniqueness (#229)

### 🐛 Bug Fixes

- Handle provider overlay subtables (#228)

## 0.0.4 - 2026-05-27

### 🐛 Bug Fixes

- Default workspace

## 0.0.3 - 2026-05-27

### ♻️ Refactoring

- Memory optimization (#215)

## 0.0.2 - 2026-05-27

### Other Changes

- Lessons learned

### ♻️ Refactoring

- Project structure (#7)
- Kb improvements (#12)
- Rename spaces to channels (#17)
- Add extensions gaps (#21)
- Improve tool calls ui (#22)
- Remove web app header
- Module improvements (#29)
- Memory improvements (#35)
- Storybook for web and ui (#38)
- Enable CompozyOS network by default for new installs (#57)
- Hermes adjustments (#69)
- Badges design (#84)
- Storybook scenario and logos gallery
- Migrate typescript tests (#114)
- Internal go packages (#120)
- Ui patterns (#127)
- Improve e2e tests (#130)
- Ui redesign
- Workspace isolation across runtime surfaces (#145)
- Prod ready applies (#162)
- Tool card ui (#164)
- Alpha on logo
- Prod ready features (#167)
- Thread sheet (#202)

### 🎉 Features

- Implement config foundation packages
- Implement sqlite store package
- Add ACP client package
- Add session lifecycle manager
- Implement observe package
- Add daemon composition root
- Add uds api server
- Implement cli package
- Add http api server
- Add system design
- Add foundation types, schemas, and layout shell for web client
- Add daemon health polling and agent sidebar systems for web client
- Add session system CRUD, streaming core, and session store for web client
- Add chat view, messages, and composer tests for web client
- Add tool cards and renderers for web client
- Add file-backed memory store core
- Scaffold memory session seams
- Add memory dream consolidation service
- Wire memory assembler into daemon
- Add memory api and cli
- New skills system (#1)
- Add workspace entity (#5)
- Add new skill capabilities (#8)
- Web ui v2 (#9)
- Improve hooks system (#10)
- Session resilience (#11)
- Add extensability (#13)
- Add automation (#16)
- Add channels (#14)
- Add network implementation (#15)
- Add network, bridges and automations web pages (#18)
- Ext registry (#20)
- Add core tasks (#19)
- Bridge adapters (#23)
- Add site (#26)
- Add ext refac and sandbox (#25)
- Settings ui (#37)
- Tasks ui (#36)
- Harness improvements (#44)
- Agent capabilities (#49)
- Redesign ui (#48)
- Unify capability (#53)
- Redesign network workspace (#59)
- Add task deletion and split session delete from stop (#58)
- Session provider selection (#60)
- Production grade adjustments (#66)
- Autonomous system (#75)
- Add agent session route (#80)
- Tools registry (#85)
- Agents soul (#88)
- Add network threads (#105)
- Orchestration improvements (#106)
- Memory v2 (#108)
- Agent categories (#113)
- Providers model (#118)
- Add canonical CompozyOS bundled skill (#143)
- Onboarding and improvements (#198)
- Onboarding and improvements (#201)

### 🐛 Bug Fixes

- Review round
- Review rounds
- Resolve memory extensibility review batch
- Embed web into daemon
- Defaults agents
- Acp integration (#4)
- Lint errors
- Prd folder
- Remove orphan web actions and dead surfaces (#55)
- Qa testing and fixes (#73)
- New review rounds (#82)
- Security audit (#90)
- Release qa round (#95)
- Add missing tools (#141)
- New qa round (#147)
- Advanced qa round (#149)
- Homebrew tap
- Final review round (#151)
- Daemon healthy
- Reasoning models (#158)
- Lint errors (#160)
- Review round (#168)
- Release adjustments (#171)
- Stabilize release ci fixtures
- Stabilize release integration gate
- Stabilize release verify gates
- Stabilize release integration flows
- Stabilize release verify gates
- Stabilize main verify shutdown
- Ignore stale acpmock cancel
- Marketplace search focus and filtering (#193)
- Website video
- Workspace command select

### 🧪 Testing

- Add e2e tests (#27)
- Qa rounds (#78)
- Improve test suite (#138)
- Harden daemon-served restart reloads
- Harden daemon-served readiness waits
- Stabilize dashboard focus assertion
- Stabilize release integration gates
- Stabilize release e2e markers
- Stabilize release e2e flows
- Improve suite speed

## 0.0.1 - 2026-05-26

### Other Changes

- Lessons learned

### ♻️ Refactoring

- Project structure (#7)
- Kb improvements (#12)
- Rename spaces to channels (#17)
- Add extensions gaps (#21)
- Improve tool calls ui (#22)
- Remove web app header
- Module improvements (#29)
- Memory improvements (#35)
- Storybook for web and ui (#38)
- Enable CompozyOS network by default for new installs (#57)
- Hermes adjustments (#69)
- Badges design (#84)
- Storybook scenario and logos gallery
- Migrate typescript tests (#114)
- Internal go packages (#120)
- Ui patterns (#127)
- Improve e2e tests (#130)
- Ui redesign
- Workspace isolation across runtime surfaces (#145)
- Prod ready applies (#162)
- Tool card ui (#164)
- Alpha on logo
- Prod ready features (#167)
- Thread sheet (#202)

### 🎉 Features

- Implement config foundation packages
- Implement sqlite store package
- Add ACP client package
- Add session lifecycle manager
- Implement observe package
- Add daemon composition root
- Add uds api server
- Implement cli package
- Add http api server
- Add system design
- Add foundation types, schemas, and layout shell for web client
- Add daemon health polling and agent sidebar systems for web client
- Add session system CRUD, streaming core, and session store for web client
- Add chat view, messages, and composer tests for web client
- Add tool cards and renderers for web client
- Add file-backed memory store core
- Scaffold memory session seams
- Add memory dream consolidation service
- Wire memory assembler into daemon
- Add memory api and cli
- New skills system (#1)
- Add workspace entity (#5)
- Add new skill capabilities (#8)
- Web ui v2 (#9)
- Improve hooks system (#10)
- Session resilience (#11)
- Add extensability (#13)
- Add automation (#16)
- Add channels (#14)
- Add network implementation (#15)
- Add network, bridges and automations web pages (#18)
- Ext registry (#20)
- Add core tasks (#19)
- Bridge adapters (#23)
- Add site (#26)
- Add ext refac and sandbox (#25)
- Settings ui (#37)
- Tasks ui (#36)
- Harness improvements (#44)
- Agent capabilities (#49)
- Redesign ui (#48)
- Unify capability (#53)
- Redesign network workspace (#59)
- Add task deletion and split session delete from stop (#58)
- Session provider selection (#60)
- Production grade adjustments (#66)
- Autonomous system (#75)
- Add agent session route (#80)
- Tools registry (#85)
- Agents soul (#88)
- Add network threads (#105)
- Orchestration improvements (#106)
- Memory v2 (#108)
- Agent categories (#113)
- Providers model (#118)
- Add canonical CompozyOS bundled skill (#143)
- Onboarding and improvements (#198)
- Onboarding and improvements (#201)

### 🐛 Bug Fixes

- Review round
- Review rounds
- Resolve memory extensibility review batch
- Embed web into daemon
- Defaults agents
- Acp integration (#4)
- Lint errors
- Prd folder
- Remove orphan web actions and dead surfaces (#55)
- Qa testing and fixes (#73)
- New review rounds (#82)
- Security audit (#90)
- Release qa round (#95)
- Add missing tools (#141)
- New qa round (#147)
- Advanced qa round (#149)
- Homebrew tap
- Final review round (#151)
- Daemon healthy
- Reasoning models (#158)
- Lint errors (#160)
- Review round (#168)
- Release adjustments (#171)
- Stabilize release ci fixtures
- Stabilize release integration gate
- Stabilize release verify gates
- Stabilize release integration flows
- Stabilize release verify gates
- Stabilize main verify shutdown
- Ignore stale acpmock cancel
- Marketplace search focus and filtering (#193)
- Website video
- Workspace command select

### 🧪 Testing

- Add e2e tests (#27)
- Qa rounds (#78)
- Improve test suite (#138)
- Harden daemon-served restart reloads
- Harden daemon-served readiness waits
- Stabilize dashboard focus assertion
- Stabilize release integration gates
- Stabilize release e2e markers
- Stabilize release e2e flows
