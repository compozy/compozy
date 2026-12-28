# Session panels

Session panels are experimental extension contributions attached to annotated sessions.
Use `compozy__session_panel_list` with `{"session_id":"sess-…"}` to discover the
canonical panel ID, its owning extension, health and optional badge. Use
`compozy__session_panel_read` with the session ID and panel ID to read structured
blocks and the host's text rendering. Add `tab`, `after` and `limit` for a paged
collection. The service caps reads at 256 KiB and the page size at 200 items.

The same reads are available from the CLI.

```console
compozy session panel list sess-… -o json
compozy session panel read sess-… ext.example.activity --tab overview -o json
compozy session panel read sess-… ext.example.activity --part '<part>' --cursor '<next>'
```

A row, item, block, graph edge or cut text can have a `part` value. Pass it as `part` to read
that member, the rest of the text or an older page. The text rendering prints the
next command after `More:`. Do not combine `part` with `tab`, `after` or `limit`.
Use `cursor` only with `part`. A panel without parts returns `invalid_input`:
"This panel has no parts."

A manifest declares each contribution under `resources.session_panels`.
Set `id`, `title`, `icon`, `activation.annotation.namespace`,
`activation.annotation.kinds`, and `source.tool`. The source identifies a
read-only tool published by the extension. The daemon sends the input
`{session_id, tab, after, limit}` and the tool returns `{tree, more}`. For a part,
the daemon sends `{session_id, part, cursor}`, only when the input schema of the tool has `part`. The host
fills session facts for bound list rows in the same workspace and profile.
For an `attention` block, the host includes pending question and approval summaries and
choices for accessible sessions in the structured tree and the rendered text.
Use a lowercase Lucide token such as `network` or `list`. Hosts resolve unknown
tokens to `puzzle`. The supported manifest kind is `blocks`.

Set `program: true` for a live panel and declare `view.provider`. A client opens
the panel with its attachment token. The daemon passes the session identity,
annotation, protocol version and supported blocks to `view/open`. The first frame
contains the tree in `payload.panel`. Reuse the view session's event, patch,
collection and close protocol for subsequent updates. Advertise `resync` and
`collection` when supported. A panel can specify `requires`, and individual
blocks can supply a `fallback` for clients that lack their block type.

Use `panels/badge` with its declared Host API permission to set the panel
count, tone and optional `open_once` flag. The target session and contribution
must be visible in the extension instance's workspace and profile. The daemon
keeps badges in memory and starts with no badges after a restart.

Register panel images with the experimental Host API method `assets/register`.
Declare it in `permissions.requires`. Pass `{workspace_id, path, thumb_path?}`
with files staged inside the extension data directory for that workspace and
profile. The host moves the files into `assets/` and returns `{asset, thumb_asset?}`.
Use those IDs in media and compare blocks. Retrieve the bytes through
`GET /api/workspaces/{workspace_id}/extensions/{extension}/assets/{asset}`
on HTTP or UDS. The caller needs access to the workspace and a single profile.
Remote clients need `sessions:operate`.

Actions bind to tools of the contributing extension. An operator request names
the panel revision, action ID and idempotency key. It can supply declared form
or composer fields and confirm the host's confirmation prompt. The daemon
uses the binding from the requested revision and attributes the invocation to
the operator, with the panel's session as the subject. On `action_stale`,
refresh the panel before asking the operator to repeat the action.
If a request disconnects, retry with the same idempotency key for the action's result.

The web session window shows a head toggle for each listed panel and opens one
panel at a time in the right region (a drawer below 900 px of window width). It
advertises only the block types it draws, so send a `fallback` for any other
type. The open panel, width and tab are per session and shared by every window.
Use `open_once` on a badge to open the panel by itself one time per session.
A session on a remote computer shows that computer's panels through the
`/c/{computer_id}` bridge. The remote daemon binds each open panel view to the
device that opened it, so the device needs no client attachment there. The
panel list, open, stream, events and close use `sessions:operate`.
Timeline times are Unix milliseconds. The web host sends program events for
operator choices: `replay` with `[{block, at, live}]` when the timeline replay
moves, and `focus` with `[{block, node}]`, `[{block, edge: {from, to}}]` or
`[{block, ref}]` when the operator selects a graph node, a graph edge or a media
reference. Answer replay with the lanes and graph at that time and set the
timeline's `playhead` to restore the paused position on remount. To jump to a
media reference, include its message in the target tab's feed and return
`focus: {tab, ref}` at the tree root with the numeric message number.
Media and compare blocks load only registered assets of the panel's extension.
Use thumbnail IDs in `series[].items` and list the original asset IDs in
`series[].originals` in the same order. The viewer and comparison use those
originals. An item can include a `time` in ISO 8601.

A web `feed` sends `range` `{block, first, last}`, `filter` `{block, filters}`,
`search` `{block, query}` and `focus` `{block, read_through}` events. Answer a
range with `Prepend`, `ReplaceRange` or a collection reset when only the items
and range bounds change. When navigation metadata also changes, send the items
and metadata in one patch. Answer a filter or a search with the
matching items and set `window.total` to the match count. A filter whose ID or
label names an item author shows as a member chip. Prefix the ID with `member:`
to show the chip even before that author posts. Other filters show in a kind
menu. The `filters` list holds the selected member and the selected kind. A
filter event can also set `query: ""` when the operator clears both at once.
A citation jump can add `citation: true` to a range request to clear the active
filters and include the cited number. A `tab` span with a numeric `ref` opens
the tab at that feed item. Use a feed's `label` for its return-to-newest control
when it shows a historical window. The control adds `newest: true` to the
`focus` event to request the latest window.

A list row can supply titled `form` or `composer` blocks with IDs in its
`detail`. The host opens those blocks as row menu dialogs. Opening the row
details sends a `focus` event with `{block, member}`, where `member` is the
row ID. Closing the details sends an empty member ID.

To author a panel, register its program with Go `Extension.SessionPanel` and
the `sdk/go/panel` builders, or TypeScript `extension.sessionPanel` and
`panelBlocks`. The React extension SDK exposes the same TypeScript builders.
Declare `view/patch` when the program sends live frames. An ordinary publication
can wait for the next slot under the ten-frames-per-second limit. Reply to
`resync` with the full tree using the event's update handle. See the site extension
guide, **Session Panels**, for a complete activity panel.

## Team presentation

Set `presentation: "team"` at the tree root to get the team views of the Web: Overview,
Activity, Conversation and Team. Bundled Swarm uses it. The headless read and an older host
ignore the value and draw the same blocks, so each block keeps its visible text.

The Web finds each block by its `role`, not by its title or position. A tab uses the team
view only when it has all its required blocks. Without one of them, that tab uses the standard blocks.
Each tab can also have a `text` block with the role `notice`. Without the required block, the tab shows only this text. The first item of a series in the role `images` is the state before. Send it also when the window is partial. An item of `feed` has the status `open` while its question waits for the operator. Send the item without a status when the question closes.

| Tab ID     | Required `role` (block type) | Optional `role`                                                                                                 |
| ---------- | ---------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `overview` | `tasks` (`progress`)         | `team`, `needs`, `tiles`, `run`, `time_split`, `tokens`, `waits`, `summary`, `left`, `images`, `kept`, `limits` |
| `activity` | `entries` (`timeline`)       | `pairs`, `tokens`                                                                                               |
| `messages` | `feed` (`feed`)              | `composer`                                                                                                      |
| `members`  | `team` (`list`)              | `run`, `waits`                                                                                                  |

- The `header` block gives the title, `state.code`, `outcome`, `proof`, `links`, `started_at` and `ended_at`.
  `header.blocks` can have a `usage` block (`complete`, and the token limit in `total`) and a `delivery` block
  (`spans`, `hint`) for lost or refused notifications.
- The read of a Swarm part has a short header: title, state, start and end. Read a tab for the result and its links.
- A tab with `deferred: true` has no blocks until the operator selects it. The host shows a loading state.
- `tab.select` sends the tab ID. To open one message of a tab, the host sends `[tab, {ref, swarm_id?}]` in the
  same event, where `ref` is the message number as text. Answer with the page of that message and `focus`.
- `warnings` at the tree root are lines that the text rendering prints first.
- To answer parts in a live panel, set `Parts` in the Go `PanelHandlers` or `parts` in the TypeScript handlers.
  The host puts the answer in the `part` of the tree. An error stays in the part and does not close the panel.

The site extension guide, **Session Panels**, has the fields of each role and the smallest valid tree.

## Visualization blocks

Protocol version 1 has 11 visualization blocks: `stage_track`, `critical_path`,
`budget_meter`, `dag`, `activity_log`, `lanes`, `branch_graph`, `conflict_matrix`,
`findings`, `checks` and `run_transit`. Each one must have a `fallback` to one of
the 20 base blocks. The daemon rejects a visualization block without that
fallback. A host that cannot draw the block draws the fallback. Headless reads
render the visualization block as text and skip its fallback. The text starts
with the block `summary`.

| Block             | Required fields                                                             | Suggested fallback         |
| ----------------- | --------------------------------------------------------------------------- | -------------------------- |
| `stage_track`     | `stages` (`id`, `label`, `status`). Optional `loops`.                       | `progress`                 |
| `critical_path`   | `lanes`, `spans` (`id`, `label`, `lane`, `status`)                          | `list`                     |
| `budget_meter`    | `unit`, `complete`, `total`, `segments`                                     | `metric_grid` or `section` |
| `dag`             | `nodes` (`id`, `title`, `status`), `edges`                                  | `graph`                    |
| `activity_log`    | `entries` (`id`, `action`)                                                  | `list` or `timeline`       |
| `lanes`           | `lanes`, `range`. Optional `spans`, `arcs`, `milestones`                    | `timeline`                 |
| `branch_graph`    | `branch`, `commits` (`id`, `title`, `author`, `status`)                     | `list` or `timeline`       |
| `conflict_matrix` | `columns`, `files` (`path`, `edits`)                                        | `list`                     |
| `findings`        | `actors`, `findings` (`id`, `actor_id`, `severity`, `disposition`, `title`) | `list`                     |
| `checks`          | `items` (`id`, `label`, `status`)                                           | `list`                     |
| `run_transit`     | `from`, `to`, `progress`, `status`                                          | `progress`                 |

Rules that the daemon applies:

- Each list has at most 200 entries. Each entry ID is unique and not empty.
- A reference to a stage, lane, span, node, column or actor names an entry that exists.
- `critical_path` dependencies and `dag` edges must not make a cycle.
- Times are Unix milliseconds. Durations are not negative. `progress` is a fraction from 0 to 1.
- `dag` nodes and `run_transit` accept a `link` with a `label` and a same-origin path or an HTTPS URL. A link never invokes a tool.
- `activity_log` entries run from oldest to newest within the selected window.
- `branch_graph` lists in-progress parts first, then landed commits from newest to oldest.
- Status values: `stage_track` uses `queued|running|attention|done|failed`. `critical_path` and `dag` add `waiting`. `activity_log` uses `done|running|attention|failed`. `branch_graph` uses `landed|integrating|conflict|failed`. `findings` actors use `running|done|failed`. Severity is `blocker|nit|deferred`. Disposition is `open|sent_back|fixed|verified`. `checks` uses `pending|running|passed|failed|skipped`. `run_transit` uses `waiting|running|done|failed`. `lanes` arcs use the kind `handoff|return`.

Build them with the Go `sdk/go/panel` builders, which take the block and its
fallback (`panel.StageTrack(block, fallback)`), or with the TypeScript
`panelBlocks` builders, which require a `fallback` field. The site extension
guide, **Session Panels**, has one example for each block.

## Spec Cycle panel

The bundled `spec-cycle` extension contributes the experimental panel
`ext.spec-cycle.spec-cycle`, titled **Spec Cycle**. It activates on a session
with the annotation namespace `spec-cycle` and kind `lead`.

- `ext__spec_cycle__attach` takes `{"spec_dir":"<absolute spec directory>"}`. The spec directory must exist inside the workspace root. A `spec_conductor`, `code_implementer` or `reviewer` session calls it for its own session only. The tool annotates the caller with the kind `lead`, `implementer` or `reviewer`, in that order. The conductor keeps the CompozyOS early-stop alert. The conductor supervises the other two. It stores the spec directory for every role. Repeating the call is safe. If the session attaches to another spec directory, the last attach replaces its previous binding.
- `ext__spec_cycle__panel_read` is the read-only panel source. It takes `session_id`, optional `tab`, `after` and `limit` (0 to 200). The session must be an attached conductor. `tab` is `overview`, `parts`, `activity`, `integration`, `review` or `delivery`. The live panel and headless Activity reads start with the newest window in chronological order. When `more` is true, pass the first entry's numeric `id` as `after` to read the preceding window in the same run. A legacy `after` timestamp filters its request to activity after that Unix millisecond. An omitted limit defaults to 60 entries in the source tool. The window contains at most 120 entries and may shrink to fit the response limit.
- Prefer `compozy__session_panel_read` with the panel ID. It calls the source tool and adds the text rendering.

The panel is read-only. It has links only. The operator answers the conductor
in chat. The panel takes its facts from these sources only. It never uses chat text.

- `_spec.md`, `_slices.md`, `_run.md` and the reviewer findings files that `_run.md` names.
- `git log --grep "Spec-Slice: <spec>/"` on the integration branch.
- The status, events and usage of the run's sessions.
- `gh pr view` for the PR in `_run.md`.

"Needs your input" shows only for three stops. The toggle badge then shows the
count with the attention tone:

1. Plan acceptance: `_run.md` has `- Plan: proposed`.
2. A blocked part: a slice line has the state `blocked <reason>`.
3. Merge: `- Delivery: ready | head <SHA>` with an open, non-draft PR at that head. Every check and journey passed or was skipped. Required human approval can be part of this stop. Requested changes and pending automated reviews stay with the conductor. Without a PR, `- Delivery: local-ready | head <SHA>` at the integration head.

Overlaps, failed checks and open blocker findings show as "Handled by
conductor". When `gh` cannot read the PR, Delivery has no checks and can show
"Forge unavailable". When a source is missing or malformed, the panel keeps
the facts it can read. Technical details then lists the gaps, for example
`Unavailable · Build plan, Run checkpoint`. The conductor's `AGENT.md` owns the
`_run.md` line formats.
