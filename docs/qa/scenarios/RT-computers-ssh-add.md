---
id: RT-computers-ssh-add
area: RT
title: Set up a remote computer over SSH
persona: Iris
journey: J-operate-remote-computers
expected: The controller verifies the release and host key, installs a persistent service, and connects over SSH.
entry_points: compozy computer add ssh, compozy computer setup, compozy service, Settings → Computers
qa_status: pending
---

The controller needs the signed release assets for the version under test. Before a pre-release walk, check that GitHub Releases serves `checksums.txt` and `checksums.txt.sigstore.json` for that tag. Record the installer step as pending until both are published.

1. Set up a fresh Linux VM with a user systemd session. Add its alias and `StrictHostKeyChecking accept-new` to the controller's SSH config. Record the VM's fingerprint independently.
2. Start SSH setup and decline the fingerprint. Confirm the setup stops, the Free slot is available, and no runtime or service was written to the VM. Repeat and accept the correct fingerprint. Verify release, install, service, link, and forward progress.
3. Verify `compozy service status --json` on the VM and `compozy computer status <name> --json` on the controller. Run `compozy session new --computer <name> --workspace '<absolute path on the VM>' --agent general` with a workspace registered on the VM. Send a prompt with `compozy session prompt <session_id> --computer <name> "<message>"`. Quit the controller as soon as the command confirms acceptance. Restart the controller and use `compozy session history <session_id> --computer <name> --json` to verify that the reply was recorded after the controller quit.
4. Interrupt a second setup before linking. Repeat the add command and verify it resumes at the first incomplete step. Cancel it and verify the slot becomes available before another add proceeds.
5. Rotate a trusted VM host key and verify the controller reports `ssh_host_key_changed`. Confirm the previously trusted key stays pinned.
6. Open an always-on agent's main session on the SSH computer.
   - Check the project name and the agent's main-session identity in the header.
   - Check the remote providers and models in the runtime selector. Select a runtime.
   - Reopen the session. Check that the selector shows the saved runtime.
   - Check that the report feed shows a report from the remote instance.
   - Open the `@` picker. Check the agent, session, and file results against the remote project.
   - Open an ordinary session on the same computer. Check that its transcript and outline show the remote conversation.
   - Check that Goal, clarification, composer commands, linked work, prompt queue, side chats, and inspector usage load.
   - Switch to a local session. Check that each window shows its own data.
   - Check the controller log for requests that contain a remote workspace or session ID. Check that each uses the computer bridge prefix.
7. With SSH connected and a lingering-service warning present, enable Auto, turn off local execution, and start a session for a matching project. Verify Auto selects the SSH computer when its resources allow the session.
8. With an incompatible SSH computer, interrupt the controller's connection to GitHub Releases and
   start the update from Settings. Verify that the alert links to the releases and directs the
   operator to check the connection on the computer running CompozyOS. Restore access and retry.
9. Use a computer with SSH as its only route. Interrupt the active tunnel twice within ten minutes.
   Restore SSH after each interruption. Check that the computer reconnects within seconds without using **Reconnect**.
   Check the controller log for a `computers.route_drop` event with a cause for each interruption.
10. Repeat on a computer with SSH and an unavailable hosted route. Check that SSH reconnects within seconds.
    Enable the hosted route and repeat. Check that the controller selects the hosted route after the second interruption.
11. Use a remote user whose login shell is `fish`. Run the SSH add command.
    Check that every step completes and the SSH route connects. Run `compozy computer remove <name>`.
    Check that the remote service and runtime are removed.
12. Make one remote step fail, for example remove execute permission from the remote runtime during install.
    Check that the error names the failed step, the exit status, and the last stderr line.
    Check that `compozy computer setup status <setup_id> --json` returns the same `step` and `details`.

13. Use a host that accepts only a password. Run the SSH add command from a macOS or Linux controller.
    Check that the setup asks for the password one time and that the computer connects.
    Check that `<COMPOZY_HOME>/ssh/setup` is empty after the setup ends.
    Repeat, and wait 90 seconds before the answer. Check that the setup continues.
    Keep **Settings → Computers** in a background tab. Start another setup from an agent.
    Return after 30 seconds. Check that the pending prompt appears and the countdown includes the elapsed time.
    Close the prompt stream in the lab. Reopen the setup page and confirm that the next prompt arrives once.
14. Start a turn on the password host. Restart the controller without an SSH key in the agent.
    Check that the computer is offline with the code `ssh_auth_failed` in `compozy computer status <name> --json`.
    Check that Settings names the missing key or agent in English and in Portuguese.
    Run `compozy computer update <name>` and enter the password one time. Check that the computer connects,
    that the service PID on the host stays the same, and that the turn continues.
15. Restart the controller again. Install and load an SSH key for the host, then select **Retry now**.
    Check that the computer connects within seconds without a prompt.
16. On the SSH host, create the directory `~/.compozy/runtime/.ssh-setup-lock` and start the SSH setup.
    Check that step `install` fails after four minutes with the code `ssh_install_busy`.
    Check that Settings shows the message in English and in Portuguese.
    Set the time of the directory to 20 minutes ago with `touch -d` or `touch -t`, then repeat the setup.
    Check that the install continues after some seconds and that the directory is gone.

### Desktop daemon and user service

1. Open the desktop app on a Linux host with no user service. Confirm its daemon runs as an internal child.
2. Start SSH setup from the controller. Check that step `service` reports `service_daemon_conflict` with recovery instructions.
3. Check `systemctl --user show compozy.service -p MainPID -p NRestarts` twice, at least five seconds apart.
   Check that the restart count stays constant. Check that `compozy service status --json` reports `running: false`.
4. Quit the desktop app on the host. If its daemon still runs, run `compozy daemon stop` there.
   Repeat the SSH add command.
5. Check that the computer connects. Compare the PID from `compozy status --json` with the systemd `MainPID`.
6. Reopen the desktop app. Check that the PID stays the same and no internal child starts.
7. Quit the desktop app and stop the unit with `systemctl --user stop compozy.service`.
   Reopen the app. Check that systemd starts the daemon and that the app attaches to the new `MainPID`.
8. Run `compozy computer update <name>` from a controller with a newer release. Check that the new service PID owns the home.
   Run the command again. Check that the service PID stays the same.
9. Repeat the conflict, resume, and attach checks on macOS. Read the PID with
   `launchctl print "gui/$(id -u)/com.compozy.daemon"`.
10. Open a newer app while a compatible legacy desktop runtime runs as a user service.
    Check that bootstrap keeps the service PID and active turns.
11. Drain and stop the legacy service after its turns finish. Reopen the newer app.
    Check that the user service starts the bundled runtime.
12. Start a turn on a service daemon that supports coordinated restart. Open a newer app with a newer bundled runtime.
    Check that a replacement service PID owns the home and that the turn resumes.

E2E-002 trusts the SSH host key, starts a session on the new computer through Run on, and verifies the reply to `echo` and the computer name in the sidebar. E2E-003 adds an account-linked computer and finds one of its sessions in the project-grouped sidebar and Search, including when the controller has no local projects.

Walk this scenario after the Remote Computers slices are integrated.

### Host identity at small widths

At 360 px, pick a long SSH alias. Compare the complete user, host and port on selection and in the
progress view. Try the first connection and changed-key fixtures. Verify that the old and observed
fingerprints stay separately labeled, retain left-to-right chunk order in both layout directions
and copy their original values. Keep the blocked connection blocked and the explanation visible.
Check that a failed step and its action remain readable together.

- Start an SSH connection that requests a password. Check that the countdown starts at two minutes.
  Hide the tab, then return to it. Confirm the timer reflects elapsed time and the dialog does not name a fixed release.

### Live setup and update data

1. Open **Add computer** and select **Link with a command**. Verify that the list stays empty until the daemon detects a computer.
2. Inspect the SSH prompt. Compare its host key with the key from the target VM.
3. Select a provider in **Computer details**. Start sign-in and verify that the target terminal supplies the device code.
4. Start an update. Compare each step and error with the setup status from the controller.
