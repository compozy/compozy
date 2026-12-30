---
id: APP-arch-linux-pacman-packages
area: APP
title: Install and update CompozyOS on Arch Linux through pacman
persona: Lea
journey: J-desktop-first-run
expected: On a clean Arch Linux system, `sudo pacman -U` installs the release CLI package `compozy-<version>-1-<x86_64|aarch64>.pkg.tar.zst` and the desktop package `CompozyOS-<version>-linux-x64.pacman`; `compozy version` prints the release and the app opens; the `.desktop` entry and the `compozyos://` handler register; with an older pacman-installed CLI, `compozy update --check` reports `install_method` `pacman`, never writes the binary, and prints `curl -fLO <URL> && sudo pacman -U ./<package>` for the package of the runtime architecture, which upgrades the CLI when run as printed.
entry_points: GitHub release assets on Arch Linux (x86_64 and aarch64); sudo pacman -U; compozy version; compozy update --check; compozy update --check -o json; GET /api/settings/update
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: APP-runtime-update-managed; APP-install-first-run-provision; APP-appimage-fuseless-launch
---

qa-impact: 2026-12-30 (#2684) releases add an nfpm `archlinux` package for the CLI (amd64 and arm64)
and an electron-builder `pacman` package for the x64 desktop app. The update manager detects pacman
ownership with `pacman -Qqo` for `/usr/bin/compozy`, `/bin/compozy` and `/usr/local/bin/compozy`, and
`COMPOZY_MANAGED=pacman|arch|archlinux` declares it.

Walk:

1. On a clean Arch Linux x86_64 system (a container is enough for the CLI), download the CLI package
   and `checksums.txt` from the release, compare the hash, then run
   `sudo pacman -U ./compozy-<version>-1-x86_64.pkg.tar.zst`. Confirm `pacman -Qi compozy`,
   `compozy version`, and the bash, zsh and fish completions under `/usr/share`.
2. Repeat step 1 on aarch64 with the `aarch64` package.
3. On an Arch Linux desktop session, run `sudo pacman -U ./CompozyOS-<version>-linux-x64.pacman`.
   Open CompozyOS from the application menu, confirm the Chromium sandbox is on, and open a
   `compozyos://` link from a browser. `xdg-mime query default x-scheme-handler/compozyos` names the
   CompozyOS desktop entry.
4. Install the CLI package of an older release, then run `compozy update --check` and
   `compozy update --check -o json`. The JSON reports `install_method: "pacman"` and `managed: true`.
   The human output advises `curl -fLO <URL> && sudo pacman -U ./<package>` with the `.pkg.tar.zst` of the runtime
   architecture. Run the printed command without a change and confirm the new version with
   `compozy version`. The binary is not written by `compozy update`.
5. Run `COMPOZY_LANG=pt-BR compozy update --check`. The command in the advice is the same.
6. With `COMPOZY_MANAGED=archlinux`, `compozy update --check` links the release page and asks to
   install the package with the package manager; `compozy uninstall` refuses and prints
   `sudo pacman -R compozy`.

Desktop app updates: the desktop package behaves like the `.deb` package. The Linux update feed lists
only the AppImage, so an in-app update of a pacman-installed app fails, as it does for the `.deb`
app today. The app updates by installing the new `.pacman` file. In step 3, also run
`namcap CompozyOS-<version>-linux-x64.pacman` and `ldd /opt/CompozyOS/compozyos | grep "not found"`
on a minimal system to confirm the package declares every shared library Electron loads.
