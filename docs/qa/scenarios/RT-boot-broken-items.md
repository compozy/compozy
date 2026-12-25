---
id: RT-boot-broken-items
area: RT
title: Start CompozyOS and work in the other projects while one item is broken
persona: Dora
journey:
expected: One broken project, profile, agent, skill, Loop, hook or extension folder never stops the daemon and never blocks the other projects. compozy doctor and compozy status name the item, its path and the cause. The item loads again after its correction, without a restart.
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
handler suite.
