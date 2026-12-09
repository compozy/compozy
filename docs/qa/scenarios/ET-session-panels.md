---
id: ET-session-panels
area: ET
title: Read and open an extension session panel
persona: Bruno
expected: An enabled panel follows its session annotation and resolves through the CLI, native tools, HTTP and UDS. Only the owning workspace and profile can reach the panel and its bound rows.
entry_points: compozy session panel, compozy__session_panel_list, compozy__session_panel_read, session panel routes
qa_status: untested
---

## Fixture

Install a programmable test extension with a `resources.session_panels` entry
and a read-only source tool. Use the Go activity panel from the extension guide
for SDK build and reload coverage. Configure an annotated lead and member in the test
workspace. Add another workspace and profile with sessions whose IDs the fixture
can use to exercise unavailable bound rows.

## Walk

1. Confirm that the extension's `panels/badge` permission appears under Panels in consent.
   Set an attention badge through `panels/badge`. List panels from HTTP, UDS, the CLI
   and the native tool. Verify the badge, health and owning extension.
   Check that unannotated sessions and inactive contributions yield empty lists.
2. Read the panel with `tab`, `after` and `limit`. Compare the first and next
   collection windows and their text rendering. Check that the daemon fills
   the local member's live facts. A foreign bound row appears unavailable.
3. Open with a valid client attachment token. Verify the daemon-stamped session,
   the first frame and revision, and the stream token. Try an incorrect token,
   an incompatible protocol version, and a target in a different workspace.
4. Publish patches and collection frames. Check that an invalid update leaves
   the last valid tree available. Overflow a slow subscriber with `resync`
   enabled and recover its snapshot through the shared view protocol.
5. Read a revision containing a destructive action and change the provider's
   latest binding. Confirm and invoke the older action. Check the original
   input, human caller and session subject in the provider. Retry with the same
   idempotency key and verify the first result is reused. Try an undeclared
   field, a stale revision and a request without confirmation.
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

## SDK development loop

1. Run `compozy extension dev activity --watch` and confirm the generated manifest
   declares the live panel and its read-only source. Open Activity in an annotated
   session and read it from the CLI. Verify the first tree matches on both surfaces.
2. Change the example text while its panel is open. Verify that reload opens a
   view against the new generation and that both the open panel and the CLI read
   show the new text.

Browser host and integrated Swarm journeys run with S19 and S26, respectively.
