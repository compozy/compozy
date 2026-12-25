# 0003. Upgrade idle session histories on first access

## Decision

A start verifies sessions that need restart, repair, instance recovery, or an unresolved action.
The storage worker can process other stopped sessions after the daemon accepts reads.
Session metadata remains available during the upgrade. The first history reader can migrate the database before the worker reaches it.

Startup keeps a fixed progress total. It counts a session after verification, reuse of a proof, or transfer to the worker.
A transfer never certifies a database. The daemon reports each category separately.
The normal recovery pass still reads any rewind receipt without a current proof before it resumes work.

## Reader boundaries

The session manager tries the read-only opener first. A behind schema enters the same owner-checked upgrade as startup.
Concurrent calls for one session share that operation. After the migration, the manager resolves the session again.
Usage, budget and metadata readers outside the manager can upgrade only an existing database with the expected owner.
The read-only SQLite opener never changes a file.

Invalid owners, corrupt files, unrecognized histories and newer schemas remain refusals.
The worker records recovery failures for `compozy doctor` and prevents conversion of those histories.
It processes one history at a time, yields between operations, and stops during shutdown.
Deletion or a live writer can end an attempt. The next startup checks any session without a proof.

## Reuse across releases

The session profile includes `bootSessionCheckVersion`, the transcript projection version and the complete session migration head.
Increment `bootSessionCheckVersion` when owner verification, rewind checks, restart detection or repair behavior changes.
The catalog profile includes `reconcileCheckVersion` and the global migration head.
Increment `reconcileCheckVersion` when metadata decoding, catalog comparison or reconciliation behavior changes.

A new build can reuse a proof only when the relevant profile and file evidence still match.
Catalog proofs also require a matching digest of the reconciled columns.
A different profile or an old build-specific key invalidates existing proofs.
The daemon saves a background proof only after identical file observations surround a successful check.
Files with no reliable identity never receive a reusable proof.

## Compatibility

This change retains the existing migration streams, public routes and stored session format.
Preserve the complete home and all SQLite sidecars for recovery.
No action, new configuration, or deletion of session history is required.
