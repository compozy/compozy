---
id: RT-backup-restore-move-uninstall
area: RT
title: Back up, restore, move and remove an installation with the documentation alone
persona: Dora
journey:
expected: An operator who has only the public documentation can copy a complete home, restore it with readable sessions and working stored secrets, move it to another computer with its projects, and remove CompozyOS with no service, process or key left.
entry_points: /docs/operations/backup-and-restore; /docs/operations/upgrade-and-rollback; /docs/operations/uninstall; /docs/operations/production; compozy uninstall; compozy service uninstall; compozy account logout --unlink; compozy vault key migrate
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: APP-start-installed-daemon; RT-upgrade-loop-substrate-retirement; RT-daemon-restart-continuation
---

Use disposable homes and computers. Follow the pages word for word, and record each step that needs knowledge that
is not in the page.

1. In an isolated home, store a provider key in the Vault, run a session with an attachment, add a project, and
   leave a change without a commit in a managed worktree. Do the backup of the complete home. Check that the copy
   contains `vault.key`, `session-attachments/`, `workspaces/`, `profiles/` and the worktree.
2. Do **Test a backup**. Each database shows `ok`, and the modification times of the original backup do not change.
3. Change the present home, then do **Restore a backup** with the same `COMPOZY_HOME`. The old session opens, a new
   session with the stored provider key gets an answer, and the changed home stays in `.before-restore`. Do the
   restore commands again. They stop, and the home does not change.
4. Remove `vault.key` from a second copy and restore it. The commands report the missing file before the daemon
   starts.
5. Do the backup for a running daemon while a session streams text. Restore it to a separate computer. Sessions and
   secrets open. Compare the missing data with the list in the page.
6. Repeat the restore with `key_provider = "os-keyring"` on a second computer or operating system user. The daemon
   does not start with a new key. `compozy vault key migrate` with the retained `vault.key` verifies all records.
7. Move the home and one project to a second computer at the same paths. The sessions stay with the project. Repeat
   with a different project path and a symbolic link at the old path.
8. Install the user service and the desktop app. Do each step of **Uninstall CompozyOS** without deletion of the
   data. The checks of step 8 of the page show no command, process or service file, and the home stays. Install
   again, and open an old session.
9. Leave an untracked file in a managed worktree. Run `compozy uninstall --purge --force`.
   Verify refusal and compare the file with the original. Save it outside the test home.
   Repeat in a test home from before the worktree registry. Verify refusal until you move the file.
   Verify that an unreadable database blocks the purge.
   Repeat with a registered custom checkout inside the home. Change the placement folder and verify refusal again.
   Repeat with an ignored `.env` file that an agent writes during shutdown. The service registration and the file stay intact.
   Repeat with `--discard-worktrees`. The test home disappears and the source projects stay intact.
10. On Windows, do the backup, the restore and the uninstall with File Explorer. Open the paths in
    **Windows launch failures**.
11. Read both pages in Brazilian Portuguese. The steps, commands and warnings are the same.

## Interrupted restoration

Use a separate disposable home for each case. Stop the app, user service and daemon.
Keep an independent copy of the original home and the complete backup. Include a hidden file and a filename with spaces.

1. Interrupt the copy into the private directory. Verify that the active home and backup still match their original files.
2. Change one staged session file before comparison. Verify that comparison fails before either rename.
3. Interrupt the procedure after the first rename. Confirm the original path is absent and `.before-restore` contains the original home.
4. Repeat with a partial home at the original path. Include a unique uncommitted worktree file.
5. In both cases, follow the recovery instructions. Verify the original home before you retry. Confirm the partial file survives separately.
6. Restore from the untouched backup. Wait for `home_ready` and compare all database files before startup.
7. Start the daemon and verify sessions and the Vault as in step 3 of the main walk.
   Repeat recovery in Brazilian Portuguese.
