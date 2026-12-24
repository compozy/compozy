# Case tracking view: QA walk, 2026-12-24

Scope: the first version of #2499, in pull request #2506. An isolated lab ran the branch daemon and its web bundle with a
temporary home, its own port and socket, and a synthetic ACP provider. All signals, agents and projects were synthetic. No
real provider ran, and no copy of a real home was used.

## Data

- `alert-triage` read five signals and proposed four. Its picks led to a failed fix with a retry, a stated "no action", a
  refused task and a session that waited for a permission.
- `change-clerk` waited for a permission in its own main session.
- `mail-watch` had two sources. One of them failed in two of its heartbeats, and one of those two also brought an item.
- 149 attempts were written into the lab database to get a step with 150 attempts.

## Walked

| Journey | Result |
| --- | --- |
| Search by key, URL and title, no match, filter menu, cases that need the operator first, signals with no work | pass |
| Path: failure visible while its group is closed, error on opening, session of a step and back | pass |
| Path, Lanes, Graph and All events with one selection, filter kept in the address, hidden count | pass |
| Lanes and graph by keyboard, `Esc` | pass |
| 150 attempts: totals in the three views, the attempt pages, "Show 30 more" | pass |
| Deleted session: a missing record, counts unchanged | pass after repair |
| State a result with live work, double click, note as text, focus | pass |
| Undo, undo after a newer statement from the CLI, withdrawal later | pass |
| Refused connection on confirm: note kept, error shown | pass |
| Quiet heartbeats: failed source apart, counts against `compozy agent instance quiet`, periods, an empty day | pass |
| Activity switch between Actions, Cases and Quiet heartbeats | pass |
| Session sidebar with one case, count of cases on the page of the agent | pass |
| CLI against HTTP for a case and for the quiet groups | pass |
| `compozy__case_list`, `case_get`, `case_events` from an agent session, unknown case, `resolved` refused | pass |
| 1280 px in English and 360 px in Brazilian Portuguese, no horizontal overflow | pass |
| Text at 200% | pass after repair |
| Two profiles: web list and stream follow the switch, owner on each row in All profiles, at 1280 px and 360 px | pass after repair |
| Two profiles: state and undo a result from All profiles in the profile of the case | pass after repair |
| Two profiles: `compozy case` with `--profile` and `--all-profiles`; a result refused from another profile | pass after repair |

## Defects found and repaired in this walk

- A case kept no path when its only branch was still live and a result named no attempt.
- The deletion of a session moved the end of the case, so a case of one minute read nine minutes.
- Lanes overlapped with text at 200%.
- Two outcomes on one graph node were cut.
- An agent that can read no always-on agent got "0 quiet groups", which reads as a quiet period.
- Stopping a session whose work had already settled moved the end of its case.
- Dates on the time axis of the lanes overlapped in a narrow window.
- The web and the CLI read cases of the default profile whatever profile was selected.
- A case could enter the list with its summary and send no change, so an open list missed it.
- A closed lane cut its two counts. It now shows one: "20 of 150 loaded".

## Known behavior outside this change

The browser Back button can leave the session on screen when it is pressed in the short time (under 100 ms in the lab) in
which the session window still opens. The window manager owns this, and this change does not touch it.

## Not walked

- Sessions that run in the second profile. The walk moved a stored case to it, and its sessions stayed in the default one.
- A case whose origin is in a project that the reader cannot access, and access that is revoked during a read. Integration
  and unit suites cover both.
- Extension sources, source approvals and the bundled GitHub source with a real provider.
- The upgrade of an existing home with old heartbeats, and backfill of a large home.
- Repair after a restart, and a message from a session outside the case.
