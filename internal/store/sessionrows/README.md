# Saved session rows

The daemon uses one snapshot for saved sessions across profiles and workspaces.
The session manager adds live data after the reader applies the requested scope.
SQLite handles text search, label filters, label order and annotation filters.
It also handles reads during startup, after load errors and after three unsuccessful attempts to read a stable revision.

The loader counts all saved sessions before it reads their data in the same SQLite transaction.
Above 50,000 sessions, the daemon releases the snapshot and uses SQL for every catalog read.
A new commit or the periodic audit lets the loader check the limit again.

## How a write reaches readers

1. Each writer connection records the session and worktree IDs that its transaction changes.
2. The commit hook marks the revision as unstable.
3. The connection publishes the IDs after the driver call returns. This includes the last read or close of a `RETURNING` result.
4. The next reader starts a transaction and reads SQLite before it takes the changed IDs.
5. The reader compares the revision again. It discards a read that overlaps a commit.
6. The reader replaces the saved rows and rebuilds the indexes. A failed load retains the changed IDs.

Shared facts and more than 500 changed IDs require a full load.
After the 501st ID in a single cached execution, the writer suspends only the pre-update callback.
The commit and rollback callbacks remain active. The writer restores the callback before it releases the statement, including on errors.
Scripts, explicit prepared statements and row iterators keep all callbacks. A script can roll back one transaction and commit another.

This optimization depends on the pinned modernc driver.
Its dispatcher releases the registry lock before each callback. SQLite checks the current callback for each row.
Registration does not execute SQL. Recheck these properties and the bulk cases in `TestSessionRowPublication` on each driver upgrade.

Every ten minutes the daemon compares a full load with the snapshot.
It replaces the snapshot and logs `session_rows.drift` if another process changed the data.
The memory report estimates row storage from the saved structures and their payloads.

## Changes to the catalog

Update `sources.go` when a supported query reads another table or column.
Use the session or worktree key for local changes. Use the entire catalog for shared facts.
The registry resolves column positions after migration. Databases with different upgrade paths can have different column positions.

`TestSessionRowDependencies` compares the registry with SQLite plans for the readers and the loader.
`TestSavedSessionFacetContract` compares approval counts and attention results with SQL.
`TestSessionRowsPageContract` compares page and ancestor results with SQL.
`BenchmarkSessionRowWrites` compares 10,000 updates with and without hooks. The maximum overhead is 5%.
