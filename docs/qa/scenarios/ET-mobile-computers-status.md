---
id: ET-mobile-computers-status
area: ET
title: See every computer with one truthful status and approve a new phone
persona: Iris
journey: J-operate-from-phone
expected: "The Computers tab shows each linked computer with one text status: Online, Offline, Phone access off, Phone access not allowed, Needs Pro, Waiting for approval, or Needs update, and the row changes within 10 seconds. A computer with device approval shows \"Waiting for approval on {computer}\" until the operator approves; deny and expiry show their copy. A pin mismatch blocks the connection before any inner request. A computer without `mobile_gate.v1` shows Needs update and the cloud refuses with `computer_update_required`. A computer without a fresh access confirmation for 5 minutes shows \"Can't confirm access to {computer}\"."
entry_points: Phone app Computers tab; compozy remote devices approve|deny; compozy remote devices scopes; compozy remote cloud-route enable|disable; desktop approval prompt
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-revoke; RT-computers-operator; ET-mobile-operation-boundary
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (US-009, US-011, E2E-003 status rows):

1. With three computers (one online with the hosted route, one with the route off, one stopped),
   open **Computers**. The rows read **Online**, **Phone access off**, and **Offline** with platform
   icons. The online card shows "{n} working · {n} need you", or the number of sessions when nothing
   works or waits, and the faces of up to three working agents. A global or project agent with a
   saved icon or emoji shows it, as on the desktop. The numbers match **Sessions**. The offline
   card shows no faces. Tap the online card: **Sessions** filters to that computer.
2. Run `compozy remote cloud-route disable` on the online computer. Its row changes to **Phone
   access off** within 10 seconds without a refresh. Enable it again.
3. On a computer, run `compozy remote devices scopes <phone id> --set ""`. The row reads **Phone
   access not allowed** with "This computer does not allow phone access." Restore it with
   `--set sessions:operate`.
4. Run an older CompozyOS release on one computer. The row reads **Needs update** with "Update
   CompozyOS on {computer} to use it from your phone." Grant requests return
   `409 computer_update_required`. Update the computer: the next connection works with no relink.
5. Set `remote.require_device_approval = true` and sign in on a new phone. The phone shows
   **Waiting for approval on {computer}** and the desktop shows a request naming the phone.
   Approve with `compozy remote devices approve <device>`. The phone connects without a tap.
   Repeat with deny ("{computer} denied this phone."). Repeat with no decision for 10
   minutes ("Approval expired. Try again.").
6. Certificate mismatch is automated only. IT-020 serves a different root certificate and checks
   that no inner request leaves the phone. Record its CI run. The expected copy is "Can't verify
   {computer}. The connection was blocked."
7. Use the recipe "Cut the control link". Within about 5 minutes the phone shows "Can't
   confirm access to {computer}" and retries. It does not sign out. Restore the link: the row
   returns to **Online**.
8. With an account that has no computers, the Computers tab opens the setup guide.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.

### A phone app below the supported version

1. Set a staging minimum above the installed release. Use a phone that already lists computers.
2. Refresh the list. Check that no stale computer shows as online and that the notice names the phone app.
3. Change the language. Verify the notice in Portuguese and English.
4. Remove the minimum. Confirm the next refresh restores the list without a new enrollment.

### Access changes after connection

1. Connect a phone and open a session. Confirm that the computer shows **Online**.
2. Revoke session access on the computer. Refresh the session before the next cloud poll.
3. Confirm that the computer immediately reports the refusal and no longer shows **Online**.
4. Restore access and reconnect. Open a deleted session. Its error must not change the computer status.

### Refusal during the first connection

1. Reopen the app while the native connection remains active. Delay the first connection result.
2. Refuse a session read with `access_unconfirmed`. Confirm that the computer shows the access warning immediately.
3. Allow the connection to succeed. Confirm that the computer returns to **Online**.
