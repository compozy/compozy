## 0.8.23 - 2026-12-31

### Bug Fixes

- Prevent duplicate Codex starts in CompozyOS before the first prompt (#2680)
- Prevent unsupported native Antigravity launches for CompozyOS background roles (#2681)
- Deliver queued messages to CompozyOS always-on children after shutdown (#2682)
- Stop delivery checks from reading as check-in changes (#2692)
- Let CompozyOS check-in source scripts read agent instances again (#2689)
- Keep checkpoint process scans independent of database writes (#2699)
- Keep CompozyOS permission decisions when no turn is active (#2701)
- Preserve token labels in MCP tool descriptions and saved catalogs (#2704)
- Keep remote sessions open while a linked computer starts (#2703)
- Block releases when production Cloud cannot accept phone notification expiry (#2702)
- Keep confirmed session and list changes on screen in CompozyOS (#2690)
- Bound case ledger writes for pull request updates and prevent writer starvation (#2696)
- Send local prompts from CompozyOS sessions as the calling session

### Features

- Optimize CompozyOS website SEO across technical, schema, AI search, and content surfaces (#2678)
- Show one place for each team on the CompozyOS sessions map (#2691)
- Show agent messages beside the conversation (#2679)
- Let deb and pacman installs of the CompozyOS desktop update in place (#2687)
- Distribute CompozyOS packages for Arch Linux (#2685)
- Connect a provider proxy and show remaining quota in Usage (#2705)

### Testing

- Use the production shutdown grace for queued child continuation (#2707)

### Release Notes

#### Breaking Changes

##### Local prompts from a managed session identify the session

In a managed session, `compozy session prompt` now sends as that session. The receiver sees who wrote the message and can answer it.
This is the change that v0.8.21 announced with a warning. The warning is gone.

**Migration notes.** To send as the operator from an agent script, use `--from-session none`.
Messages from a session follow the session rules: a session cannot send a message to itself, and the hop and rate limits apply.
A person at a terminal still sends as the operator. `--steer` on the same computer still sends operator input.

#### Features

##### See each team in one place on the sessions map

The sessions map now gives each leader and its team one place. Numbers beside the leader count the team by state.
A session that needs you stands beside its leader, so you can answer without a search. Up to three failed sessions can stand there too.

Select a team to enter its room and see each child session with its activity. Press Esc to return to the map.

Finished and idle work keeps its place for 10 minutes. It then joins one finished group for each computer.
Always-on agents at rest share another group. Offices, City and Islands all work this way.

##### Use several accounts for each provider and see what quota is left

**Usage has a new view for everyone.** It now shows how much quota is left, not how much you used. The menu bar item shows your lowest limit.
Click it to see each account with its next reset. **Show reset windows** puts the accounts on a time line.
Pin an account to keep it in the menu bar, or hide the account names before you share your screen.

These items moved:

- The percentage in the app is now the remaining quota. `12%` means that 12% is left. The CLI, the API and the agent tools still report the used percentage.
- **Refresh** and **Usage settings** are at the top of the panel. **Usage settings** is in **Usage options**.
- **Allow** and **Try again** are now on the row itself. You do not need to open the row.

**Connect a CLIProxyAPI server.** If you run one with several accounts, connect it in **Settings → Providers → Provider proxy** or with
`compozy provider proxy connect`. Claude Code, Codex and Google Antigravity then use its accounts. Your sessions, agents and models stay the same.
The agents do not receive the key of the server.

**Sessions wait for quota.** When all the accounts of a provider in the proxy are at their limit, the session shows **Waiting for quota**.
It continues by itself when an account returns, also after CompozyOS or the computer restarts.

The provider proxy is experimental. See the [Provider proxy guide](https://compozy.com/docs/agents/provider-proxy).
