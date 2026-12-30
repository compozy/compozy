---
title: Let your agent continue while one action waits for you
type: feature
---

New always-on agents start with **Auto-review**. Existing agents keep their permissions.
The reviewer can allow a send when your request names the recipient and the content.
Open **Activity** to see what ran. Choose **Always ask** to review that tool or command yourself.

**Needs you** shows actions that still need a decision. You can edit supported fields and approve the revised action once.
Your agent continues independent work. One answer closes the request on your other devices.
If a send has no confirmed result, check the destination before you record the outcome. Recording it does not repeat the send.

New schedules in Web and chat start in **Act** mode. The agent performs the task with its current permissions.
Choose **Check** for a check-in. Existing schedules keep their mode.

Agents can remember preferences and track promises from your conversations. You can edit or forget notes, snooze follow-ups or disable either feature.
Set a monthly limit for an agent or for all agents. The default has no monthly limit.
Configure reminders and quiet hours for the CompozyOS app in Settings.

**Migration notes.** [Make a backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
The upgrade preserves your agents, schedules and open requests. Older binaries cannot open the upgraded databases.
API clients that omit `delivery_mode` still get `check` and a warning. Send the mode explicitly.
Update triage responses to include `kind`, `fact` and `next_step`. Both compatibility paths end in v0.10.0.
