---
id: ET-transcript-components
area: ET
title: Author and use an extension transcript component
persona: Ada
journey: J-extension-agent-authoring
expected: A bound extension tool can produce a validated component block that remains visible after reopening the session.
entry_points: `compozy extension init`; `compozy extension build`; `compozy extension validate`; `compozy extension components`; `compozy extension component render`
qa_status: untested
---

## Author a static renderer

1. Scaffold one extension with `transcript-component-ts` and one with `transcript-component-go`.
2. Install the TypeScript scaffold's dependencies and build and validate both extensions.
3. Confirm each generated manifest declares `transcript.component_provider`, a floor of 0.8.5
   or higher, the `issue_card` component with `args = ["id"]`, and its binding to `get_issue`.
4. Install and enable the TypeScript extension as `fixture`. Run
   `compozy extension components fixture --json`. Confirm `ext.fixture.issue_card` has
   `Ext_Fixture_IssueCard`, the full bound tool ID, and status `ok`.
5. Run `compozy extension component render ext.fixture.issue_card --props '{"id":"ENG-142"}' --json`.
   Confirm the result is a v1 card titled `ENG-142` with an `Open` badge and that the command
   creates no transcript entry. Repeat using the same props in `@issue.json` and compare the block.
6. Repeat with `{"id":142}`. Confirm exit code 1 and `component_props_invalid` with pointer
   `/id`. Disable `fixture` in the active profile and confirm the original request reports
   `component_extension_inactive`.
7. Re-enable the extension. Inspect it through `compozy__extensions_info` and confirm the compact
   entry contains the OpenUI name and status. Request the full view and verify the bound tool and
   argument order match the CLI.
8. With shell completion enabled, complete `compozy extension components fi` and
   `compozy extension component render ext.fixture.`. Confirm the suggestions include `fixture`
   and `ext.fixture.issue_card`, respectively.

The integrated QA walk owns verification of this scenario. IT-019 covers the Go scaffold
through the real extension runtime.

## Run a tool and reopen its transcript

1. Enable the TypeScript fixture for the session's profile. Start a session with hosted tools, then ask
   the agent to call the fixture's `get_issue` tool for `ENG-142`.
2. Confirm the tool completes with its usual output and the issue card shows `From Fixture`
   directly under the tool row while the turn runs. The tool row keeps its generic body behind
   its expand control. For a provider that omits the tool call ID, confirm the card appears as a
   standalone row in that turn.
3. After the turn settles, confirm the card stays visible below the "Worked for" fold line, with
   `from fixture.get_issue` in its header. Open the fold and confirm the tool row shows no second card.
4. Ask for three issues in one turn. Confirm three cards stay visible below the summary line in
   call order.
5. Reload the page, then reopen the session. Confirm the same cards are visible and the fixture
   records no new render. Repeat after disabling the extension.
6. Re-enable the fixture and repeat with a two-second render delay. Confirm the completed tool row
   shows a skeleton, then confirm one card replaces it. Repeat with a render delay above three
   seconds and confirm the skeleton is replaced by the notice "Couldn't show Fixture issue: the
   extension didn't respond in time."
7. Repeat with an unbound tool and with a bound tool that returns an error. Confirm both keep their
   ordinary transcript output and show no card or notice.

E2E-001 and E2E-005 (`web/e2e/__tests__/transcript-components.spec.ts`) cover the completed card,
reopen, and timeout notice against the acpmock lab. IT-001 covers the pending and final transcript
deltas with the delayed fixture renderer.

## Tool rows and inspectors

1. Compare running, completed, failed, `declined`, `timed_out` and canceled calls in the same session.
   Check each ToolCallRow icon, verb, target and accessible name. Expect a neutral Declined pill and a warning Timed out pill.
2. Inspect a row without details or errors. It stays static, with no chevron, expand button or empty keyboard stop.
3. Expand each detailed row with the keyboard. Compare the inspector with the call and result.

   | Call | Expected details |
   | --- | --- |
   | Command | Full command, exit code, stdout and stderr |
   | Edit | File path and diff with additions and deletions |
   | Search | Query and matching locations |
   | Native | Tool identity, arguments, result and any linked automatic approval |
   | MCP | Server, tool, arguments and result. The header includes the MCP pill. |

4. Toggle the raw payload. Compare input and output with the event data. Return to the specialized view.
   The extension card remains visible once. Copy the output and compare it with the original.
5. Expand a subagent with several child steps. Inspect the curved branches from `.session-rail` at narrow and wide widths.
   Each branch reaches its own child. Expanding an inspector preserves the connections without crossing text.
6. Switch from `en` to `pt-BR` and back during streaming and after reload.
   Check verbs, outcome pills, accessible names, summaries, permission audit headings and the internal reads disclosure.
   The author's `friendly_verb`, commands, paths and provider output stay unchanged.

## Compose an OpenUI fence

1. Enable the TypeScript fixture and start a fresh session with the default component catalog.
   Ask the agent to write an `openui` fence with a `Card`, a `Stat`, and
   `Ext_Fixture_IssueCard("ENG-142")`. Repeat with `session.component_catalog = false`
   and confirm the new session omits the catalog from its startup prompt.
2. Open the transcript in two windows. Confirm built-ins appear as the response streams and both
   windows replace the extension placeholder with the same issue card.
3. Disable the extension and reopen the original transcript. Confirm it still shows the saved card.
   In a fresh browser context, open a message with an unresolved fixture component. Confirm it
   shows "Fixture issue unavailable: the extension is disabled."
4. Re-enable the extension and stream a new message with 21 distinct extension placements
   spread across two fences. Confirm the first 20 resolve and the last shows the limit fallback.
5. In a linked computer's session, repeat the fence with the extension enabled on that computer.
   Confirm the rendered card belongs to that session and the resolve uses the link's
   `sessions:operate` scope.
6. Ask the agent to emit the exact fence below between two paragraphs. Confirm both paragraphs
   and the table remain visible after the turn ends and after you reopen the session.

   ```openui
   root = Card("Prepare the release", [steps])
   steps = Table(["Stage", "Status"], [["Review changes", "Done"], ["Prepare release", "Pending"]])
   ```

7. Open the OpenUI Fence **Render Failure** story. Confirm the source is visible inside the fence
   and the text before and after it stays visible.

E2E-002 covers positional tables and transcript replay in the acpmock lab. It also compares bar
positions in left-to-right and right-to-left tables. The shared UI tests cover exceptions in the
block renderer and in the fence host.

## Run actions from the issue card

1. Configure the fixture's tool policy to require approval. Open its issue card and select
   **Assign to me**. Confirm the usual approval dialog appears. Approve and wait for **Done**,
   then confirm the fixture recorded one assignment and the tool event shows operator attribution.
2. Select **Ask agent to fix**. Confirm the dialog shows
   `Investigate and fix ENG-142: Fix login redirect`. Cancel and confirm no message appears.
   Repeat and select **Send** while a turn is busy. Check the queued message text and the
   **via Fixture issue** label when it appears as an operator message.
3. Open the issue card's **Tasks** action and confirm the Tasks app opens. Copy the issue key
   and confirm the clipboard reads `ENG-142`.
4. Disable the extension in the session's profile. Return to the existing card and confirm the
   snapshot and its copy action remain available. The tool, navigation, and prompt buttons
   disappear. Re-enable the extension without the `sessions/prompt` grant and confirm the
   prompt action stays hidden.
5. Repeat a tool action on a linked computer. Confirm the action and its approval are processed
   on that computer under the link's `sessions:operate` scope.

IT-009–IT-012 and IT-024 cover backend authority and approval. E2E-003 owns browser confirmation
and attribution. The integrated QA walk verifies this scenario with a live provider.

## Watch a live component

1. Enable the TypeScript live fixture and render a card in a session. Reload with the card visible.
   Confirm the snapshot appears first, then the live indicator and the latest frame.
2. Trigger the card's handler and confirm the next frame appears without moving focus. Open the
   send confirmation, advance the frame, and confirm the old revision sends no message. Confirm
   the new text and check it appears in the transcript with component attribution.
3. Scroll the card out of view for at least 10 seconds. Scroll back and confirm the snapshot
   appears before a new live connection. With more than eight visible cards, confirm only the
   eight most recently visible have live sessions.
4. Make the fixture miss three handler acknowledgement budgets. Confirm the card shows its
   snapshot and **Live updates paused**, and that it does not reconnect while it stays visible.
   Reload the extension and confirm no notice appears. Scroll the card out of view for at least
   10 seconds and back, and confirm it reconnects.
5. Repeat on a linked computer with only `sessions:operate`. Confirm the handler updates the card.
   Disconnect the link, then restore it while the card remains visible. Confirm the snapshot
   appears quietly during the interruption and the live updates resume after reconnection.
6. Bind the test value `children` to a fixture that echoes it in its live card and a copy effect.
   Open the live card without a manual reload. Confirm the card
   opens with its child nodes and that the initial card, updated card, and clipboard show
   `[REDACTED]` in place of the echoed value. Reconnect and confirm the latest card still shows
   the redacted text.
7. Render a table with a numeric cell keyed `password`, a sparkline keyed `password_history`, and
   a chart with ordinary numeric values. Confirm both the live card and its saved snapshot show
   `[REDACTED]` in the password cell, omit the sparkline data, and keep the chart values intact.
8. Preview the step 6 fixture with `compozy extension component render` and with
   `POST /api/extensions/components/render`. Confirm both previews show `[REDACTED]` in place of
   the echoed value.

IT-013, IT-014, IT-027, IT-028, IT-031, and IT-032 cover the daemon and linked computer contracts.
During the integrated walk, open a globally installed live fixture from a workspace in both the
default and an additional profile. Check that a declarative action introduced in a new frame
appears and can run at that revision. Append a 101st table row, then reconnect and confirm both
views show 100 rows and one overflow row at the same revision.
`TestTranscriptComponentLive` covers bound-secret redaction in HTTP and UDS open responses and
in streamed and replayed frames.

E2E-004 covers the visible card and circuit-breaker notice with
`internal/components/testdata/live-run-fixture.ts`.

### Inline code next to punctuation

1. Open the Markdown Inline Punctuation story in both themes at narrow and wide widths.
2. Check the parentheses around both test suites, the period after the selector, and the colon after the version.
3. Compare normal and compact prose. Each code background stays legible. No extra space separates punctuation from the code.

### Public images without CORS headers

1. Open a browser session and the same transcript in Electron.
2. Render an OpenUI Image node with a public HTTPS PNG. Select a host without a CORS policy.
3. Check that both clients display the image. The browser must request only the local daemon.
4. Check the host request and any redirect. Neither request must include cookies, credentials, or a referrer.
5. Try a non-HTTPS URL, an unavailable image, a private address, an HTML response, and an image larger than 10 MiB.
6. Check that each invalid image leaves the other content visible. Verify that the client never requests the rejected URL directly.
7. Stop reading a large response on a local connection. After the deadline, verify another request can use the same slot.
8. Keep metadata, table, and timeline avatars below the viewport. Verify that each request starts when its avatar becomes visible.
9. Change an image from A to B and back to A before B loads. Fail the last request.
10. Verify that no revoked image appears. The avatar keeps its initials. The image keeps its alternative text.
11. Request an image with an app token. Test no Origin, the daemon origin and an allowed app origin.
12. Confirm that all three requests return 403 before an outbound request starts. Verify that the local renderer still works.

## Live connections

1. Open five live cards in a hosted session. Confirm that each WebSocket has a separate ticket.
2. Send a prompt. Confirm that the controls remain available and a reconnect uses a new ticket.

## Component beside a large tool result

1. Return a result larger than 4 KiB with a bound component. Reload the session.
2. Confirm that the component stays visible before the tool row loads its result.
3. Open the row. Check that the result appears and the component occurs only once.
4. Repeat the [detail checks](ET-transcript-tool-details-on-demand.md) for Copy and Find.
