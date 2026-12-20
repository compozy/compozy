# 0002. Share persistent browser profiles across projects

## Decision and authority

The Browser Cookies Scope lead recorded operator sign-off for a clean reset in decision Q6-b of swarm `sw_khbrt`, brief 3.
This exception to SD-013 covers the browser data listed below for upgrades from v0.8.12 and v0.8.13.

One computer and one CompozyOS profile define the catalog, recent addresses and Vault origin rules.
Within that catalog, each persistent browser profile has one cookie jar and one active runtime lease.
Agents in any project can use that account. A workspace no longer isolates a signed-in account.
Workspace-scoped app tokens with Browser access use shared profiles on authorized tabs but cannot administer profiles or read the aggregate Journal.
Use separate CompozyOS profiles for separate trust boundaries. Incognito tabs use independent temporary storage.

## Migration notes

Migration `00263_schema.sql` is forward-only under CompozyOS policy, so back up `$COMPOZY_HOME` before upgrading for point-in-time rollback.
Migration `00263` merges Vault origins for each CompozyOS profile and secret reference.
It removes duplicates, sorts the origins and retains the earliest creation time and latest update time.
This union widens access. A previously project-specific origin can receive the same secret from another project or User.
Review the resulting grants in **Settings → Browser**. The receiving frame must still match an authorized origin.

On first start, the daemon retains the default profile and every distinct named slug.
The latest update determines the name. The alphabetically first name wins a tie.
Existing catalogs can exceed 24 named profiles. Creation stops at the limit.

The daemon discards workspace cookie checkpoints and recent addresses. It removes legacy headless Chromium directories under `browser/profiles`.
Electron removes the old partition storage and `browser-partitions/<hash>.json` grants. Operators must sign in again.
The daemon queues each partition purge and records completion per source database in one global transaction.
An incomplete source remains eligible for another attempt. The daemon reports the error and continues startup.

## Ownership and recovery

User owns tabs opened directly from All Projects. Project actions retain the project that owns the item.
Tabs, journal entries, downloads and annotations retain their owner. Project deletion retains the shared catalog and grants.
Start and Journal discard old project pins on the global desktop. Tab routes retain their owner.

A generation comparison in `compozy.db` commits a runtime switch or clear.
Workspace writes follow that commit. Reconciliation closes retired tabs and restores the committed runtime.
Clear and delete record pending Chromium cleanup in the same transaction, even if the browser profile no longer exists.
Startup retries directory removal. Chromium cannot reuse the directory while cleanup remains pending.
The desktop cannot reuse a partition before it acknowledges the purge.

## Compatibility

In v0.8.14, use profile routes without the workspace prefix for profiles, imports, recent visits and Vault policies.
The workspace aliases affect the entire profile, including PUT and DELETE.
Profile commands ignore `--workspace`. Extensions can omit `workspace_id` from `browser/profiles/list`.
Keep the legacy Vault DTO field and warn callers that still select a workspace.

Remove those aliases, deprecated selectors and the Vault DTO field in v0.8.15.
That release can retire the reset journal, staged purge recovery and legacy workspace profile and recent URL tables.
