---
id: ET-mobile-store-review
area: ET
title: Pass App Store and Google Play review with the two review accounts
persona: Marina
journey: J-operate-from-phone
expected: "A production-config build from TestFlight and Play internal testing works with both review accounts. The complimentary-Pro demo account sees the always-on demo computer Online with sample sessions, one pending permission request, and one agent question, and receives real APNs/FCM notifications. A fresh review account sees the paywall, buys Pro with a sandbox purchase, and reaches \"You have Pro\". The build shows no external purchase link, offers Sign in with Apple, in-app account deletion, and Restore purchases, and its privacy answers match `mobile/store/`."
entry_points: TestFlight; Play internal testing; App Store Connect review notes; Play Console app content; mobile/store/
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mobile-purchase-and-guide; ET-mobile-push-notifications; ET-mobile-delete-account
---

Preconditions:

- Release candidate builds in TestFlight and Play internal testing, made by the
  [Mobile release workflow](../../runbooks/mobile-release.md) from one commit, with the production
  configuration (production cloud, production APNs environment, RevenueCat production keys).
- The always-on demo computer online, with the demo-seed live driver running. It has sample
  sessions, one pending permission request, and one agent question.
- The two review accounts from `mobile/store/review-notes.md`: the complimentary-Pro demo account
  and a fresh account with no plan. Store metadata, privacy labels, and Data safety answers entered
  from `mobile/store/`.

Walk (E2E-010, US-025):

1. Install from TestFlight. Sign in with the demo account exactly as the review notes describe. The
   demo computer shows **Online** with sessions, one permission request, and one question within
   the first screen visits.
2. Answer the question and allow the permission request. Reset the demo seed afterward so the next
   reviewer sees both again.
3. Lock the phone and trigger a request on the demo computer. A real APNs notification arrives with
   the decrypted text.
4. Sign out. Sign in with the fresh review account. The paywall shows. Buy the monthly plan with the
   sandbox (TestFlight purchases are free). **You have Pro** shows. The cloud logs
   `store.sandbox_entitled` for it.
5. Delete the fresh account from **Settings → Account → Delete account**. Then cancel the sandbox
   subscription.
6. Check each store rule: Sign in with Apple is offered (4.8); no link or text points to a web
   purchase, and Stripe Pro shows only "Manage this subscription on compozy.com" (3.1.1);
   **Restore purchases** exists; account deletion is in the app (5.1.1(v)).
7. Compare the app's behavior with the privacy labels and Data safety answers in `mobile/store/`:
   no analytics SDK, no ad identifier, camera permission text present, photo picker without a
   library permission.
8. Repeat steps 1–7 on Android from Play internal testing with a Play license tester and FCM.
9. Record the DNS queries or the proxy log of each phone while the store build starts two times. No
   request goes to `u.expo.dev`.
10. Compare the `PrivacyInfo.xcprivacy` that the **Mobile native** workflow prints for this commit with
    the App Privacy answers in App Store Connect. Both have the same seven data types and no
    tracking. App Store Connect sent no email about a missing required reason for this build.
11. Submit for review. Record the submission IDs and the review outcome in the report.

QA impact 2027-01-01: step 10 added for the privacy manifest, and the release workflow makes the
builds. Not walked.

QA impact 2026-12-22: step 9 added, because remote updates are off. Not walked.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.
