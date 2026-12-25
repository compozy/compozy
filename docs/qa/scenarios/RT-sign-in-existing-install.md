---
id: RT-sign-in-existing-install
area: RT
title: Preserve data and resume work after upgrading to mandatory sign-in
persona: Iris
journey: J-sign-in-and-use-compozy
expected: The upgrade holds new local work and preserves the existing home.
entry_points: CompozyOS 0.7.x home; scheduled jobs; local HTTP and Unix socket; CLI
qa_status: pending
---

1. Start with a 0.7.x home containing a workspace, session history, settings, a recurring job, and a one-shot job. Record their IDs and expected next occurrences.
2. Update to the official package. Confirm `pre_account_install: true` and check the CLI sign-in hint. While signed out, verify the recurring run history records `sign_in_required`, the one-shot is held, and webhook delivery returns 503 with `Retry-After`.
3. Sign in. Confirm the earlier workspace, history, settings and definitions are intact. Verify the one-shot runs once and the recurring job waits until its next occurrence.
4. With a live turn holding a lease and a terminal open, sign out. Verify the terminal WebSocket closes with `4401`, reconnect after sign-in to the same running terminal, and confirm the turn can complete its lease. Interrupt a turn by restarting while signed out and verify recovery waits for sign-in.
5. Restart a signed-in installation with its keyring locked. Sign out and verify the account stream closes and the CLI status reports signed out.
6. Stop the daemon and run a protected CLI command, for example `compozy session list`. Verify the CLI reports that the daemon is unavailable. Run `compozy config validate`, `compozy config set`, `compozy doctor` and `compozy support bundle` while the daemon is stopped. Verify that each one works on the local files. Start the daemon while signed out and repeat one of them. Verify the sign-in error. On a token-signed home, restart without `COMPOZY_ACCOUNT_TOKEN` and verify sign-in is required. Start again with the token and verify local commands work.
7. After migrating retired Gateway credentials, create a backup under the former Gateway directory and restart. Verify the backup is still present.

Use IT-094, IT-095, IT-097, IT-101, and IT-102 for the related automated evidence.

### Account recovery and identity

Use synthetic accounts only. At 320 × 480 in Settings → Account, scroll Pending approvals to the top. Read the requesting device, destination computer and grouped fingerprint before the Deny and Approve buttons. Both buttons must fit below the identity without horizontal scrolling. Check that a device without permission shows the trust instructions and disabled decisions. While delivery is pending, read the confirmation status without a second decision prompt.

Tab through Devices, New sign-ins and Account tokens. Check that long names wrap, that admin controls stay with their device and that the token name remains legible next to its usage details. At 320px with default text size, check that `COMPOZY_ACCOUNT_TOKEN` fits on one line in the empty and populated sections. Increase text size and check that wrapping keeps the whole name and the local-only restriction readable. Use placeholder metadata and never create or reveal a token. Verify the Email preference switch remains available. Repeat in a wide pane. Check the sign-in recovery message and offline and payment warnings in a short window.

## Refresh during sleep

1. Use the test cloud and an enrolled computer. Interrupt the response after the cloud commits a refresh.
2. Advance the test clock by 18 hours. Request account access again.
3. Check that the computer stays signed in. Verify that the cloud recorded one rotation.
4. Repeat with a different operation ID for the old credential. Expect session revocation and a reason in the daemon log.
5. Check that the log contains no credentials or operation IDs.
6. Repeat after another device changes the account security epoch. Recover the same successor for the active device.
7. Repeat with a sign-out within two minutes of the lost reply. Verify one sign-out event and no reuse event.
8. Test both rotation orders with a client that omits the ID. Only the original two-minute window applies to legacy retries.

## Refresh replica upgrade

1. Use a disposable account on Cloud schema 14. Start two replicas with rotation recovery.
2. Lose the first refresh response. Advance the test clock 18 hours.
3. Retry on the other replica with the same credential, operation ID and a fresh proof. Verify the same replacement.
4. Repeat on separate accounts with a legacy replica for the retry. After one minute, expect success.
5. After 18 hours, expect revocation. Confirm that the updated replica also rejects that session.
6. Keep legacy replicas outside the refresh pool before clients send operation IDs.

## Linux credential store outage

1. Use a signed-in Linux installation with its credentials in Secret Service.
2. Interrupt a refresh after the server commits it. Make Secret Service unavailable before the next attempt.
3. Check that the daemon keeps the account and creates no new sealed credential file.
4. Restore Secret Service. Check that the daemon recovers the same session and the original operation completes once.
5. Enroll a new installation without Secret Service. Check that its sealed credentials survive a restart.
