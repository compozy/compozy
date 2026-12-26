# Restore Compozy Cloud

Neon Launch retains seven days of point-in-time recovery. The hourly security log and nightly Postgres custom-format dump are stored separately in each environment's R2 bucket. The bucket lock `retain-30d` protects objects for 30 days. The lifecycle rule `expire-31d` expires them on day 31 and aborts incomplete multipart uploads after one day.

Set up the `cloud-backups-staging` and `cloud-backups-production` GitHub environments for unattended jobs on `main`. Bind the matching environment's `COMPOZY_CLOUD_NEON_DIRECT_URL`, `COMPOZY_CLOUD_R2_ENDPOINT`, `COMPOZY_CLOUD_R2_BACKUP_BUCKET`, `COMPOZY_CLOUD_R2_ACCESS_KEY_ID` and `COMPOZY_CLOUD_R2_SECRET_ACCESS_KEY`. Use the bucket-scoped credentials. Keep the production deploy reviewer on the separate `production` environment. Bind also the variables `COMPOZY_CLOUD_GRAFANA_PROM_URL` and `COMPOZY_CLOUD_GRAFANA_PROM_USER` and the secret `COMPOZY_CLOUD_GRAFANA_PROM_TOKEN`. With them, each job reports its success, and the [backup alerts](monitoring.md) find a job that stopped. Check the latest successful dump and hourly shipment during on-call handover.

## Cut over

A missing hosted tunnel can leave its CNAME in DNS. The finalizer confirms missing IDs with Cloudflare before it retires a generation.
If a lease, takedown or generation change prevents retirement, the finalizer logs the computer ID and generation.
Check the lease and takedown status before you repair the route.
The next authorized connector request provisions the same hostname again. Check the DNS target before you resolve a conflicting record.

1. Put the cloud custom domain in maintenance and drain both cloud replicas. Refuse writes and close existing control links before changing the Neon endpoints. Pause the scheduled backups so the archive writer stays on the original database until it has shipped the final batch.
2. Take a final security log shipment from the original branch. Run `compozy-cloud backup security-events` with the direct URL and R2 bindings. Save its RFC 3339 output as the archive cutoff. The command publishes coverage after every part is durable. Keep `security-events/` and `security-event-parts/` under the same retention and object-lock policy. If the original branch is unavailable and a verified archive cannot cover the last write window, keep ingress closed and account for the missing revocations before resuming service.
3. Restore the chosen point to an isolated Neon branch. For R2 recovery, download the protected dump over TLS and restore it to an empty isolated database with `pg_restore --exit-on-error --no-owner --no-acl`. Use the UTC time embedded in the dump object key as the conservative restore point. Apply current cloud migrations with `compozy-cloud migrate up`.
4. Set `COMPOZY_CLOUD_NEON_DIRECT_URL` to the restored direct endpoint. Keep the same environment's R2, Stripe and Cloudflare credentials.
   Supply `COMPOZY_CLOUD_REVENUECAT_API_KEY` and `COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION` for store billing.
   Preserve the environment's `COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES` policy.
   Missing RevenueCat credentials stop a restore with a mobile device, purchase intent, store subscription or archived store purchase. Run the finalizer with the original cutoff and chosen point.

   ```bash
   export COMPOZY_CLOUD_RESTORE_ARCHIVE_THROUGH="$archive_cutoff"
   compozy-cloud restore finalize --restore-point "$restore_point"
   ```

   The finalizer bumps every account's security epoch by 1,000, revokes device and web sessions and invalidates pending sign-in credentials. It removes account-token installations with post-point activity, reapplies archived revocations and deletion tombstones, replays Stripe and sweeps Cloudflare. Retry a failed attempt with the same point and cutoff. The epoch change is recorded transactionally and applies once. The finalizer also deletes every push registration, so phones get alerts again after the next sign-in.
   The finalizer also restores unexpired complimentary grants. It reads RevenueCat for restored mobile accounts, store records and accounts with archived events.
   An incomplete grant produces a `cloud_restore_grant_skipped` event. Check its `event_id` against the archive before you issue a replacement.
   The finalizer ends complimentary grants when account deletion starts.
   Each restore issues at most five subscriber reads per second. A failed read keeps ingress closed.
   When RevenueCat is disabled, a generic archived event alone does not require credentials.

   Save the missing-account table with the incident record. The finalizer records one `cloud_restore_missing_account` event for each row.
   `stripe` identifies an active subscription at a configured Pro price. `store_archive` indicates a previous store purchase.
   `archive` only confirms that an account existed. Check the original provider and account records before you determine the billing status.
   Preserve the original RevenueCat customer and purchase history. A subscriber request can create a customer for an unknown ID.
   Resolve ownership with the affected customer and store support before any transfer. A new sign-in alone cannot transfer a store purchase.

5. Set the deploy environment's `COMPOZY_CLOUD_EXPECTED_RESTORE_POINT` to the chosen point. Point both pooled and direct Neon bindings at the restored branch and deploy the verified release while ingress is held. The service verifies the completion receipt before opening its listener. Remove the maintenance gate after readiness and a test computer reconnect confirm the new epoch. Resume backup jobs against the restored branch and record a fresh security log receipt.

Use an R2 dump within Stripe's 30-day event history window. Keep the failed database and receipts available for incident review under the normal retention policy.

Related evidence [Staging restore drill](../../qa/scenarios/RT-cloud-restore-drill.md).

## Hold ingress

Run the commands in `infra/cloud-edge` with the pinned Wrangler. Use `target=(--env staging)` for staging. Use `target=()` for production.
Provide an independent temporary token at the Wrangler prompt. Set the same secret in the target GitHub environment. Never put the token in a command argument.

```bash
bunx --no-install wrangler secret put EDGE_MAINTENANCE_TOKEN "${target[@]}"
printf drain | bunx --no-install wrangler secret put EDGE_MAINTENANCE "${target[@]}"
```

Wait for the next scheduled stop. Confirm both containers stopped and the public endpoint returns HTTP 503. Complete the restore before you allow smoke traffic.

```bash
printf hold | bunx --no-install wrangler secret put EDGE_MAINTENANCE "${target[@]}"
```

Deploy with the temporary GitHub secret. Only requests with the matching `X-Compozy-Maintenance-Token` header can enter during the hold. The scheduled handler starts no containers in either mode.
After both instances pass the smoke check, restore public traffic and remove the temporary secret from GitHub.

```bash
bunx --no-install wrangler secret delete EDGE_MAINTENANCE "${target[@]}"
bunx --no-install wrangler secret delete EDGE_MAINTENANCE_TOKEN "${target[@]}"
```
