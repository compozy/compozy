---
id: RT-computers-rename
area: RT
title: Rename devices and computers on the account
persona: Iris
journey: J-operate-remote-computers
expected: Device and computer renames reach Compozy Cloud first, persist locally and across restarts, follow the own-device rule, keep the hosted hostname, and never rename the other kind of object.
entry_points: compozy account devices list|rename; compozy computer rename; PATCH /api/account/devices/{id}; PATCH /api/computers/{id}; PATCH /api/remote; compozy__account_device_list; compozy__account_device_rename; compozy__computer_rename; Settings → Account → Devices; Settings → Computers
qa_status: pending
---

1. Use two signed-in installations on one account: an admin and a member. Link a Pro host with its hosted route enabled and add it on the admin controller. Record `compozy remote status --json` on the host, including `name` and `cloud_route.hostname`.
2. On the member, run `compozy account devices list`. Check the table shows ID, NAME, KIND, ADMIN, and LAST SEEN, and marks the member's row as this device. Run `compozy account devices rename <member-id> "Member laptop"`. Confirm the output reads `Renamed <old> to Member laptop (<id>).` and `compozy account status --json` reports the new device name.
3. On the member, try to rename the admin's device. Confirm `account_admin_required` and no name change. On the admin, rename the member's device and confirm the member sees the new name after `compozy account devices list --json`.
4. Try blank, 129-byte, and control-character names through the CLI and `PATCH /api/account/devices/{id}`. Each fails with an input error and changes nothing.
5. On the host, run `compozy computer rename local "Studio"`. Confirm `GET /api/remote` returns `name: "Studio"`, the descriptor served to browsers shows the new name without a restart, `cloud_route.hostname` is unchanged, and the device name from step 1 is unchanged. Restart the daemon and confirm the name survives.
6. On the admin controller, run `compozy computer rename Studio "Build box"`. Confirm `compozy computer list` and `compozy computer available --json` show `Build box`, the hosted browser's computer menu shows `Build box`, and the hosted hostname is unchanged. The host keeps advertising its own name in `compozy remote status --json` until it is renamed with `compozy computer rename local`. Block outbound access to Compozy Cloud and rename again; the command fails with `computer_rename_unavailable` and the local name stays `Build box`.
7. Through an agent session on the controller, call `compozy__account_device_list`, `compozy__account_device_rename`, and `compozy__computer_rename` with `id` `local` and with the host's ID. Confirm each result and that a forwarded call with `computer` returns `tool_not_forwardable`.
8. On an unlinked installation, run `compozy computer rename local "Nope"`. Confirm `remote_not_linked`.

9. In the Web, rename a device from Settings → Account → Devices and this computer from Settings → Computers → This computer → Computer name. Confirm the toasts, the inline error for a refused name, and that the hosted browser on a phone shows the new names after a refresh.

Record command output, redacted IDs, and timestamps in the QA report.
