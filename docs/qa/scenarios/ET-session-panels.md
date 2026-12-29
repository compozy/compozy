---
id: ET-session-panels
area: ET
title: Read and open an extension session panel
persona: Bruno
expected: An enabled panel follows its session annotation and resolves through the CLI, native tools, HTTP and UDS. Only the owning workspace and profile can reach the panel and its bound rows.
entry_points: compozy session panel, compozy__session_panel_list, compozy__session_panel_read, session panel routes, GET/POST /c/{id}/api/workspaces/{workspace_id}/sessions/{session_id}/panels, Extension panels in the session header
qa_status: partial
evidence: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
last_report: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
---

## Fixture

Install a programmable test extension with a `resources.session_panels` entry
and a read-only source tool. Use the Go activity panel from the extension guide
for SDK build and reload coverage. Configure an annotated lead and member in the test
workspace. Add another workspace and profile with sessions whose IDs the fixture
can use to exercise unavailable bound rows.

## Header

1. Open a session without panels. Confirm that the header omits **Extension panels**.
2. Open a session with two panels. Confirm that one puzzle button lists both panels.
3. Confirm that the button and the affected item show the attention mark.
4. Select a panel. Open the menu again and select the other panel.
5. Select the active panel to close it. Repeat with the keyboard.
6. Stop one extension. Confirm that the menu identifies its panel as unavailable.

## Walk

1. Confirm that the extension's `panels/badge` permission appears under Panels in consent.
   Set an attention badge through `panels/badge`. List panels from HTTP, UDS, the CLI
   and the native tool. Verify the badge, health and owning extension.
   Check that unannotated sessions and inactive contributions yield empty lists.
2. Read the panel with `tab`, `after` and `limit`. Compare the first and next
   collection windows and their text rendering. Check that the daemon fills
   the local member's live facts. A foreign bound row appears unavailable.
   Read an Overview with a local question, a local approval and an unavailable binding.
   Verify the local text and choices in both the structured read and the text output.
3. Open with a valid client attachment token. Verify the daemon-stamped session,
   the first frame and revision, and the stream token. Try an incorrect token,
   an incompatible protocol version, and a target in a different workspace.
4. Publish patches and collection frames. Check that an invalid update leaves
   the last valid tree available. Overflow a slow subscriber with `resync`
   enabled and recover its snapshot through the shared view protocol.
   Publish a visualization block without a `fallback`, and one whose fallback
   is another visualization block. Verify the daemon rejects both and the last
   valid tree stays.
5. Read a revision containing a destructive action and change the provider's
   latest binding. Confirm and invoke the older action. Check the original
   input, human caller and session subject in the provider. Retry with the same
   idempotency key and verify the first result is reused. Try an undeclared
   field, a stale revision and a request without confirmation.
   Disconnect during an admitted action, then retry with the same key. Verify
   that one tool call completes and the retry returns its result.
6. Stop the extension provider. Verify that the panel lists as unhealthy and a
   read or open returns `extension_unavailable`. Run the missing-panel CLI read
   and verify `panel_not_found` with exit code 1.

7. Attach a screenshot from a Swarm member's working copy with `post` or
   `done`. Read its message and verify the series, caption and dimensions.
   Remove the original after posting and retrieve the registered image and
   thumbnail over HTTP and UDS. Repeat the read with a different workspace,
   profile and extension, and verify `asset_not_found`. Send
   `Sec-Fetch-Site: cross-site` and verify the fetch is refused.
   Confirm that posting a missing or disallowed file leaves the feed unchanged.

## Team presentation, parts and deferred tabs

QA impact 2026-12-23 (`swarm-ui`): new section, **not walked**.

1. Publish the smallest team tree from the Session Panels guide. Verify the four team tabs and an
   empty state in each one. Read the same tree with the CLI and verify its text.
2. Remove the `tasks` block. Verify that **Overview** uses the standard blocks and that the other tabs keep the
   team view. Add a block with an unknown `role` and verify that the tab does not fail.
3. Send `presentation: "other"`. Verify that the daemon rejects the tree and names the field.
4. Put a `part` on a row. Open it and verify the answer of `Parts`. Return `next` and verify that the host
   sends it back as the cursor. Return an error and verify that it stays in the part and the panel stays open.
5. Read the part with `--part` and `--cursor`. Compare with the panel. Try an unknown part and a wrong cursor.
   Expect `invalid_input` that names the field.
6. Read a part from a panel whose source tool has no `part` input. Expect "This panel has no parts."
7. Send a tab with `deferred: true`. Select it and verify a loading state, one `tab.select` event and then the
   blocks. Select two such tabs in quick succession and verify that the last one is shown.
8. Set `warnings`. Verify them in the structured read and as the first lines of the text.
9. Declare a tool with `operator` visibility. Verify that a panel action and the CLI can call it. Verify that an
   agent session does not list it and gets `tool_denied`.
10. Reopen a layout with `ext.spec-cycle.spec-cycle` selected. Verify that the session opens and other panels still work.

## SDK development loop

1. Run `compozy extension dev activity --watch` and confirm the generated manifest
   declares the live panel and its read-only source. Open Activity in an annotated
   session and read it from the CLI. Verify the first tree matches on both surfaces.
2. Change the example text while its panel is open. Verify that reload opens a
   view against the new generation and that both the open panel and the CLI read
   show the new text.

## Web host

Use the same test extension with two root tabs, an action with `confirm`, a
form and a block type that the host does not draw.

1. Open the annotated lead in the web app. Verify the head toggle after
   **Side chats**, its badge count and the attention mark. Press ⌘⌥P
   (Ctrl+Alt+P) and verify the panel opens at the manifest `default_size`.
2. Open Review. Verify the panel closes and Review keeps its diff mode. Reopen
   the panel, resize it and change the tab. Open the session in a second window
   and reload. Verify the same panel, width and tab in both windows.
3. Make the window narrower than 900 px. Verify the panel opens as a drawer and
   Escape closes it. Press Escape in the composer with the panel docked and
   verify the panel stays open.
4. Verify the unknown block shows its fallback or the placeholder, and that a
   block with bad data shows its own error while the other blocks stay live.
5. Run the confirmed action. Verify the host dialog and one request per press.
   Revoke the tool for the profile and verify the action reads unavailable with
   the reason. Change the binding and verify "This changed. Try again."
6. Set a badge with `open_once` on a session with an empty right region. Verify
   the panel opens one time and stays closed after you close it.
7. Stop the extension process. Verify the error band with Retry above the
   dimmed last tree, and that the transcript still accepts a prompt. Disable the
   extension and verify its toggle and panel go away.
8. Send a `list` block with a folded group, a nested child and a row detail.
   Bind rows to the member, a deleted session and a session of the other
   workspace. Verify the member row shows the live state word and model. Verify
   the program state word shows only as secondary text. Verify the deleted row
   reads "No longer exists" with no Open control. Verify the foreign row reads
   "Session unavailable" and shows no session data.
9. Send an `attention` block that binds the member and has one program item.
   Make the member ask a question and request an approval. Verify both show
   oldest first with the session controls, then the program item. Answer the
   question in the session transcript and verify it leaves the panel. Answer
   the approval in the panel and verify it leaves. When an answer fails, verify
   the item stays with the cause and its controls stay live for a retry.
10. Open a tab with a `feed` of more than 300 items and `unread_from`. Verify
    the list opens at the unread divider and only a window of rows mounts.
    Select **Load earlier** and verify the `range` event and that the rows in
    view stay in place. Select a citation to an item before the window and
    verify the list jumps to it, flashes it once and marks it. With reduced
    motion on, verify the mark shows with no flash. Scroll up, publish new items
    and verify the list stays in place and **Go to newest** shows the count.
    Verify a feed that does not overflow never shows **Go to newest**. Select a
    member chip and a kind, then open search and type a query. Verify the
    `filter` and `search` events, the marked query in the item bodies, the match
    count and "Nothing matches" with no result. Verify the feed spans the panel
    edge to edge, and that a 32 KiB item clamps and expands.
11. Add a `timeline` with `replay`, a `graph` with more than 16 nodes, a
    `media_strip` with two series and a `compare` block. Verify the timeline
    stays live until you press Play, and that Pause, a scrub or a preset stops
    it. Verify the graph uses the compact layout and shows avatars only in a
    narrow panel, with the name on hover. Open the Table view and verify it
    lists every edge with the canvas counts. Select an edge and verify the
    program receives a `focus` event with that pair.
12. In the media strip, turn on Compare and move the divider with the arrows,
    Home and End. Open an image at full size and step with Previous, Next and
    the arrow keys. Point one item at a remote URL and one at a missing asset.
    Verify the remote item shows a placeholder and makes no network request,
    and the missing asset shows the failure plate with Retry.
13. Send one block of each visualization kind (`stage_track`,
    `critical_path`, `budget_meter`, `dag`, `activity_log`, `lanes`,
    `branch_graph`, `conflict_matrix`, `findings`, `checks` and `run_transit`),
    each with a fallback. Verify the open request lists all eleven kinds and
    each block draws with its own component, not the fallback. Read the same
    tab headless and verify the text renders each visualization block once and
    skips its fallback. Give a `dag` node and a `run_transit` block a `link`.
    Verify the link only navigates.

13. Close a project session's panel and turn on **All projects**. Open the
    session there, then open, close and reopen the panel. Verify the content
    and selected tab return while **All projects** stays active. Repeat after
    opening a session from a different project. Verify the daemon still
    rejects a panel-open request that supplies a token issued for another
    workspace or profile, and the first open from the UI returns 201.
    Return to the project's desktop and close the panel. Re-register the
    desktop's current client ID through the window-manager registration API
    in the same workspace and profile, leaving the page running. Reopen the
    panel from the same page and verify that its first request returns 401
    and the automatic retry returns 201 without pressing Retry.
    Disconnect a panel stream without closing its view. Verify the daemon
    expires the unsubscribed view after its grace period. Keep another panel
    open with no updates for five minutes and invoke an action. Verify its
    displayed revision still admits the action on the first request.

The integrated Swarm journey runs with S26.


On the retained view, send a control event, then reload before the disconnect
grace expires. Verify the first new event is accepted and the saved tab asks
for the full tab payload. Pause a view DELETE, toggle the panel back open and
release the DELETE. Verify the new view stays open. Rotate the credential
while the panel remains open. Trigger a visibility event and verify that the
event route returns 403 with `error: "session_forbidden"`. Verify that the
client finishes registration and closes the previous view with the new credential.
Confirm that the panel reopens with a new view ID and a fresh event returns 202. Open the same session
in two split windows and open the panel in both. Switch tabs in both windows.
Verify each click sends one event and closing one panel leaves the other
window's stream and controls active. From All profiles, open the
session of another profile and verify that the panel identifies the profile
to switch to without sending a panel open with the active profile's token.

In a narrow extension panel, inspect long metric values, empty and error messages, and a long media caption. Submit a required field empty and verify its error is announced with the field, then correct it. Focus the composer, send once, and check the pending feedback. Keyboard through the member filters and read a long completed summary. Check that author names give way to entry numbers and timestamps.

In a panel without work views, tab past a two-line completion summary. Narrow the pane until the paragraph scrolls. Focus it, read to the last line with the keyboard and widen the pane until Tab skips it again.

## Remote computer host

Install the same test extension on an enabled remote computer and start the
annotated lead there. Use this computer as the controller.

1. Open the remote lead from **All computers**. Verify the head toggle shows
   the extension icon and badge, and the sidebar group row shows the extension
   icon and count.
2. Open the panel. Verify the panel list, open, events, stream, actions and
   asset requests go to `/c/{id}/api/...`, and the open returns 201 with no
   client attachment header.
3. Switch tabs and run the confirmed action. Verify each event returns 202 on
   the remote daemon and the tree updates from the remote stream.
4. Send an event or a close for the remote view from another remote device, or
   with a client attachment token of the remote daemon. Verify each returns 403
   `session_forbidden`.
5. Close the panel. Verify the remote daemon closes the view. Disconnect the
   stream without a close and verify the remote daemon expires the view after
   its grace period.

## Live connections

1. Open a panel through the computer bridge. Hide its tab and confirm that the panel stream closes.
2. Return to the tab. Confirm that the same panel opens with current rows and a fresh stream token.
3. Open a project panel from All projects. Check for a view frame on the WebSocket for that panel.
4. Replace the project attachment. Trigger a visibility event and verify that the new view receives a fresh frame.
