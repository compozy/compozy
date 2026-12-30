---
id: APP-runtime-update-managed
area: APP
title: A managed runtime install gets a recommendation, never a write
persona: Dora
journey: J-desktop-update-moment
expected: With a package-manager-owned runtime (e.g. homebrew) and a newer version available, the update surface and the human output of `compozy update` show availability plus the exact command for that install, no binary is modified anywhere (mtime unchanged), and after the user updates through their channel the surface clears with no residual pending state.
entry_points: Settings → General → Updates in Chrome or the app on a managed-install home; GET /api/settings/update; compozy update --check; compozy update --check -o json
qa_status: untested
bug_ids:
fix_status: 
retest_status: 
fix_commits: 
evidence: docs/qa/reports/2026-08-17-electron-shell.md
last_report: docs/qa/reports/2026-08-17-electron-shell.md
overlaps: APP-runtime-update-app-owned
---

PRD stories: US-017 (AC-1 recommendation, zero writes; AC-2 clears after external update; EC-1
inconclusive detection → safe recommendation-only with the stated reason). BR-8
default-to-recommendation. Test ID: E2E-026; IT-018, IT-023; UT-065, UT-066, UT-069, UT-079–
UT-081, UT-112.

Per-OS evidence: the managed branch is walked with a real managed install shape on both release OSes
(macOS Homebrew; Linux package-manager or PATH-install fixture), capturing
the verbatim recommendation string, a binary mtime/hash comparison proving zero writes, and the
cleared surface after the external update. The inconclusive-provenance branch (marker hash
mismatch) is walked on at least one OS. Overlap: APP-runtime-update-app-owned owns the apply
branch (canonical for the shared update surface).

2026-11-12 boot window redesign (#1549): a managed runtime is never replaced, so this branch shows no Install or Upgrade data steps. If the app attaches to the managed runtime, the window stays centered on "Connecting to CompozyOS". Walk addition: confirm no version pill or step list appears for a managed runtime. Status reset to untested.

2026-12-25 update advice: the command must work as printed, because CompozyOS has no package repository and Go
refuses its module. Walk each install with a release that is older than the latest one, run the printed command
without a change, and confirm the new version with `compozy version`:

- `.deb` of the release: `curl -fLO <URL> && sudo apt install ./compozy_<version>_<arch>.deb`.
- `.rpm` of the release: `sudo dnf install <URL>`, or `sudo rpm -U <URL>` on a computer without dnf.
- `.pkg.tar.zst` of the release on Arch Linux: `curl -fLO <URL> && sudo pacman -U ./compozy-<version>-1-<arch>.pkg.tar.zst`. See APP-arch-linux-pacman-packages.
- Release binary in `$(go env GOPATH)/bin`: the hosted installer with `--version`, `--skip-bootstrap` and `--dir`.
  The binary at the same path changes, and the bootstrap does not run again.
- `COMPOZY_MANAGED=apt`: the repository command `sudo apt update && sudo apt upgrade compozy` stays.

Run `COMPOZY_LANG=pt-BR compozy update --check` too. The text is in Portuguese, and the command is the same.
