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
```

A manifest declares each contribution under `resources.session_panels`.
Set `id`, `title`, `icon`, `activation.annotation.namespace`,
`activation.annotation.kinds`, and `source.tool`. The source identifies a
read-only tool published by the extension. The daemon sends the input
`{session_id, tab, after, limit}` and the tool returns `{tree, more}`. The host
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
