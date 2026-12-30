---
id: APP-linux-pacman-app-update
area: APP
title: Update a .pacman-installed desktop app in place
persona: Bruno
journey: J-desktop-update-moment
expected: A desktop app installed from the release .pacman plans the CompozyOS-<version>-linux-x64.pacman asset, verifies its signed digest, asks for the system password, installs it with pacman and restarts on the new version.
entry_points: Settings → General → Updates in the app; product menubar update indicator; compozy update status -o json
qa_status: untested
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: APP-linux-deb-app-update; APP-linux-package-update-denied-prompt
---

Pending compozy/compozy#2685: no release publishes `CompozyOS-<version>-linux-x64.pacman` yet
(the desktop build targets are the AppImage and the `.deb`). Do not walk this scenario until a
release built after #2685 carries that asset.
Until a release carries that asset, a pacman install fails the plan with "does not publish
CompozyOS-<version>-linux-x64.pacman" by design (US-002.EC-1).

Spec: `desktop-linux-package-update` (issue #2686), US-002. Test IDs: UT-002, UT-003
(`internal/update/manager_check_test.go`), UT-007 (`desktop/src/state/__tests__/app-state.test.ts`).

Setup: Arch Linux x64 with a polkit agent. Install release N with
`sudo pacman -U CompozyOS-<N>-linux-x64.pacman`. Release N+1 publishes the `.pacman`.

1. Confirm `~/.compozy/app.json` contains `"package_type": "pacman"` and
   `compozy update --check -o json` reports `app.package_type: pacman`.
2. Click **Update**. The operation records `CompozyOS-<N+1>-linux-x64.pacman`.
3. Accept the restart and enter the password. `pacman -Q compozyos` reports N+1 and the app
   reopens on N+1 with status `updated`.
4. Against a release without the `.pacman` asset, the plan fails with the "does not publish"
   error and Settings shows the manual `sudo pacman -U <release package URL>` path only after a
   failed install; no other package format is downloaded.
