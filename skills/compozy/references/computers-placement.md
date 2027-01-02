# Automatic session placement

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

## Create a project session as an agent

1. With Load balancing on, call `compozy__session_create` with the local project, agent and `computer: "auto"`.
2. Read `session.placement` for the original reason and slot counts. Keep `_meta.computer_id` for later calls.
3. On `session_create_unconfirmed`, list the sessions on the named computer before you try again.

A new agent call gets a new ID and can create a second session.
Only a transport retry with the same tool call ID returns the same session within ten minutes.
A restart on either computer ends this guarantee.

Auto skips computers outside your reach without asking for access. Folder limits keep work local.
An existing computer named `auto` keeps that name as a selector until v0.10.0. Use the ID in the warning.

## Automatic placement for subagents

Enable both `computers.load_balancing` and `computers.distribute_subagents` for automatic worktree delegation.
Omit `computer` to use this preference. Use `local` to keep work here.
With load balancing on, `auto` also works when the subagent preference is off.
An existing computer named `auto` keeps that name until v0.10.0. Use its ID.
Only a separate worktree can leave. Shared checkouts, check-ins, remote parents and folder restrictions keep work here.
A merge, rebase, missing origin, changed submodule or Git LFS change also keeps work here.
Automatic placement uses existing access only. Remote setup commands require Full access.
Before start, another eligible computer can receive the same commit and files after a refusal or transfer failure.
After a start request, check the same subagent. A lost reply does not permit another start.
