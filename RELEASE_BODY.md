## 0.8.19 - 2026-12-25

### Bug Fixes

- Make the CompozyOS daemon, apps, web and docs production ready (#2560)
- Keep the transcript prototypes away from the network layer (#2565)
- Let the headless browser save its cookie changes before it stops (#2567)

### Features

- Import browser logins from Dia (#2562)

### Testing

- Correct two tests that failed on main after the sweep (#2568)

### Release Notes

#### Breaking Changes

##### Check your scripts for these CLI and config changes

- An unknown subcommand or an extra argument now fails with exit code `2`. Before, the command printed the help and ended with `0`.
- A request without an answer in time ends with exit code `69`. With `-o json`, errors are JSON objects.
- `compozy session prompt` prints the answer of the agent in human output.
- `compozy config`, `compozy doctor` and other repair commands work when the configuration is broken or the daemon is stopped.
- `compozy daemon stop` also stops the user service, so the daemon does not come back before the next login or the next `compozy daemon start`.
- `limits.max_concurrent_agents` now applies. Earlier releases showed `20` and did not apply it. CompozyOS changes a stored `20` into a comment at the first load, so your agents have no limit until you set one.
- `daemon.reload_timeouts`, `observability.transcripts` and `session.limits.timeout` have no effect. They still load, and v0.10.0 removes them.
- Delete commands in an interactive terminal now ask for confirmation. Use `--yes` to skip the question.
- A project `.env` file no longer changes `COMPOZY_HOME` of the daemon. Set the variable in the environment that starts CompozyOS.
- A new dynamic job pauses after 5 failed runs in a row. Set `--failure-limit 0` to keep the earlier behavior. Existing jobs do not change.

#### Features

##### Import logins from Dia

- On a Mac, **Browser** can now import your logins from Dia, in addition to Chrome. If you have both browsers, select **Chrome** or **Dia** before the import.
- Each CompozyOS profile keeps one import. If you choose a different browser, the sync follows the new one. The logins that you imported before stay.
- macOS asks for access to the Dia key once. On macOS 27, also turn on **Dia** for **CompozyOS** in **Files & Folders** if macOS blocks the folder.
- In **Settings → Browser**, **Chrome logins** is now **Browser logins**.

#### Fixes

##### A daemon that starts and keeps its work

- One damaged session, project, agent, Loop or attachment no longer stops the daemon start. CompozyOS holds the item back, and `compozy doctor` names it with the next step.
- An archived profile with an unfinished Loop run no longer stops the next start. The run stays frozen.
- A pasted image stays in the conversation. The limit of the attachment store changes from 200 to 5,000 files.
- A command of an agent no longer stops when the terminal limit is full. A limit refuses new terminals only. The defaults are now 32 terminals for each project and 128 in total.
- Commit, push, pull request and update commands no longer stop after 30 seconds. A new worktree starts from the current default branch of the remote, and **Changes** no longer lists the commits of other people.
- An MCP tool call can run for 5 minutes by default. Set `mcp.tool_call_timeout` to change the limit.
- A message that the daemon accepted is not lost when the window or the phone app closes the connection.
- The daemon starts faster, opens long sessions with less data, and writes much less telemetry to disk.
- A headless browser writes its last cookie changes before it stops. Earlier releases could leave a login that you imported in the cookie file on disk.

#### Highlights

##### A clearer and faster interface

- Long conversations scroll without a stutter, and a stopped or failed turn shows its correct state.
- Errors from the daemon appear in the language of the interface, with the next step.
- Automations show their next runs in the time zone of the schedule.
- Focus rings, contrast, spacing and dialog sizes are correct in light and dark themes. You can use the file and diff viewers with the keyboard.
- The phone app sends a reply, an approval or a photo also when you leave the app at once.
- The desktop app starts faster on Windows, because it no longer rewrites the permissions of the complete CompozyOS folder.
