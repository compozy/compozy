---
title: Approve 1Password passwords from any device
type: feature
---

An agent on your home Mac needs a password, and you have only your phone.
The phone now shows the item and the exact command. You approve with Face ID, and the agent continues.

- Approve on an iPhone, an Android phone, a PC with Windows Hello, or a supported browser on a Mac or PC.
  The Mac app cannot approve in this release.
- Allow one use, or allow the session to use the fields for up to 8 hours. You can revoke this access before it ends.
- Give a password or a one-time code to a command or to a hidden prompt in Terminal. Terminal masks the exact value in its output.
- Review each use of the last 90 days in **Vault → 1Password**.

To start, open **Vault → 1Password** and connect a read-only service account for one vault.
Then set up each device. The phone needs the Compozy Pro plan and the hosted route.
Update the phone app to open password requests from notifications.
The daemon checks the deadline and eligible phones again before it retries a notification with the v0.8.19 relay.
That relay limits offline delivery to 10 minutes. Version v0.8.21 removes this retry.
The daemon stops reminder retries 23 hours after the first reminder was due. The request stays open until its own deadline.
An approved program can still disclose the value. Put only the items that your agents need in that vault.

The upgrade changes the global database, and an older release cannot open it.
Make a [backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
See the [setup guide](https://compozy.com/docs/guides/approve-1password-passwords/).
