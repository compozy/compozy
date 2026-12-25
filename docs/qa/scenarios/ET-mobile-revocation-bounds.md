---
id: ET-mobile-revocation-bounds
area: ET
title: A revoked phone loses access within 60 seconds, or 5 minutes when the computer is cut off
persona: Iris
journey: J-operate-from-phone
expected: "Revoking a phone from another device or with `compozy remote devices revoke` closes its connections within 60 seconds while the computer's control link is up, deletes its push registration, and the phone shows \"This phone was signed out.\" on next use. While the control link is down, the computer refuses phone mints and requests and closes phone streams once its access confirmation is older than 5 minutes; unrevoked phones see \"Can't confirm access to {computer}\" until the link returns."
entry_points: Desktop Settings → Account → Devices; phone Settings → Devices; compozy remote devices revoke; phone transcript stream
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-revoke; ET-mobile-sign-in-sign-out
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A Compozy Pro account and a computer on the release under test with the hosted route on
  (`compozy remote status --json` shows `cloud_route.state: ready`).
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (US-007.AC-2, US-007.EC-1, US-007.EC-2, Business Rule 19):

1. Open a live transcript on the phone. From an admin desktop, revoke the phone. Time the stream
   close: at most 60 seconds. The next action shows "This phone was signed out." A test push
   afterwards reports no recipient for that phone.
2. From a second phone of the account, revoke the first phone in **Settings → Devices**. The same
   result. The second phone has no **Revoke** on desktop or browser devices.
3. Revoke a phone that is offline. Bring it online: it shows the signed-out screen.
4. Use the recipe "Cut the control link" on the computer. From an admin desktop on another computer,
   revoke the phone. Within 5 minutes of the last access
   confirmation, the computer closes the phone's stream and refuses new requests. An unrevoked
   second phone shows "Can't confirm access to {computer}" and recovers when the link returns.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
