## 0.8.5 - 2026-12-10

### Bug Fixes

- Replace session list pagination with accumulating load more (#2167)
- Port the T3 Code Antigravity ACP fixes (#2168)
- Show sign-in state for MCP servers that need OAuth (#2180)
- Run SSH setup commands through /bin/sh and report failure causes (#2179)
- Read Antigravity usage from the daily Code Assist backend (#2184)
- List every daemon Vault namespace in the Web filter (#2174)
- Ignore auth/status_update notifications without method-not-found (#2175)
- Shape Windows .cmd launches through cmd.exe (#2187)
- Enable runtime selection for User-scope sessions (#2183)
- Preserve Windows batch launch arguments (#2189)
- Remove empty strings from builtin tool enums (#2193)
- Skip disabled providers in live model discovery (#2204)
- Ask before a desktop Quit drops unsaved editor changes (#2206)
- Keep sensitive words out of the MCP sign-in notice chunk name
- Clear Go lint findings on main after the swarm and handoff merges
- Add the operator header to extension prompts with operator origin
- Scope the session annotation identity to the profile
- Keep session describe tool grants an array when empty
- Keep a live session's command catalog after its agent is unpublished
- Record no turn for a queued swarm wake so pause can take it back
- Format two files for golines after the lint fix
- Pick a free worktree name when a session move returns home
- Show the ignored-files note in the move dialog
- Offer Continue on another computer in the palette for remote windows
- Follow an agent-proposed move to the new computer
- Name the default model in the move fallback note
- Log why a moved pull request monitor was not recreated
- Clear Go lint findings in the panel SDK
- Keep a move-sealed session window open until it follows the move
- Draw the move divider for a message that holds only the move marker
- Serve tools granted by a prompt before the projection stream applies them
- Serialize built-in OpenUI schemas with a stable key order
- Share session move admission between session operations
- Let session owner proofs find a prepared move target
- Refuse a session move start when its writer list changed
- Keep a repeated session move marker idempotent
- Give native post-stop observers the stopped session's classification
- Let v0.8.5 run transcript component extensions

### Features

- Run isolated verdict sessions for extensions (#2123)
- Filter GitHub check-in issues by assignee (#2194)
- Add bounded session reads and preserve message hook boundaries (#2195)
- Show the open attention count on the CompozyOS desktop app icon (#2211)
- Expose drain status and guard updates on idle (#2196)
- Notify once when an MCP OAuth sign-in ends (#2197)
- Switch agents in place, also on remote computers (#2216)
- Add CompozyOS loop execution substrate and remove tasks (#2182)
- Add transcript components to CompozyOS sessions (#2219)
- Add the CompozyOS swarm extension and session panels (#2227)
- Continue a session on another computer (#2217)

### Refactoring

- Port our own scripts off the TypeScript 6 compiler API (#2210)

### Testing

- Give extension Host API fixtures a valid supervision and runtime status
- Align globaldb session fixtures with the new session columns
- Finish an interrupted swarm start through a start retry
- Confirm the fork of a moved copy with the dialog's Fork session button
- Stop shadowing the column map in the side lineage migration helper
- Check the session rebuild indexes at migration 00244
- Find the forked child in the shown session window
- Give the forked moved copy an earlier conversation to inherit
- Wait for the moved pull request monitor and log the monitors seen
- Give the delegated grant child a valid runtime status
- Align session move fixtures with the runtime contracts
- Stop the fake session notifier from blocking its publisher
- Report the settled session move journal when a wait fails
- Align two session move fixtures with the move contract
- Wait for the monitor wake turn before the source writable check
- Scroll the live sessions rail in the issue 1923 journey
