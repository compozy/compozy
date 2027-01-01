# Remote Computers

## Compozy Cloud

`https://cloud.compozy.com` serves the Remote Computers control plane. Agent sessions and their data stay on their computers.

## Use a linked computer from the controller

- Discover linked computers with `compozy computer available --json`, add one with `compozy computer add account <id>`, and inspect routes with `compozy computer status <name|id> --json`.
- Target a computer through the local Unix socket with `compozy session list --computer <name|id> --json`. Select the local daemon with `--computer local`.
- A command that uses only the files or the installation of this computer refuses the name of another computer with `flag_not_applicable` and exit code 2. Examples: `config` (except `config reload` and `config apply-history`), `credential`, `skill create`, `provider auth login`, `provider inspect`, `vault key`, `extension build`, `open`, `version`, `whoami`, `daemon`, `account`, and `computer`. To change the configuration of another computer, run `compozy config` in a terminal on that computer.
- Send a prompt with `compozy session prompt <session_id> --computer <name|id> "<message>"`. The host acknowledges acceptance and continues the turn after the controller disconnects. Read the reply with `compozy session history <session_id> --computer <name|id> --json`. Use `-o jsonl` on the prompt command to follow the live stream.
- Use `GET /api/computers` for the registry and `GET /api/computers/stream` for `computer.changed`. The stream accepts SSE or a WebSocket upgrade. Each text message holds one complete SSE frame. Reconnect with `Last-Event-ID`, `last_event_id` or `after_sequence`; refetch after `stream_reset`.
- Forward an operator API call through `/c/{computer_id}/api/…` on local HTTP or UDS. The registry and event cursors belong to the active account. The controller injects the remote proof, rejects requests carrying claim tokens, and refuses to chain through another controller.
- Use the target's operator routes for files, Changes, worktrees, Loops, the scheduler, settings, extensions, provider status, and Vault metadata. The target returns `remote_scope_denied` with the required scope in `details.scope`. With only `sessions:operate`, read the agents for Continue and the main sessions of the always-on agents from `GET /api/sessions/agent-choices` (`workspace`, `profile`). It has no instructions, environment, MCP servers, or permission data. `GET /api/agents` and `GET /api/agent-instances` need `settings:write`. Open and attach to a terminal with the target workspace and `terminal:operate`. Reconnect a live terminal with a fresh attach ticket and its last output cursor.
- To run a Loop on a remote computer, start it through `/c/{computer_id}/api/workspaces/{workspace_id}/loops/{name}/run` and inspect its execution attempts through `/c/{computer_id}/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions`.
- A tool descriptor's `remote_scope` is the scope required for a remote operator invocation. Send `workspace_id` to select a target workspace. The destination applies its operator policy. Supplying `session_id`, `agent_name`, `turn_id`, or `approval_token` returns `remote_caller_override_forbidden`.
- The controller bridge accepts local operators. It returns `app_token_route_forbidden` for app tokens and `agent_scope_denied` for identified agent callers. The controller renews the device credential five minutes before expiry on the current tunnel.
- Account, controller registry, agent-kernel, and computer link and unlink routes return `route_not_remote` through a tunnel. A second bridge hop returns `remote_bridge_not_transitive`.
- The controller checks an open tunnel at regular intervals and keeps it through one slow answer. It closes the tunnel after two missed checks in a row when the computer has another route, and after three when it has one. After a loss it tries again each second for 30 seconds, then less often, up to one time each minute. `compozy computer status <name|id> --json` gives the current state. Do not remove and add a computer to reconnect it.
- A bridged request returns `computer_offline` only when the tunnel is closed. On an open tunnel, a timed-out request returns `computer_response_timeout` and another failure returns `computer_request_failed`. A prompt can wait up to 5 minutes and 15 seconds while the target starts the agent runtime. A session wait permits up to 30 minutes plus 15 seconds for the reply. Tools, session starts, archive actions and transcript reads also use the prompt limit of 5 minutes and 15 seconds. The caller can set a shorter deadline.
- `compozy computer rename <name|id> <new-name>` renames an added computer on the account first and then here, through `PATCH /api/computers/{id}` with `name`. If Cloud refuses, the local name stays as it was. `compozy computer rename local <new-name>` renames this computer instead. Names are 1 to 128 bytes without control characters, and `local` is reserved.
- `compozy computer remove <name|id>` removes the local entry. `--unlink` also frees the account slot. Use `compozy computer routes <name|id> remove <kind:address>` to remove a learned address.

Use `compozy__computer_list` for the registry and local execution settings. Pass `id` to `compozy__computer_status` and `compozy__computer_remove`. Add a linked computer with `compozy__computer_add` using `{"kind":"account","id":"<id>"}`. Rename one with `compozy__computer_rename` using `{"id":"<name|id>","name":"<new name>"}`; `id` `local` renames this computer.

The Web shows linked computers in separate List sections or Kanban bands by default. The operator
can combine computers in one view or scope a window to one computer. Each folder belongs to one computer.

Read `references/agent-reach.md` to message a session or run a command in another project or on a linked computer.

Call native tools with a declared `remote_scope` using an optional `computer` name or ID. `compozy__session_list` with `{"computer":"devbox"}` lists sessions in User on the destination. Supply the destination's workspace name or ID in `workspace` to list a project. The source session policy, pre-call hooks and approvals apply before the destination checks the device's scopes and its own operator policy. The result is the destination's result and `_meta.computer_id` identifies where it ran. A session confined to workspace paths receives `tool_forward_denied`. Session-bound Goal reports and controller-local tools return `tool_not_forwardable` when given `computer`.

## Move a session to another computer

The controller moves a running session, with its conversation and code, between any two linked
computers, including back to this computer: `compozy session move-to-computer <session> --to <name|id|local>`
(`--computer` selects a remote source). It needs Compozy Pro, `session_move/1` in each computer's
`GET /api/status/identity` `capabilities`, a connected target with `local_run_agents` on, and the
source's `signing_jwk` and `signing_kid` in the account computer list
(`move_source_key_unavailable` otherwise). Moving a session whose permission policy contains
extra-directory grants additionally requires the target to advertise `session_move/2`; older
targets refuse with `move_unsupported_version` instead of storing the portable `add-dir:` token. The controller's device needs `sessions:operate`,
`terminal:operate` and `files:write` on the source and `sessions:operate` and `files:write` on the
target (`move_scope_missing`). A browser on a hosted route can read move status only. Agents
propose with `compozy__session_computer_move_propose` and never start a move. Flow, states and
errors: `references/runtime-operations-rewind-fork-move.md` "Continue on another computer".

## Automatic session placement

Run `compozy computer placement --workspace <name|id>`. A preview reserves no slot.
Auto chooses the highest preference with a free slot. Ties favor this computer, then the lowest occupied share.
When all candidates are full, Auto uses normal admission here or on the candidate with the lowest share.
Auto skips a linked computer without `placement/1` or without a capacity response in two seconds.

Send the same profile, project, agent, runtime and worktree options to the preview and create routes.
Read `reason`, optional `cause` and `message` in the preview and in `session.placement`.
For `new_worktree`, the selected computer fetches origin. A failed fetch uses the last fetched default branch and returns a warning.
After `session_create_unconfirmed`, repeat the create with the same `idempotency_key` within ten minutes. A daemon restart ends this guarantee.
Without a key, inspect existing sessions before another attempt. An invalid reservation returns `403 invalid_reservation`.

- Read `GET /api/host/resources` locally or through a computer's bridge. It reports CPUs, load, memory, sample time, agent slots, battery use, and free disk bytes.
- New linked computers start at **Manual only**. This computer defaults to **Normal**. Existing preferences stay the same.
- Use `POST /api/host/capacity` as the local operator or a linked controller with `sessions:operate`. Supply the repository key and runtime requirements.
- A linked controller with `sessions:operate` can reserve a slot with `POST /api/host/reservations`. Reuse the same `request_id` on retry.
- Pass `reservation_id` to session creation within 60 seconds. The same device can release an unused slot with `DELETE /api/host/reservations/{id}`.
- Phones cannot read capacity or reserve slots.
- Update Auto and local execution with `PATCH /api/computers/local`. The local settings also appear in `GET /api/computers`. Add a remote computer before turning off local execution. `local_execution_disabled` blocks new local sessions, Loop runs, and automation runs. Existing records remain readable.
- Set weights on `/api/computers/local` or `/api/computers/{id}` with `load_balancing_weight`. Prefer is `100`, Normal is `50`, Less often is `25`, and Manual only is `0`.
- Preview Auto with `POST /api/computers/placement`, using the draft workspace in `workspace` and its computer in `project_computer_id` if it belongs to a linked computer. With `computer` set to `auto`, `POST /api/sessions` selects the matching repository workspace again and returns the chosen `computer_id`. `no_eligible_computer` means the draft cannot be placed.
- A computer with a live route remains eligible for Auto when an SSH service warning sets its display status to `needs_attention`.

| Endpoint                                       | Purpose                                               |
| ---------------------------------------------- | ----------------------------------------------------- |
| `GET /healthz`                                 | Check replica readiness                               |
| `GET /v1/jwks` or `GET /.well-known/jwks.json` | Read the cloud's public Ed25519 verification keys     |
| `GET /v1/gate-policy`                          | Fetch the signed sign-in policy in compact JWS format |

Treat key IDs in the cloud JWKS `retired` list as revoked. A computer closes remote sessions minted with a retired key. Verify the gate policy signature against the cloud JWKS. A grace policy applies only before its `until` deadline. For `429 rate_limited` and `503 cloud_unavailable`, honor the `Retry-After` header.

## Set up an SSH computer

Run `compozy computer add ssh <host> --json` to start a setup and get its ID. An operator can use the interactive CLI to confirm a host key, or pass a separately verified fingerprint with `--trust-host-fingerprint`. Read host suggestions from `GET /api/computers/ssh-hosts`.

Inspect `compozy computer setup status <setup_id> --json` or long-poll `GET /api/computers/setups/{setup_id}?wait_ms=30000`. A `trust_host` prompt contains only the host and its fingerprint. For `needs_operator_secret`, direct the operator to the app or `compozy computer setup answer <setup_id>` from a TTY. The operator's password or code goes directly to SSH.

Start SSH setup with `compozy__computer_add` using `kind` set to `ssh` and `host` set to the host. Follow progress with `compozy__computer_setup_status` and `wait_ms` up to `30000`. Use `compozy__computer_setup_answer` with `setup_id` and `accept` to relay the operator's host-key decision. Enter SSH secrets through the app or the CLI.

If step `service` reports `service_daemon_conflict`, ask the operator to quit the desktop app on the SSH host.
If the daemon still runs, ask the operator to run `compozy daemon stop` on that host.
Then repeat the add command to resume setup.

Use `compozy__computer_setup_cancel` with `setup_id` on the controller where setup started. The CLI `compozy computer setup cancel <setup_id>` and the local DELETE route also release the slot. The tool requires approval in `approve-edits` and `auto` because cancellation ends the setup permanently. `computer_setup_linked` means the host already has a link. Manage it through the computer registry. Repeat the add command to resume an interrupted setup. Use `compozy computer update <name|id>` for a managed SSH upgrade.

The code `ssh_auth_failed` on an offline computer means that SSH refused the sign-in without a prompt. Ask the operator to load an SSH key in the agent and run `compozy computer enable <name|id>`. As an alternative, ask the operator to run `compozy computer update <name|id>` from a TTY and enter the password again. When the computer already runs the release, the update only connects again and the sessions there continue.

## Local account

Use `compozy account login` to sign in through the browser. Show the activation URL and code to the operator and let them approve the grant. Use `compozy account status --json` or `compozy__account_status` to read the account, plan usage, and current device. Use `compozy account logout` to end the session on this computer. `compozy account upgrade --annual` opens annual checkout when billing is available.

Release builds report a local gate of `enforced`, `grace`, or `off` in `GET /api/account`. If an operator action returns `sign_in_required`, direct the operator to `compozy account login`. During grace, local work can start until the reported deadline. Computers, devices and billing still require an account. For a linked host, sign out with `compozy account logout --unlink`.

Use `compozy status --json` to check the local daemon while signed out.

A device is a `dev_…` sign-in identity on the account, separate from a computer. List devices with `compozy account devices list --json`, `compozy__account_device_list`, or `GET /api/account/devices`. Rename one with `compozy account devices rename <device-id> <name>`, `compozy__account_device_rename`, or `PATCH /api/account/devices/{id}` with `name`. A member device can rename only itself; an admin device can rename any device. Renaming a device never renames a computer, and it does not change the security epoch.

On CI, provide a named account token through the launcher's `COMPOZY_ACCOUNT_TOKEN` secret every time the daemon starts. The daemon keeps the token in memory for its own lifetime. Operators create one with `compozy account token create --name ci`. Keep its one-time value out of logs and tool results. The only cloud endpoint that accepts it is `POST /v1/account-tokens/exchange`. Remote and billing operations return `account_token_local_only`.

Local HTTP and UDS expose the same `/api/account` routes for sign-in, status, devices, approvals, and billing. Subscribe to `GET /api/account/sign-in/events` before starting a login. It carries attempt progress and state without account details. Follow `GET /api/account/stream` after sign-in. On `stream_reset`, read current status and approvals before following changes again.

Use `POST /api/account/checkout` with `{"interval":"year"}` or `{"interval":"month"}` and give the operator its Stripe URL. Follow `account.changed` for `plan` and `payment_issue`, including when remote access is off. `POST /api/account/billing-portal` returns the URL for payment methods, interval changes, and renewal cancellation. Use `GET /api/account` for the current subscription and `refund_eligible_until`.

A cloud outage leaves an existing sign-in intact. Retry account actions after the response's `Retry-After` when present. The account tool and routes are local to the installation.

Pass `marketing_opt_in: true` in `POST /api/account/login` only when the operator explicitly opted in. Use `PATCH /api/account` with `marketing_opt_in` for settings changes. `GET /api/account` lists seven days of `recent_sign_ins`. `POST /api/account/sign-in-notices/dismiss` clears them for the current installation.

On an admin device, `DELETE /api/account` takes `confirm_email` and returns `202` with `state: "deleting"`, `subscription_cancelled`, and `refund`. It signs out the installation. The cloud cancels Pro and applies the refund rule before removing linked computers and account data. During suspension, account operations return `account_suspended` and cloud credential checks return `reauth_required` with that reason.

## Cloud sign-in

Start a device grant with `POST /v1/device-flow`. Show the operator the returned user code and `verification_uri_complete`. The operator compares the code with `/activate` and completes Google or GitHub sign-in in the browser. Poll `POST /v1/device-flow/token` at the returned interval. Add five seconds on `slow_down`, and stop on `access_denied` or `expired_token`. Cancel a superseded attempt with `DELETE /v1/device-flow/{device_code}`.

Enroll with `POST /v1/devices/enroll` using the single-use enrollment token and a DPoP proof from the per-account device key. `POST /v1/session/refresh` rotates the refresh credential. `POST /v1/session/logout` revokes that session and keeps its enrolled device. Keep device codes, enrollment and refresh credentials, and OAuth callback URLs out of tool results and logs.

Use the Google activation page's **Recover admin access** action after losing the last active admin device. The provider must verify a fresh sign-in.

## Cloud account and computer access

- `GET /v1/devices` lists the account's devices with `kind` (`desktop`, `cli`, `browser`, or `mobile`). A `mobile` device reaches only the cloud mobile operation set and gets `403 operation_not_allowed_for_device_kind` elsewhere. An admin can promote or demote another device, edit its scopes, or revoke it with the device routes. Each trust change increments the account's security epoch. `PATCH /v1/devices/{id}` with `name` renames a device without an epoch change; members may rename only their own device.
- `PATCH /v1/computers/{id}` with `name` renames a computer through device auth or the computer's key proof. The hosted hostname does not change.
- `GET /v1/computers` lists the account's linked computers. Use `POST /v1/computers/reservations` to reserve a slot before SSH setup. On resume, send `previous_reservation_id` again. Release the reservation when setup is cancelled. A link token can be redeemed again by the same computer key to recover the original link result.
- Request a fresh grant for each connection attempt at `POST /v1/computers/{id}/grants` with the route kind. Use the bound device key. Free grants cover `direct` and `ssh`. Compozy Pro also covers `cloud`.
- Follow `GET /v1/account/events` for device, computer, plan, and approval changes. After a reconnect, read the current state. A decision accepted for delivery can be checked at `GET /v1/approvals/{id}` until the computer provides its `applied_result`.
- When Pro ends, the account keeps its most recently used enabled computer on direct or SSH. Hosted access is gated at once and the hostname is retained for seven days. The owning account can buy Pro at `https://cloud.compozy.com/billing/upgrade?hostname=<host>` and return to the hosted URL.

Keep link tokens, grants, computer key proofs and private keys out of logs and tool results.

## This computer

Use `compozy remote link` to link this computer and enable remote access.
If sign-in is necessary, direct the operator to the activation URL and code from the command.
SSH setup supplies the single-use link token to `compozy remote link --token-stdin`.

In **Settings → Computers**, **Remote access** links an unlinked computer through the local daemon.
If the app displays a verification code, the operator must complete sign-in in the browser.
If the sign-in gate interrupts the link, sign in to the same account to resume it.
The move dialog offers **Link this computer** and states that it enables remote access.
After the link succeeds, the dialog runs preflight again. Select **Try again** if that read fails.

Read status with `compozy remote status --json` or `compozy__remote_status`. The tool is local to this computer and has no remote scope. Rename this computer with `compozy computer rename local <new-name>` or `PATCH /api/remote` with `name`. The host renames itself on Cloud with its computer key, keeps the name across restarts, and serves it in its descriptor right away. It must be linked; otherwise the call returns `remote_not_linked`. `GET /api/remote` reports the effective `name`: the custom name, or the hostname before any rename. The hosted route address does not change. Use `compozy remote disable` to close the listeners and keep the account link, `compozy remote enable` to reopen them, and `compozy remote unlink` to remove the account link and directory entry. A linked host revalidates its account link daily, including when its remote listeners are off.

The same operations are available over HTTP and UDS under `/api/remote`. Use `compozy remote devices list --json` to read effective scopes for devices that opened a session or requested approval on this computer. Narrow one device with `compozy remote devices scopes <device> --set <scopes>`. Approve or deny a pending key with `compozy remote devices approve|deny <device>`, using `--approval-id` to choose among multiple pending keys. `compozy remote devices revoke <device>` revokes that device on the account.

Link and unlink the host through its local API, or remove its link from the cloud account page. A trusted device with `remote:admin` can use `PATCH /api/remote/devices/{id}` and `DELETE /api/remote/devices/{id}` through a tunnel. Scopes apply to the receiving computer and revocation applies to the account. These operations use the requesting device's proof on a link-only SSH host.

If remote access is on but cannot start, the daemon and local sessions continue, and the remote status has a `diagnosis` with `code` and `message`. The daemon tries again automatically.

| `diagnosis.code`               | Action                                                                                                                    |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| `remote_port_in_use`           | Stop the other program or change the port in `remote.listener`.                                                           |
| `remote_address_unavailable`   | Check the network or change the address in `remote.listener`.                                                             |
| `remote_keys_missing`          | Ask the operator to run `compozy remote link`. The computer gets a new ID. The computer that has the keys keeps its link. |
| `remote_key_store_unavailable` | Ask the operator to unlock the credential store of the operating system.                                                  |
| `remote_start_failed`          | Read the daemon log.                                                                                                      |

`429 remote_tunnel_limit` means that too many connections wait for a sign-in or that too many sign-in attempts had invalid credentials. Wait one minute. Connections that are already signed in continue.

## Phone app and push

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

### Push status

`compozy remote status --json`, `GET /api/remote`, and `compozy__remote_status` return a `push` object: `enabled`, `preview`, `recipients` (phones notified now), `unattested` (phones without a valid push key attestation; they get the generic text), `backlog` (events held for retry), `last_event_at`, and `last_error` (`null` or `{code, message, at}`; `cloud_unreachable` means the computer retries for up to 10 minutes).

For `invalid_request`, check Cloud support for `expires_at`. Test pushes omit this field.
Check `push.last_error` after a real notification.

Config keys, global only, applied live: `remote.push.enabled` (default `true`) and `remote.push.preview` (`full`, `title`, or `none`; default `full`). Use `compozy__config_set` to change these keys. Only the operator can use `compozy config set remote.push.enabled false` in the CLI. An invalid preview returns a validation error on `remote.push.preview`.

### Test push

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

## Hosted route and webhook ingress

On a linked Pro computer, run `compozy remote cloud-route enable`. Read `cloud_route.hostname`, `cloud_route.state`, and any `cloud_route.diagnosis` from local remote status. Use `cloud_route.diagnosis_code` for decisions: `hosted_cloud_unavailable`, `hosted_connector_download_failed`, `hosted_connector_start_failed`, `hosted_connector_stopped`, `hosted_connector_timeout`, `hosted_port_blocked`, `hosted_route_tls_failed`, `hosted_dns_failed` or `hosted_descriptor_missing`. A listener that cannot open gives a remote access code such as `remote_port_in_use`. `ready` means the assigned public hostname passed TLS validation and returned this computer's descriptor. The host retries after each failure. The controller discovers the hostname through the account list and tries it after direct and SSH. If the hosted route fails TLS, `compozy computer status <id> --json` reports `hosted_route_tls_failed` when that route explains the connection failure. Turning the hosted route off with `compozy remote cloud-route disable` or unlinking removes the tunnel. If provisioning returns `hosted_route_taken_down`, send the operator to support@compozy.com.

If the system resolver returns a negative answer for the assigned hostname, the host retries the readiness probe through Cloudflare's public resolver. If the probe cannot resolve the hostname, read `cloud_route.diagnosis`. If a webhook binding returns `503 webhook_ingress_unavailable`, wait for `cloud_route.state` to report `ready` before retrying the binding.

A hosted browser reaches the computer at its own HTTPS hostname. Compozy Cloud starts sign-in at `GET /v1/browser/authorize`. The browser redeems the callback code through `POST /remote/v1/browser/session` with its PKCE verifier and a `DPoP` proof. The daemon exchanges the code at `POST /v1/browser/token` and issues a secure HTTP-only session cookie after the new key is trusted and any required approval is complete.

If the browser receives `device_pending_approval`, poll `GET /remote/v1/browser/approvals/{id}` with a proof from the waiting key. After approval, authorize again with that key and a fresh code. An approved account admin can decide through `POST /api/account/approvals/{id}/decision` over local HTTP or UDS. Confirm the result on `/api/account/stream` or with `GET /api/account/approvals/{id}`.

Browser requests use the session cookie and fresh proofs. For a stream, mint a single-use ticket for its path at `POST /remote/v1/stream-tickets` and send it as `remote_ticket`. Keep the terminal attach `ticket` separate. Use `GET /remote/v1/browser/peers` to discover other hosted origins. Each origin requires its own browser sign-in. Revoking the browser device ends its sessions and streams across all its origins.

The hosted route supplies the advertised HTTPS base for webhook triggers. For a self-managed HTTPS endpoint, set `remote.ingress.public_url` and forward to the tunnel listener. Keep the displayed trigger path and sign deliveries with its configured secret. Use local HTTP or UDS `POST /api/ingress/bindings` with `subject_kind: "webhook_trigger"`, `subject_id: "<trigger-id>"`, and `confirmed: true` after the operator confirms the current URL. Confirm again when the base changes. Remove a binding with `DELETE /api/ingress/bindings/webhook_trigger/{subject_id}`.

A signed delivery answers when its run is accepted: `running` for an agent, `delegated` for a Loop. The run continues after the sender disconnects, so read the run for its result. `409` refuses a delivery ID that is active and a repeated signed message (same timestamp and body), so put a unique value in each body. `429` means more than 60 signed deliveries per minute for one trigger. Requests without a valid signature have a separate limit for each endpoint and source.

## Upgrading from Remote Gateway

In 0.8.0 the daemon migrates app tokens, allowed browser origins, and webhook bindings. First boot
removes the retired Gateway config and connection profile credentials. Set up each remote computer
again. The removed `compozy gateway`, `compozy connect`, `compozy pair`, and `compozy device`
commands exit 2 with a pointer to `compozy computer` until 0.9.0.

On the local operator API or UDS, `GET /api/migration-notices` lists current upgrade notices.
`POST /api/migration-notices/{key}/dismiss` dismisses a notice after the operator has read it.
Review migrated webhook triggers whose public address changed before reusing their delivery URLs.
[Upgrade guide](https://compozy.com/docs/migration#remote-computers-0-8-0)

Inspect outstanding notices with `GET /api/migration-notices` over local HTTP or UDS. Use
`POST /api/migration-notices/gateway_removed/dismiss` when the operator dismisses the notice.
