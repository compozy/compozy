# Talk to a session or run a command in another workspace or on another computer

Read `references/native-tools.md` and `references/tools-and-skills.md` first. Use the live tool descriptors.

## Select the destination

1. For remote work, call `compozy__computer_list`. Use a linked name or ID in `computer`. Omit it for local work.
2. Call `compozy__workspace_list` on that computer. Use the target project name or ID in `workspace`.
3. Call `compozy__session_list` with that destination. Copy the session ID into `session_id`.

For User scope, use `workspace: "@user"`. For another profile, use `profile` where the tool supports it.
With a known session ID, omit `workspace` for prompt, status, history, events or stop. Keep `computer` for remote calls.
Each call can select one remote computer. Put `computer` in the tool input.
Remote tools include `compozy__session_create`, `compozy__session_wait`, `compozy__session_clarify_answer`,
`compozy__session_continue`, `compozy__session_fork` and the agent instance tools.
Check the live descriptor for availability. Use `compozy__session_link` and `compozy__session_unlink` only locally.
A remote creator appears in `started_by` for the operator. Agent views show a hidden creator.
Stopping the creator leaves the remote session running. A local-only tool cannot forward a call.
For link setup, read `references/computers.md`. Never add a computer without authorization.

For automatic session creation, read `references/computers-placement.md`.

## Check your reach

- Full access (`approve-all`) permits reads and changes across projects, profiles and linked, enabled computers.
- At `approve-reads`, `approve-edits` or `auto`, use the native tool. The source asks before access to a new place.
- At `deny-all`, stay in your project or User scope.
- An effective `workspace_access: unrestricted` permits access without a reach question at any level. Tool approvals still apply.
- A folder list from a person or parent takes priority. Select one local workspace with a root inside the list.
- Respect creator limits, tool lists, device scopes and destination policy. Send changes outside a check-in to the main session.

A place is one project or User scope in one profile, an aggregate, or one computer.
The question identifies the agent, place and action. Only use decisions that the question offers.

| Decision        | Result                                                                 |
| --------------- | ---------------------------------------------------------------------- |
| `allow-once`    | Permit this call only.                                                 |
| `allow-session` | Permit this place for this session. Approve the displayed action once. |
| `allow-always`  | Remember an eligible local read for this agent, tool and scope.        |
| `reject-always` | Refuse pending and later calls to this place for this session.         |

A timeout refuses pending calls without a stored answer. The destination can refuse a call without another question.

## Request an answer

Read `references/native-tools-messaging.md`. Call `compozy__session_prompt` with the target ID and a fresh pair of IDs.

```json
{
  "computer": "studio",
  "session_id": "sess-9f21c04be7d3a610",
  "message": "Report the release checks.",
  "message_id": "release-1",
  "idempotency_key": "release-1",
  "notify_on_complete": true
}
```

Check acceptance and `prompt.reply_watch`. Keep the returned `prompt.message_id`. The remote computer assigns a different ID.
For a retry of the same request, reuse both original IDs. Never send again solely because an answer is late.
End the turn when only the answer remains. An interim wake leaves the watch active.
A remote question or approval request sends one interim wake while the turn is open.
Read `compozy__session_status` on that computer. Match the interaction ID and check that the request is still pending.
Use its `provider_request_id` as `request_id` in `compozy__session_clarify_answer` or `compozy__session_approve` when authorized.
Keep the same computer and session IDs. The watch still sends the final reply.
If the link closes after acceptance, the answer can wait for reconnection until the watch expires.

The target sees the sender session and computer. An agent interrupt becomes steer. Slash commands remain text.
An automatic reply works even if only the sender has a link to the destination.
For a manual text reply, use the sender address. Set `in_reply_to` to the message ID in the sender header.
If the receiver knows the sender computer, a verified text reply needs no reach question. Folder and tool limits still apply.
A device without a computer address cannot receive a direct prompt from here.
Use `compozy__session_messages` on the receiving computer for message, answer and file receipts. Receipts omit text.
Select a receiver workspace with `workspace` or request All projects with `scope: "all"`. Never combine them.
The default page has 100 items. Set `limit` from 1 to 500. A hidden sender has no identity fields.
The default interval is one hour. Use an RFC 3339 `since` within seven days. Continue with `next_cursor` as `cursor`.

Use the native tool for messages. In a managed shell, `compozy session prompt` with `--computer` sends as the session.
It refuses `--from-session none`. Local CLI messages also send as the session by default.

## Run a command and wait

Read `references/terminal.md` and `references/native-tools-monitors.md`. Call `compozy__terminal_exec` with separate arguments.

```json
{
  "computer": "studio",
  "workspace": "ws_studio_app",
  "command": "git",
  "args": ["status", "--short"]
}
```

Remote exec, open and list require `workspace`. Later terminal calls use the workspace of the terminal.
For `still_running`, call `compozy__monitor_create` with the same computer and the returned ID.

```json
{
  "kind": "terminal",
  "computer": "studio",
  "terminal_id": "term-0a1b2c3d4e5f",
  "description": "Wait for git status on studio"
}
```

Use `kind: "session"` and `target_session_ids` for session states. Create one monitor per computer.
The monitor stays local. A lost connection gives `unknown`, which never satisfies a condition.

## Resolve a refusal

A refusal does not confirm that a target session exists. Use the code and the reason.

| Code                                                        | Action                                                                                                                                            |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `tool_denied`, `tool_forward_denied`                        | Respect a rejection. For a folder limit, request an eligible session from the parent or operator. For Deny all, ask the operator about the level. |
| `computer_not_added`                                        | The account knows the computer. Use `compozy__computer_add` only with authorization.                                                              |
| `computer_not_found`                                        | Select a known name from `compozy__computer_list`.                                                                                                |
| `computer_offline`                                          | No message waits for delivery. Restore the link before a new send.                                                                                |
| `computer_response_timeout`                                 | Check delivery before a retry. A timeout does not prove failure.                                                                                  |
| `computer_update_required`                                  | Ask the operator to update the destination before a write.                                                                                        |
| `computer_connection_changed`                               | The source sent nothing. Check the link before a retry.                                                                                           |
| `remote_caller_stale`                                       | The source retries once after a target restart. Check the result.                                                                                 |
| `remote_caller_unavailable`                                 | Retry when identity verification is available.                                                                                                    |
| `remote_caller_invalid`, `remote_caller_override_forbidden` | Stop. Do not supply caller identity. Report a verification failure.                                                                               |
| `remote_scope_denied`                                       | Ask the operator to check the device scope on the destination.                                                                                    |
| `operator_only`                                             | Leave this action to the operator.                                                                                                                |
| `credential_remote_unsupported`                             | Run the session on the computer that needs the credential.                                                                                        |
| `tool_not_forwardable`                                      | Use the tool locally. Session links accept only the local computer.                                                                               |
| `tool_invalid_input`                                        | Supply the remote workspace for terminal calls. Separate monitor targets by computer.                                                             |
| `message_hop_limit`, `message_rate_limited`                 | Stop forwarding. Respect the message budget for this sender and target.                                                                           |
