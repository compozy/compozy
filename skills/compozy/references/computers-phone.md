# Phone App and Push

A phone is a device of kind `mobile`: one sign-in of the CompozyOS app on an iPhone or Android phone. The UI label is "Phone". Each sign-in enrolls a new device. A phone is never admin, holds only `sessions:operate`, and reaches a computer only through the hosted route.

- `compozy account devices list --json` returns an array with every device of the account and its `kind`. A phone shows `"kind": "mobile"`. The table shows `Phone`. Revoked devices are absent.
- `compozy remote devices list --json` and `GET /api/remote/devices` return `devices`, the devices this computer has seen. Each device has `kind` (from the security snapshot), and `platform` and `model` (from the account device list, empty when the cloud is unreachable). A phone that never connected to this computer is absent.
- `compozy remote devices scopes <phone> --set <scopes>` with any scope other than `sessions:operate` returns `403 scope_not_allowed_for_device_kind` and changes nothing. `--set ""` removes phone access on this computer only.
- `compozy remote devices revoke <phone>` revokes the phone on the account. This installation must be signed in as an admin device. The phone's connections close within 60 seconds and its push registration is deleted.

On this computer a phone reaches only the mobile operation set: session lists and reads, transcripts and streams, pending interactions, prompts, stop, mark seen, new sessions through `GET /api/mobile/session-options` (`workspace_id` lists the agents of that workspace) and `POST /api/sessions` with one of those agents, image attachments, approve and clarification answers, password requests, and session management. Other routes return `403 operation_not_allowed_for_device_kind`, `POST /api/tools/{id}/invoke` included, so phones cannot call native tools. A body field outside the route allowlist returns `403 field_not_allowed_for_device_kind`. A non-image upload returns `403 attachment_type_not_allowed_for_device_kind`. Without a fresh access confirmation from Compozy Cloud for 5 minutes, phone requests return `503 access_unconfirmed`. For a computer that did not report phone support, the cloud refuses the grant with `409 computer_update_required`. Update CompozyOS on that computer. An answer from a phone records `resolved_by` `device:<device_id>`. Read one request's stored outcome with `GET /api/workspaces/{ws}/sessions/{id}/interactions/{request_id}` (404 `interaction_not_found` after 24 hours).

Phone reads of a transcript, a turn history, or a session stream omit the bytes of inline images in tool output. The image block and its media type stay. Every other caller gets the bytes.

In a session list for a phone, `available_commands` and the lists of `lineage.permission_policy` are empty, and `runtime.acp_caps` is absent. The read of one session keeps `available_commands`. Every other caller gets the full rows, unless it sends `include_capabilities=false`.

Phone session management covers the default profile only. A phone can rename, pin, archive, fork, delete, move to Later, and label a session, edit, steer, and remove one queued message, select the runtime, and read changes, patches, and usage.

If a worktree is missing, the phone can return an idle session to the project folder after confirmation.
The phone sends `DELETE /api/workspaces/{ws}/sessions/{id}/worktree` with one nonempty `expected_worktree_id` query parameter and no body.
A changed binding stops the request. The phone cannot bind another worktree with `PUT`.
On an older computer, open the session there and select **Use project root** in the environment control.

These requests are refused:

| Phone request                                                                                              | Answer                                      |
| ---------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| `worktree-fork`, label definition edits, queue clear, files, terminals, settings, `/api/model-catalog/*`   | `403 operation_not_allowed_for_device_kind` |
| `runtime.acp_options`, `runtime` on a prompt, and the `profile`, `base`, or `reveal` query on these routes | `403 field_not_allowed_for_device_kind`     |
| A runtime change or reset that would drop an ACP option that limits permissions                            | `403 runtime_change_widens_permissions`     |
| A patch of a file that the current changes do not list                                                     | `409 changes_stale`                         |
| Management of a session in another profile                                                                 | `404`                                       |

A person can approve a password request on a phone after they set it up in **Settings → Password approvals** of the app. Each computer needs its own setup. The computer must report the capability `mobile_credentials.v1`. An older computer shows **Update CompozyOS on {computer}** in that screen. The phone signs the request that it shows with a hardware key that needs a biometric check. Changed biometrics, a sign-out, or a revoke end the setup, and the person must set up the phone again. A phone can also deny a request without a setup, list and revoke active access, and confirm another approval device. It cannot connect 1Password, list items, or read the history of uses. An agent cannot do the setup or the approval for the person.

`GET /api/mobile/runtime-options` lists the providers and models that a phone can select. With the same provider, a phone runtime change keeps the ACP options that the new model accepts. Another provider starts without them. CLI and desktop runtime changes replace the options as before.

A permission request or a question sends a push at once. When a visible client window holds the presence of the session, the push waits 30 seconds, and an answer in that time sends nothing.

For a password request, the computer sends an immediate `needs_you` alert only to eligible phones with an active approval key.
After 30 minutes without an answer, the computer sends one reminder for the same request.
If the relay stays unavailable for more than 10 minutes, the computer retries the reminder while the request remains open.
Both alerts carry the same `crq_` request ID. Read the card with `GET /api/credentials/requests/{id}`.
When the request closes, a silent `resolved` event clears the alert on linked phones, including phones with a revoked approval key.

## Agent notices

The relay uses `kind: notice` and a separate group for each session or day card.
A phone must enable `prefs.notices`. Check `remote.push.notices`, the phone preference and the computer mute before diagnosis.
The computer sends requests first. Only a deadline or an access failure bypasses quiet hours for a notice.
After 23 hours, the computer checks receipts and summarizes missing notices per phone and session.
A linked desktop or phone needs `sessions:operate` for `POST /api/workspaces/{workspace_id}/sessions/{session_id}/notices/seen`.
The request accepts only `notice_id`. A report receipt affects only the revision in that report.
Never submit a read receipt for the operator. A visible session alone does not indicate a read.

## Push status

`compozy remote status --json`, `GET /api/remote`, and `compozy__remote_status` return a `push` object: `enabled`, `preview`, `recipients` (phones notified now), `unattested` (phones without a valid push key attestation; they get the generic text), `backlog` (events held for retry), `last_event_at`, and `last_error` (`null` or `{code, message, at}`; `cloud_unreachable` means the computer retries for up to 10 minutes).

For `invalid_request`, check Cloud support for `expires_at`. Test pushes omit this field.
Check `push.last_error` after a real notification.

Config keys, global only, applied live: `remote.push.enabled` (default `true`), `remote.push.notices` (default `true`), and `remote.push.preview` (`full`, `title`, or `none`; default `full`). Use `compozy__config_set` to change these keys. Only the operator can use `compozy config set remote.push.enabled false` in the CLI. An invalid preview returns a validation error on `remote.push.preview`.

## Test push

Run `compozy remote push test [--device <id>] [--json]`, `POST /api/remote/push/test` with optional `device_id`, or `compozy__remote_push_test` with optional `device_id`. The call waits up to 10 seconds and returns `event_id` and one result per phone with `stage`:

- `queued`: the cloud holds it and no push service result arrived in 10 seconds.
- `provider_accepted`: APNs or FCM accepted it. This does not prove that the phone showed it.
- `provider_rejected`: APNs or FCM refused it. `provider_code` names the reason.
- `dropped`: not sent. `reason` is `not_eligible`, `device_revoked`, `not_registered`, `kind_disabled`, `computer_muted`, `not_same_account`, or `plan_required`.

`preview` is `encrypted`, or `generic` with `preview_reason` `no_attestation` or `preview_none`. The CLI exits 0 when at least one phone reached `provider_accepted`, and 1 otherwise.

| Error                | Status | Action                                                          |
| -------------------- | ------ | --------------------------------------------------------------- |
| `push_no_recipients` | 409    | Ask the operator to sign in on a phone and allow notifications. |
| `push_disabled`      | 409    | Operator command `compozy config set remote.push.enabled true`  |
| `push_route_off`     | 409    | `compozy remote cloud-route enable`                             |
| `access_unconfirmed` | 503    | Retry. Read `control_link` in `compozy remote status --json`.   |
| `device_not_found`   | 404    | List phones with `compozy remote devices list --json`.          |
| `cloud_unreachable`  | 502    | Retry later. Check `push.last_error`.                           |

Hooks observe `remote.push.sent` and `remote.push.failed` with `event_id`, `kind`, `profile_id`, `session_id`, `device_count`, `state`, and an optional `reason`. Neither payload holds notification text. Notification text is encrypted on the computer for each phone; never copy it into logs or tool results.
