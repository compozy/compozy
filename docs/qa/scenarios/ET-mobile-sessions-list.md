---
id: ET-mobile-sessions-list
area: ET
title: List sessions from all computers on the phone
persona: Iris
journey: J-operate-from-phone
expected: "Sessions shows the sessions of every online computer in the groups Pinned, Needs you, Working, and Recent, newest activity first, with title, agent, project, and status text. Child sessions sit under their parent and fold. A state change moves the row within 5 seconds. Search and the filters for computer, project, labels, and provider narrow the list. An offline computer's rows stay as stale with \"Offline · last seen {time}\". More than 50 sessions load on scroll. An empty account shows \"No sessions yet\" with \"New session\"."
entry_points: Phone app Sessions tab; search field; filter menu; pull to refresh
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-sessions-by-computer-list; ET-mobile-computers-status
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-003, US-012):

1. With two online computers, open **Sessions**. Rows from both show in **Needs you**,
   **Working**, and **Recent**. Each row has title, agent mark, project, and status text. A screen
   reader also says the computer. A long press shows it in the sheet.
2. Start a turn on the desktop. The row moves to **Working** within 5 seconds. Trigger a permission
   request: the row moves to **Needs you**.
3. Filter to one computer. Only its sessions show. Add a project filter. The button counts 2. Tap
   one chip to remove it, then tap **Clear filters**.
4. Stop one computer. Its last rows stay and show "Offline · last seen {time}". The other computer
   stays live.
5. On a computer with more than 50 sessions, scroll. The list loads the next page with no duplicate.
6. Sign in with an account whose computers have no sessions. The list shows "No sessions yet" with
   **New session**.
7. Open a session that has child sessions on the desktop. The children show under it. Fold it. While
   a child asks for permission, the folded parent shows it and sits in **Needs you**.
8. Search for a word in the title of a session that is older than the loaded pages. The row shows.
   Clear the search. The full list returns.
9. Cold start in airplane mode. The cached list shows within 2 seconds, marked stale.
10. With a search, a filter, and a scrolled list, change the phone app to Portuguese. The sections,
    states, times, filter names, and tabs change at once. The search, the filter, and the scroll
    stay. No row, chip, or tab clips at the largest text size.
11. Use a computer with 50 or more sessions whose agents publish slash commands. Open **Sessions**, then
    open one session and type `/` in the field. The list shows every row, and the field offers the
    commands of the agent. Start a turn. The new text shows while the agent writes it.

QA impact 2026-12-22: step 11 added for smaller phone responses. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
