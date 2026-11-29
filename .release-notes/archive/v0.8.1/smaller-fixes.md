---
title: OpenCode Go usage, agent names in session titles, unsaved edit prompts, and more fixes
type: fix
---

- **OpenCode Go usage.** Provider usage now shows the rolling, weekly, and monthly OpenCode Go limits,
  with reset times and the Console workspace name. Install OpenCode 2.4.2 or later, use
  `opencode acp` as the provider command, and sign in to a Console workspace with OpenCode Go. For an
  alias, set `runtime_provider = "opencode"` and give each alias its own absolute `XDG_DATA_HOME` (or
  `OPENCODE_DB`) in its command. See the provider usage guide.
- **Agent display names in session titles.** An untitled session that an agent, an always-on agent,
  or an automation started now shows the agent's display name in its tab, head, list row, card,
  palette, and dialogs, instead of the agent's ID. Sessions that you started still read "New session".
- **Ask before losing unsaved edits.** When a page has unsaved edits, closing the desktop window or
  reloading with Cmd+R used to do nothing, without a word. The desktop app now asks "Leave with
  unsaved changes?". **Stay** is the default, so Escape keeps your edits. Only **Leave** closes or
  reloads.
- **Orphaned agent processes are stopped.** On Linux and macOS, agent processes could keep running
  after their launcher exited. When CompozyOS stops or recovers such a session, it now checks that
  those processes belong to the session and stops them.
- **Deleted subagents stay settled.** A late activity update could count a deleted subagent as
  resumed and rank it above settled work. Activity updates now apply only to linked subagents.
- **Clearer pull request selector errors.** An invalid fork selector for a pull request monitor now
  explains the `owner:branch` format, the account name rule, and that spaces are not allowed.
- **MCP tools under load.** On a busy daemon, MCP tool lists for sessions are rebuilt less often, which
  reduces work while many sessions run.
