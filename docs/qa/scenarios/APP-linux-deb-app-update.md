---
id: APP-linux-deb-app-update
area: APP
title: Update a .deb-installed desktop app in place
persona: Bruno
journey: J-desktop-update-moment
expected: A desktop app installed from the release .deb plans the CompozyOS-<version>-linux-x64.deb asset, downloads and verifies it against the signed checksums.txt digest, asks for the system password, installs the package and restarts on the new version.
entry_points: Settings → General → Updates in the app; product menubar update indicator; compozy update; compozy update status -o json
qa_status: untested
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: APP-app-auto-update; APP-linux-package-update-denied-prompt
---

Spec: `desktop-linux-package-update` (issue #2686), US-001. Test IDs: UT-001, UT-002, UT-005,
UT-006, UT-007, UT-008 (owning suites: `internal/update/manager_check_test.go`,
`desktop/src/state/__tests__/app-state.test.ts`). The real polkit prompt and dpkg install are not
available in CI; this scenario owns them.

Setup: Ubuntu 24.04 x64 with a polkit agent (a normal GNOME session). Install release N from
`CompozyOS-<N>-linux-x64.deb` with `sudo apt install ./CompozyOS-<N>-linux-x64.deb`. Release N+1
publishes the `.deb`, the AppImage and `checksums.txt`.

1. Open the app. Confirm `~/.compozy/app.json` contains `"package_type": "deb"`.
2. Run `compozy update --check -o json`. Confirm `app.package_type` is `deb` and the app track
   offers N+1.
3. Click **Update** in Settings. The operation records the asset
   `CompozyOS-<N+1>-linux-x64.deb` (`update.app.*` events, `~/.compozy/logs/update-history.jsonl`);
   no AppImage is downloaded.
4. The polkit password prompt appears while the window stays open and responsive. It names the
   system shell (`/usr/bin/sh` or `/bin/sh`) as the program, because the app copies the package
   into a root-owned directory and checks its sha256 before installing it. Enter the password.
   While it runs, `/var/tmp/compozy-update.*` holds the copy; it is gone afterwards. Only then does the app ask to restart (unsaved edits ask first); accept it.
5. The app closes, `dpkg -s compozyos` reports N+1, and the app reopens on N+1. The update status
   reports `updated` and `consecutive_failures` resets.
6. Stay: from N again, leave unsent composer text, click **Update**, enter the password, then
   choose **Stay** at the unsaved-edits question. The app keeps running N with the text intact,
   `dpkg -s compozyos` already reports N+1, and the update status shows "Restart deferred" without
   counting a failure. Quit and open the app: it starts on N+1 and the update status reports the
   app current.
7. Quit during the prompt: from N again, click **Update** and, while the password prompt is
   open, quit the app (Ctrl+Q or the tray). Quit asks the page to close first, so the window closes
   at once (after the unsaved-edits question, if any); the password prompt stays open and the app
   process waits for its answer. Enter the password: the process exits without restarting, and the next
   launch starts N+1 and reports `updated`. Repeat and dismiss the prompt instead: the process
   exits only after the update status records the failed attempt.
8. Repeat with an AppImage install of N: the plan still names the AppImage (regression guard).

Edge: a release without the `.deb` fails the plan with "does not publish
CompozyOS-<N+1>-linux-x64.deb" and never falls back to the AppImage.
