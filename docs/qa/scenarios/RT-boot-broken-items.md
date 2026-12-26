---
id: RT-boot-broken-items
area: RT
title: Start CompozyOS and work in the other projects while one item is broken
persona: Dora
journey:
expected: One broken project, profile, agent, skill, Loop, hook, extension folder or session never stops the daemon and never blocks the other projects. compozy doctor and compozy status name the item, its path and the cause. The item loads again after its correction, without a restart. A session loads again at the next start.
entry_points: compozy daemon start; compozy daemon restart; compozy doctor; compozy status -o json; $COMPOZY_HOME/logs/compozy.log
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-log-evidence; APP-runtime-update-app-owned; LP-invalid-snapshot-boot-isolation; ET-profile-extension-agent-skill-isolation
---

Use an isolated home with two registered, disposable projects, A and B. Give project A one agent, one
skill, one Loop, and one `tool.pre_call` hook that denies a tool. Give project B one agent.

## Broken project during a session

1. Start a session in project A. Check that the hook denies the tool.
2. Write an invalid line in `.compozy/config.toml` of project A. Do not restart the daemon.
3. Check that the hook still denies the tool in the running session.
4. Check that a new session in project B starts, and that an edit of its agent has an effect.
5. Check that a new session in project A fails with the path and the cause.

## Broken project at the start

1. Restart the daemon. Check that it reaches `ready` and that project B works.
2. Run `compozy doctor`. Check that a warning names project A, its path and the cause.
3. Run `compozy status -o json`. Check that `config.status` is `warn` and that `config.diagnostics` has one
   entry for project A.
4. Check that `compozy.log` has one `daemon: source held back` line for project A.
5. Correct the file. Wait 10 seconds. Check that `compozy doctor` shows no warning, that the log contains
   `daemon: source no longer held back`, and that a new session in project A starts.
6. Repeat the steps with an invalid `.compozy/mcp.json`, and with an invalid hook declaration.

## Broken agent, skill and Loop

1. Make the front matter of one personal agent and of one personal skill invalid. Restart the daemon.
2. Check that the other personal agents and skills are available, and that `compozy doctor` names both files.
3. Make the definition of one Loop invalid. Check that its published version stays in the catalog and that
   `compozy doctor` names the file.
4. Correct each file. Check that the warnings go away. Delete the Loop file. Check that the Loop goes away.

## Broken extension and unreadable Loop folder

1. Link a development extension to project A. Give it one hook whose `matcher.workspace_id` is the ID of project
   B. Restart the daemon. Check that it reaches `ready`, that the hook does not run, and that the hooks of the
   other extensions and projects run.
2. Remove the read permission of one Loop folder in project A. Edit a Loop of project B. Check that the catalog
   shows the edit without a restart. Restore the permission.

## Damaged sessions at the start

1. Create four sessions, stop them, and stop the daemon. Copy their folders to a safe place.
2. In `$COMPOZY_HOME/sessions`, replace the first 100 bytes of the `events.db` of session A with zeros, move the
   `events.db` of session B away, and add the version `99990101000000` to the table `goose_db_version_session` of the
   `events.db` of session C. Leave session D unchanged. Record the checksum of the files of A and C.
3. Start the daemon. Check that it reaches `ready` and that session D accepts a prompt.
4. Run `compozy doctor --only runtime.session_recovery`. Check that three warnings name the sessions A, B and C,
   with a different cause and a next step. Check that `compozy.log` has one `daemon: session held back` error for
   each of them.
5. Check that the checksums did not change. Stop the daemon, restore the folders, and start it. Check that the
   probe reports no held session and that the four sessions open with their history.
6. Stop the daemon and remove the read permission of every `events.db`. Check that the start stops and that the
   error names the storage of the sessions. Restore the permissions.
7. Let a session start a child session that has a time limit and does not stop with its parent. Stop the parent and
   damage its `meta.json`. Wait for two minutes. Check that the child still runs, that the log has one
   `daemon: spawn parent unreadable` warning, and that the child stops at its time limit.
8. Stop the daemon and give the `meta.json` of session D a `worktree_id` that does not exist. Start the daemon.
   Check that it reaches `ready`, that the log has one `daemon: session held back` error with the step
   `catalog_reconcile` for session D, and that the probe names it. Restore the file.

## Session schema after an interrupted update

1. In an isolated home, keep a stopped session with a transcript at schema 18.
2. Back up the complete home. Upgrade the session to schema 19 and stop the daemon.
3. Use a binary with matching global streams and a session migration stream that ends at 18.
4. Check that the service reports `schema_ahead` for this session and preserves its database files.
5. Stop the daemon. Install the compatible version and start it with the same home.
6. Run `compozy doctor --only runtime.session_recovery`. Verify that the session opens with the original transcript.

## Folders without an owner in the extension directory

1. Stop the daemon. Add a folder to `$COMPOZY_HOME/extensions` that belongs to no installed extension.
2. Add a folder `<name>.compozy-backup-<nanoseconds>` for an extension that is not installed. Start the
   daemon.
3. Check that the daemon reaches `ready`, that both folders have a `.compozy-orphan-` name, and that
   `compozy doctor` shows them.
4. Edit one file of an installed extension and restart the daemon. Check that the folder stays in its place.

## Invalid user configuration

1. Write an invalid value in `$COMPOZY_HOME/config.toml` and restart the daemon. Check that the start stops
   with the path and the cause.

## Hook with a secret

1. Declare a hook with only `secret_env`, and no `env`. Check that the hook process gets the secret.
2. Remove the secret from the vault. Cause the hook again. Check that the daemon continues to run and that the
   hook fails with an error that does not contain the secret.

Owning suites: `TestHeldSourceTracker`, `TestAgentSkillPublisherHoldsBrokenSources`, the hook binding, tool,
MCP and Loop publisher suites of the daemon package, the skills watcher suite, and the status and doctor
handler suite. For sessions: `TestBootSessionRepair`, `TestBootSpawnReaper`, `TestSpawnReaperLiveInventory`,
`TestManagerSessionHealthRecovery`, `TestReconciliationNamesRefusedSession` and `TestSessionRecoveryProbe`.
