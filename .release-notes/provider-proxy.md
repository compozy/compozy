---
title: Use several accounts for each provider and see what quota is left
type: feature
---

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
