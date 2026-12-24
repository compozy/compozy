---
id: ET-mobile-purchase-and-guide
area: ET
title: Buy Compozy Pro in the app, restore it, and reach a computer through the setup guide
persona: Lea
journey: J-operate-from-phone
expected: "A Free account sees the paywall with store-localized monthly and annual prices, renewal terms, Terms, Privacy, and Account. A sandbox purchase shows \"You have Pro\" within 10 seconds or after \"Finishing your purchase…\", never repeats, and the cloud reports `subscription.source` `apple` or `google_play`. Restore, pending, cancel, and owned-by-another-account states show their copy. Stripe checkout refuses with `already_pro` and `source`. The setup guide names the account provider, closes within 10 seconds of a computer turning on the hosted route, and the computer shows Online."
entry_points: Phone app paywall; Account sheet; Settings → Subscription; setup guide; compozy account status --json; POST /v1/billing/checkout; GET /v1/account
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-billing; ET-mobile-store-review
---

Preconditions:

- An iPhone on iOS 17.4 or later and an Android phone on API 26 or later, each with a biometric
  enrolled. Install the release candidate from TestFlight (iOS) and Play internal testing (Android).
- A new Apple Account and a new Google account with no Compozy account, and an account with Stripe
  Pro. TestFlight purchases use the sandbox and are free. Add the Google account as a Play license
  tester.
- A computer on the release under test. Its hosted route is off at the start.
- A source of permission requests and questions, and the other recipes that this walk names: see
  [Shared walk setup](../journeys/J-operate-from-phone.md#shared-walk-setup).

Walk (E2E-002, US-002–US-005, US-010):

1. Sign in on the iPhone with the new Apple Account. The paywall shows monthly and annual
   prices in the store currency, the renewal terms, Terms, Privacy, **Restore purchases**, and
   **Account**.
2. Open **Account** from the paywall. **Sign out** and **Delete account** are there. Close it.
3. Cancel the store sheet. The paywall stays with no error.
4. Buy the annual plan. The app shows **You have Pro** within 10 seconds,
   or "Finishing your purchase…" first. `compozy account status --json` on a computer with the same
   account shows plan `pro` and subscription `source` `apple`.
5. Select **Continue**. The app opens **Set up your computer** at once, with no empty screen. The steps say "Sign in with Apple on your computer".
   Select **Send setup link**: the share sheet holds `https://compozy.com/download` and the steps.
6. On a computer signed in with the same account, run `compozy remote cloud-route enable`. The
   guide closes within 10 seconds and the computer shows **Online**.
7. From the web or desktop, start Stripe checkout for the same account. It returns `409 already_pro`
   with `"source":"apple"` and "You already have Pro through the App Store."
8. Install the app on a second iPhone with the same store account and a second CompozyOS account.
   **Restore purchases** shows "This subscription belongs to another CompozyOS account."
9. With a store account that has no purchase, **Restore purchases** shows "No purchases to restore."
10. Repeat steps 1–7 on Android with a Play license tester. The `source` is `google_play`.
11. Ask-to-buy or a slow payment method: the app shows "Purchase pending. You'll get Pro when the
    store confirms it." and checks again on foreground.
12. Sign in with an account that has Stripe Pro. The paywall does not show. **Settings →
    Subscription** shows "Manage this subscription on compozy.com" with no link.
13. Let the sandbox subscription expire. The app shows the paywall with both plans, and not
    "Finishing your purchase…". Hosted grants stop, and the computer keeps its hostname for the
    `entitlement_only` retention. Buy Pro again from this paywall.
14. Set the phone app to Portuguese and open the paywall on each platform. The renewal terms are
    complete in Portuguese: price, automatic renewal, when the store charges, and how to cancel. The
    price keeps the format of the store. The setup guide and the shared steps are in Portuguese.

QA impact 2026-12-21: authored by the CompozyOS Mobile App spec (slice S11). Not walked. The walk
needs a TestFlight build and a Play internal testing build from the release candidate, the staging
or production cloud with real APNs and FCM credentials, and the always-on demo computer. Record the
app build numbers, the CompozyOS version on each computer, and the `cloud-v*` tag in the report.

QA impact 2026-12-24: step 5 now covers the change from the purchase result to the setup guide. On
Android build 1.0.0 (4), **Continue** left an empty screen until the app went to the background.
Step 13 now covers the end of a subscription: the same build showed "Finishing your purchase…" and
then "Pro is not active yet", with no plans. Walk steps 4, 5, 10 and 13 again on a build with the
fixes, and repeat a sign-in from the welcome screen.
