---
id: ET-terminal-limits-capabilities
area: ET
title: Explain terminal limits and platform capabilities honestly
persona: Dora
journey: J-administer-terminal-capacity
expected: Workspace and viewer caps identify the blocking limit and recovery action. Terminal capability reads report the supported interactive and execution controls truthfully, and unsupported operations fail with a structured capability error.
entry_points: Terminal app; Settings terminal section; structured terminal surfaces
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-20260826-074528-452132-lab/qa-artifacts/qa/test-e2e-runtime-after-fix.log; docs/qa/reports/2026-08-26-integrated-terminal.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: MS-terminal-config-lifecycle
---

Workspace and viewer caps identify the blocking limit and recovery action. Terminal capability reads report the supported interactive and execution controls truthfully, and unsupported operations fail with a structured capability error.

Walk each listed public entry point, then reload and read the stored result independently. Exercise rejection and recovery with the same workspace and profile to confirm that unrelated state remains intact.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

QA impact 2026-09-28 (normie pass): Settings › Terminal limits (terminals per project/installation, viewers per terminal) moved into an "Advanced — limits" fold; open it before editing. Flag only.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-11-13 (issue #1659): the project-cap dialog no longer shows the raw
`terminal_limit_reached · terminal.max_per_workspace N` footer line; its header copy, Open Settings,
and Close stay. A Terminal window opened at the cap waits for a slot: when the running count drops
below the limit — the dialog's Close, another window, or `compozy terminal close` — the dialog
closes and the window opens a live terminal without a reload. Dismissing the dialog (Esc or outside
click) without closing a terminal ends the wait and shows the "No terminals yet" empty state with
its Open a terminal control instead of an endless "Opening a terminal". Walk both branches at the
cap with the next pass; covered meanwhile by the terminal window component suite.

QA impact 2026-11-21 (issue #1546): when the daemon refuses the cap dialog's Close (the error
toast shows), a window waiting for a slot reopens the same project-cap dialog instead of staying on
"Opening a terminal"; a slot freed afterwards still opens the terminal, and dismissing the reopened
dialog shows the "No terminals yet" empty state. A Close the daemon accepts behaves as before. Walk
the refused branch at the cap with the next pass; covered meanwhile by the terminal window
component suite.

QA impact 2026-12-24: a terminal limit no longer stops a command that runs. The defaults are 32 terminals
per workspace and 128 per daemon. Set `terminal.max_per_workspace` to 1 and open one terminal. Then run
`compozy__terminal_exec` with a command that runs longer than `yield_ms`. The result says `still_running`
and gives a terminal ID, and the command continues above the limit. A new terminal and a visible command
return `terminal_limit_reached`, and the text for the command says that it did not start. Cancel a running
command and confirm that its TERM handler runs. Walk this with the next pass. The terminal manager suite
covers it meanwhile.

QA impact 2026-12-25 (visual polish): each row of the project-cap dialog shows the name that the
window head shows and the last folder of the terminal, and no longer the raw terminal ID. The full
path is in the tooltip of the folder. The dialog has a visible Cancel, with the same result as Esc.
Walk both with the next pass at the cap; covered meanwhile by the terminal window component suite.

## Agent commands during CPU pressure

1. Set a low positive `daemon.load.admission_threshold` in the lab.
2. Confirm pressure in the `runtime.load` result from `compozy doctor -o json`.
3. Submit 50 simultaneous agent commands through terminal exec and ACP terminal creation.
4. Compare admission times with the host CPU count. Expect one burst per 250 ms until the wait limit.
5. Cancel a waiting command. Confirm that the terminal journal has no process for that command.
6. Open an interactive shell and run a human command during the burst. Neither waits for an agent slot.
7. Disable the threshold and restart the lab. Confirm that command pacing stops.

The burst size is one quarter of the logical CPU count, rounded down, with a minimum of one.
The wait limit is `daemon.load.admission_max_wait`. Commands that providers start directly bypass the terminal service.
