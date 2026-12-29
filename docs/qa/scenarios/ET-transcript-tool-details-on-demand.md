---
id: ET-transcript-tool-details-on-demand
area: ET
title: Load large tool results on demand
persona: Théo
journey: J-14
expected: Closed rows show their facts. Open, Copy and Find read the complete result of the selected call.
entry_points: Web session window, transcript page and stream
qa_status: untested
overlaps: ET-web-session-transcript-calm-grammar, ET-transcript-components
---

## Inspect a large result

1. Open a session with an edit, a failed command and an image. Use results larger than 4 KiB.
2. Reload the session URL. Confirm that the first transcript page and stream both request `tool_details=reference` and `tool_images=reference`.
3. Expand the turn. Check each verb, target, status, line count, exit code and image against the inline page.
4. Check that the client made no request for tool details.
5. Delay the edit response. Open the edit. Check that the text above it stays in position.
6. After 150 ms, check the accessible name **Loading tool details…**.
7. Fail the request. Check **Couldn't load tool details** and **Retry**. Keep the original status of the call.
8. Switch to Portuguese. Check the error and **Tentar novamente** in the same open row.
9. Restore the connection. Select **Tentar novamente**. Compare the diff with the complete edit.
10. Close the row. Open it again. Confirm that the client makes no second successful request.
11. Check both themes at widths of 320 and 2560 pixels. Inspect the screenshots for clipped text.

## One tool in a running turn

1. Open a large result while the agent continues to write text in the same message.
2. Delay the detail response until the next text update. Check that the result still opens.
3. Keep the card open for three more updates. Expect one request, one body and a stable scroll position.
4. Update that specific tool. Confirm that the next read uses the new part revision.
5. Repeat with Copy and Find. A late result from an older tool revision must never replace the current content.

## Copy, Find and identity

1. Copy a closed result. During the request, check that the button is busy and disabled.
2. Compare the clipboard with the complete input and output. Check that the row stays closed.
3. Search for a word that occurs only in the command output. Select that match.
4. Check that the command opens and the selected word has a mark.
5. Delay the first result. Select another match. Release the first result. Only the second match should scroll into view.
6. Fail a request. Check that **Next** and **Previous** still work.
7. During a request, switch computers or profiles. Repeat after a rewind. Check the screen and clipboard for obsolete text.
8. Repeat with identical session and tool IDs on two computers. Compare the contents with each computer's result.

## Inline results

1. Open a small result, a running command, a session message and a subagent. Check that each uses its inline content.
2. Repeat with an older daemon and with inherited history from a fork, a continuation and a move.
3. Confirm that the client makes no request for details. Check that a running command continues to show new output.
