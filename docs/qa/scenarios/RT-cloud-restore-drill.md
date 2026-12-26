---
id: RT-cloud-restore-drill
area: RT
title: Restore cloud state without reviving revoked access
persona: Cloud operator
journey: J-cloud-restore
expected: The staged cloud stays in maintenance until the finalizer reapplies security changes and reconciles Stripe, RevenueCat and Cloudflare.
entry_points: Neon staging; Compozy Cloud operations CLI; staged computer control link; Stripe test mode; staging R2
qa_status: pending
---

1. In staging, seed a synthetic account, two devices, a web session, a linked computer and a test Pro subscription. Prepare a remote grant and record the starting account epochs and Neon restore point.
   Include a phone account with no purchase intent. Record a separate account for an operator grant.
2. Revoke one device, cancel the test Stripe subscription, and provision a new hosted tunnel after the restore point. Verify the revocation in the security log. Put staging into maintenance and ship the final batch to R2.
   After the point, complete a sandbox purchase and grant complimentary Pro. Add a new account with an active test Stripe subscription.
   Ship the final batch after these changes.
3. Restore the isolated point, migrate, and try to start the service with the expected restore point configured. Confirm startup refuses before a successful finalization.
4. Interrupt the finalizer after the database changes by making the Stripe or Cloudflare dependency temporarily unavailable. Check that ingress remains held. Restore the dependency and retry with the same arguments. Every account should have advanced its epoch by exactly 1,000.
   Confirm missing RevenueCat credentials stop the restore. Retry with the staging keys and original cutoff.
   Confirm one current purchase, one complimentary grant and one missing account report with IDs only.
   Replay a legacy grant without an end date. Verify a single `cloud_restore_grant_skipped` receipt and no new subscription.
   Replay a grant followed by an account deletion request. Confirm the grant ended at the request time.
   Confirm the restore creates no RevenueCat customer for a missing account. Repeat the command and verify no duplicate grant or audit event.
5. Verify a formerly valid device and web session are revoked, the revoked device is still refused, and the retained device can sign in with its existing key. Confirm the Stripe subscription is `canceled` and the post-point tunnel is gone.
   Remove a test tunnel at the provider during its lease. Verify the restore records a warning and preserves that generation.
6. Reopen staging. Connect the linked computer and read its signed snapshot at the new epoch. Confirm the revoked device is absent. Verify a mint with the pre-restore grant is refused and a freshly minted grant works.
7. Record the restore point, archive cutoff, revision and provider results. Repeat before launch and quarterly using the restore runbook and IT-107.
8. In a staging fixture with a security-event backlog larger than 32 MiB, interrupt shipment after its first part. Verify the restore cutoff does not advance. Retry with R2 available and confirm the restore reads every event through the reported cutoff.
9. Run the **Cloud backups** workflow for staging with both kinds. Check that `cloud_backup_last_success_timestamp_seconds` in Grafana has the time of each run. Stop the schedule in staging for four hours and check that the security event backup alert fires.

[Cloud restore runbook](../../runbooks/cloud/restore.md)

10. In [drain mode](../../runbooks/cloud/restore.md#hold-ingress), verify both replicas stop. Wait one cron interval. Neither replica must restart.
11. In hold mode, check public HTTP 503 in English and Portuguese. Check that only the smoke credential permits requests.
12. Confirm the smoke reports the target revision and settings from both replicas. Remove maintenance and verify the public endpoint.
