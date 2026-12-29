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
