---
title: Rename devices and computers
type: feature
---

You can now rename the devices signed in to your account and the computers linked to it. Run
`compozy account devices list` and `compozy account devices rename <device-id> <name>` for
devices. A member device can rename only itself, and an admin device can rename any device.

Run `compozy computer rename <name|id> <new-name>` for a computer you added. The new name is
saved on your account first, so the account's computer list and the hosted browser on your
phone show it too. Run `compozy computer rename local <new-name>` to rename this computer. It
keeps the name across restarts, and the hosted route address stays the same.

In the Web, Settings → Account → Devices gets a **Rename** action, and Settings → Computers →
This computer gets a **Computer name** row once this computer is linked.

Agents can do the same with `compozy__account_device_list`, `compozy__account_device_rename` and
`compozy__computer_rename`. `GET /api/remote` and `PATCH /api/remote` now include `name`.
Renaming a device never renames a computer.
