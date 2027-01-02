---
id: RT-agent-reach-two-computers
area: RT
title: Give work to a session and run a command on a linked computer
persona: Ada
journey: J-operate-remote-computers
expected: The target records the remote caller. Its project, device scopes and policy control the operation.
entry_points: compozy__computer_list; compozy__workspace_list; compozy__session_create; compozy__terminal_exec; compozy__agent_instance_pause
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-operator; ET-workspace-access-mode-matrix; RT-remote-replies-and-monitors
---

1. Link A to B. Start an always-on main session on A at Full access. List workspaces on B.
2. Create a session on B with its workspace ID. Verify the destination ID and Started by on B.
3. Run `git status --short` on B with its workspace. Compare output, exit code and journal attribution on B.
4. Omit the workspace. Expect `tool_invalid_input`. Repeat with a restricted device and expect `remote_scope_denied`.
5. Pause and resume an eligible instance on B. Verify an agent cannot resume a budget pause.
6. Repeat a write from a check-in and from a session with explicit folder limits. Confirm both fail.
7. Try an older B without `agent_reach/1`. Verify a supported read works and a write returns `computer_update_required`.
8. Stop the creator on A. Confirm the session on B continues with its original limits.
9. Inspect the tool hooks on B. Confirm `remote_caller` identifies A without a sender key or device ID.
10. Attempt a patch to `remote_caller`. Verify the hook rejects the patch. Verify local calls omit the field.

CI coverage: Verify `TestNativeToolHookRemoteCaller`, `TestDispatchToolPreCallRemoteCaller` and `TestToolRemoteCallerPatches`. Go integration `TestDaemonComputerAgentCreator`, `TestDaemonComputerAgentTerminal`, `TestDaemonComputerAgentToolFamilies` and `TestDaemonComputerAgentCompatibility`.

## Evidence and limits — 2027-01-01

The computer distribution baseline (`qa/s0-link-walk.md`) used v0.8.23 on two connected Macs.
Both computers listed each other. A managed user session had Full access.
This walk did not cover a one-way link, an always-on session or the new distribution features.

- Step 1, project list only. B returned 22 projects. The same project name had different IDs on A and B.
- Step 2 remains untested. B created the session in the requested project. The caller could not inspect **Started by**.
- Step 3 passed. The command and terminal read returned the same 17 bytes. The journal identified the command, caller and exit code 0.
- Step 4, missing workspace only. The request returned `tool_invalid_input`. No terminal started.
- Step 8 passed for an unbound session. It kept its root, depth of 1 and budget of 20 children after the creator stopped.
- The walk did not cover active model output, restricted access or the other steps.
