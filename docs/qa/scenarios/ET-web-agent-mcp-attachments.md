---
id: ET-web-agent-mcp-attachments
area: ET
title: Attach configured and new MCP servers from an agent's Tools sheet
persona: Dora
journey: J-31
expected: Editable agents pick configured servers from a searchable checklist (attached by name) or add new connections through the shared MCP editor. Attachments write only the agent sidecar. Removals update both sources. Saves preserve unrelated entries, keep allowed tools unchanged, and store credentials in Vault. Removed configured targets show Broken reference. Package-owned agents are read-only.
entry_points: Agents → agent profile → Tools → MCP servers → Add MCP server
qa_status: pass
bug_ids: ""
fix_status: fixed
retest_status: verified
fix_commits: ""
evidence: docs/qa/reports/2026-11-05-agent-mcp-attachments.md
last_report: docs/qa/reports/2026-11-05-agent-mcp-attachments.md
overlaps: MS-web-agent-permissions, MS-web-mcp-editor-simple-advanced
---

1. Bootstrap an isolated targeted API/CLI/Web lab. Create an editable agent with an existing frontmatter server and configure a manual MCP server.
2. Open its Tools sheet and choose Add MCP server. The "Tools for <agent>" checklist lists your configured servers with a plain source line and either their tool count or Needs sign-in; saved servers are checked. On older daemons their checkboxes stay disabled. Search narrows the list and says plainly when nothing matches. Check the configured server, confirm the primary reads "Save · N servers", Save the dialog, then Save the agent. Reload and verify the attachment through `agent info -o json` and the HTTP read. The sidecar stores only `{ "reference": true }` under that name. Allowed tools and the old server remain unchanged.
3. Reopen the checklist: the staged server is checked; uncheck it and Save, and confirm it leaves the pending list without a write. Then add a new HTTP server through Add a new server (Cancel in the editor returns to the checklist with its checks intact). Enter a header credential and Save. Reload; verify the server remains attached, the header value exists only in Vault, and agent files and public read responses do not contain plaintext credentials or Vault refs.
4. Change the configured server's endpoint. The attachment follows the current definition. Remove that server and reload: Broken reference is visible; the agent never launches a stale copied definition.
5. Add a stdio server with a Vault environment binding. Verify persistence through CLI and HTTP; repeat an unrelated Tools edit and confirm existing attachments and bindings survive.
6. Open a package/extension-owned agent. The MCP list is visible and the add action is absent; a crafted write is rejected by the existing package ownership boundary.
7. Add two HTTP header rows that differ only in letter case or surrounding whitespace. Add stays disabled until a duplicate is removed. Use the row-specific `Remove header 2` control and confirm the first credential stays intact. Reserved or forbidden credential headers (`Content-Type`, `mcp-*`, `Cookie`, `proxy-authorization`, `set-cookie`) are rejected per row; enabling OAuth rejects manual Authorization until corrected. Reject invalid header names before staging. Leave an HTTP header incomplete, switch to stdio, supply its command, and verify that hidden HTTP rows do not block Save.
8. Attempt to attach private, other-workspace or daemon-owned Vault refs to a new agent-local connection: reject them; configured name references and explicitly shared refs remain supported. Managed HTTP/UDS callers must use references rather than plaintext credential values. Invalid header values and overlapping ref/value names are rejected before Vault writes.
9. Submit two concurrent Saves with the same digest: exactly one succeeds; the stale request conflicts without losing the winning addition.
10. Use a stale digest to add a server. The request conflicts without changing files or Vault. Discard an unsaved connection and confirm no Vault write took place. Reopen Add and confirm the canceled dialog did not retain its mode, draft or credential rows.

11. Uncheck a saved server and remove a broken reference. Discard the changes. Verify both entries remain.
12. Repeat and save. Verify the servers disappear from both files. Check that Vault retains their credentials.
13. Run `compozy agent update <name> --remove-mcp-server <server>` for a frontmatter server. Verify the next session omits it.
14. In a disposable fixture, fail catalog publication during a removal. Check both files and the previous Vault credentials.
15. Retry with the original digest. Verify the removal succeeds after catalog recovery.
16. Repeat the failure with an external sidecar edit. Verify the handler preserves the edit and reports the conflict.
17. Fail catalog reconciliation after the file recovery. Check that each credential in the last published catalog remains available.
18. Save an external edit before the sidecar write fails. Verify recovery preserves the edit and reports the conflict.
19. If the recovery target changes again, check the reported recovery file. Keep both versions until you compare them.
20. Keep a writable descriptor open on the published file during recovery. Write through it after recovery finishes.
21. Confirm the reported `.compozy-agent-recovery-*` file contains the late write. Verify the active configuration remains unchanged.
22. Close the descriptor. Compare both versions. Repeat a successful update and confirm it creates no additional recovery files.
23. Remove a server from one source. Verify only that file has a private `.compozy-agent-before-removal-*` original in the agent directory.
24. Write through a descriptor opened before removal. Confirm the hidden original contains the edit and the active server remains detached.
25. Save a competing version at the vacant name during removal. Expect a conflict. Verify both versions remain available.
26. Repeat for the other source. Check that ordinary edits and new agents create no pre-removal files.
27. Interrupt removal after the active file moves. Restart the daemon. Confirm discovery restores the missing file and its servers.
28. Repeat during rollback. Check both scopes and both files. Verify recovery removes the private `.compozy-agent-pending-*.txn` record.
29. Save a competing version before restart. Confirm discovery preserves that save. Delete it and confirm historical files never restore it.
30. Break the capability catalog after approval and before the agent reload. Verify the response preserves the read error.
31. Repair the catalog before reconciliation. Verify both attachments return, then retry with the original digest.
32. Remove only a sidecar server. Edit `AGENT.md` before catalog publication fails.
33. Verify the conflict preserves the edit and keeps the server detached.
34. Remove only a frontmatter server. Repeat with an edited sidecar, then with a new sidecar.

Adjacent canary: change an allowed-tool entry and confirm it still saves independently of MCP attachments.

Inspect a server with long synthetic environment key names at 320px. Verify the keys wrap within the
row, any pending removal action stays reachable, and the panel displays no values.
