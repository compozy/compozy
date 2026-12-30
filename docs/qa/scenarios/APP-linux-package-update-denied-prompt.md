---
id: APP-linux-package-update-denied-prompt
area: APP
title: Recover when the .deb or .pacman update password prompt is refused
persona: Bruno
journey: J-desktop-update-moment
expected: Dismissing the pkexec password prompt, running pkexec without a polkit agent, or having no pkexec so non-interactive sudo cannot ask leaves the app open and usable on its current version, records a failed attempt with the installer error and no host paths, shows the localized manual install command and the release link in Settings, and keeps Retry update available.
entry_points: Settings → General → Updates in the app; product menubar update indicator; compozy update status -o json
qa_status: untested
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: APP-linux-deb-app-update; APP-linux-pacman-app-update; APP-update-recovery-state
---

Spec: `desktop-linux-package-update` (issue #2686), US-003 and US-003.EC-1. Test IDs: UT-010,
UT-011 (`desktop/src/update/__tests__/electron-installer-policy.test.ts`,
`desktop/src/update/__tests__/package-install.test.ts`), IT-001
(`desktop/src/update/__tests__/app-update-consumer.test.ts`), UT-012, UT-013
(`web/src/systems/settings/lib/__tests__/update-presentation.test.ts`, `web/src/routes/_app/settings/__tests__/-general.test.tsx`).

Setup: the `.deb` install from `APP-linux-deb-app-update` on release N with N+1 published. Open a
session with unsent composer text before you start.

1. Click **Update** and dismiss the password prompt (Cancel). The prompt appears before the
   unsaved-edits question, so the window never closes for it.
2. The app window stays open on N and stays responsive while the prompt is open. The session and its unsent text are intact, and the daemon
   still answers `compozy status`.
3. `compozy update status -o json` reports `app.status: failed`, `app.package_type: deb`, and
   `app.last_error` naming the installer error (for example "Command pkexec dpkg exited with code 126: Error executing command as another
   user: Request dismissed")
   with no home or cache path. `consecutive_failures` increased by one. No operation remains in
   `installer-handoff`.
4. Settings shows "Update failed", "The update didn't finish. Install the update manually:", the
   command `sudo apt install ./CompozyOS-<N+1>-linux-x64.deb` with a copy button, a download button
   for that package, and the release link. Copy the command and confirm the clipboard text.
5. Switch the interface language to Português (Brasil). The sentences translate; the command,
   package name and URLs stay verbatim.
6. The app does not retry on its own. Click **Retry update** and enter the password: the update
   completes as in `APP-linux-deb-app-update`.
7. pkexec without a polkit agent: the app runs `pkexec --disable-internal-agent`, so pkexec never
   falls back to a terminal prompt. In a disposable VM, log in to a window manager session that
   starts no polkit agent (for example Openbox without `polkit-gnome` or `lxpolkit`), keep
   `pkexec` installed, and click **Update**. pkexec fails at once with exit code 127 and
   "No authentication agent found."; steps 2–4 hold with that error.
8. No pkexec: in a disposable VM run `sudo apt remove pkexec` (Ubuntu 24.04 ships it separately
   from polkitd), confirm `command -v pkexec` prints nothing, and click **Update**. The app runs
   `sudo -n dpkg -i …`, which fails at once with "sudo: a password is required"; steps 2–4 hold
   with that error. A user with passwordless sudo updates without a prompt instead.
9. Leave the prompt open for more than three minutes, then dismiss it. The failure is still
   recorded as in step 3 (the update lease keeps renewing while the prompt is open).
10. pacman (pending #2685): on an Arch `.pacman` install the command is
   `sudo pacman -U https://github.com/compozy/compozy/releases/download/v<N+1>/CompozyOS-<N+1>-linux-x64.pacman`
   and no separate download button appears. An `.rpm` install shows only the release link.
