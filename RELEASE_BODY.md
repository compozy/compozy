## 0.8.22 - 2026-12-30

### Bug Fixes

- Bound boot wake recovery and cache redacted MCP descriptors (#2659)
- Keep MCP projections stable for catalogs with masked text (#2665)
- Include causes in monitor and subagent failure logs (#2661)
- Remove verified partial worktree checkouts (#2662)
- Recover checkpoint shadows after interrupted initialization (#2660)
- Accept ended process groups on macOS (#2671)
- Retry closing checkout writer records (#2668)
- Keep session wait blocked while a turn is active (#2674)
- Bound automatic flight recorder memory (#2672)

### Features

- Let always-on agents act, wait and remember (#2652)

### Performance Improvements

- Restore fast CompozyOS sessions with large MCP tool catalogs (#2670)
- Bound CompozyOS held-input counts to the sessions of one instance (#2675)
- Reduce CompozyOS case maintenance replay and refresh cost (#2677)

### Release Notes

#### Features

##### Let your agent continue while one action waits for you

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
