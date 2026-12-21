---
id: ET-terminal-shell-config-fidelity
area: ET
title: A terminal shell keeps the user's own configuration
persona: Marina
journey: J-operate-integrated-terminal
expected: fish opens with the user's themes, functions, completions, and universal variables intact while journal markers still record commands; zsh preserves native ZDOTDIR semantics and startup ordering while loading plugins and authenticated markers; disabling shell_integration removes the shim entirely.
entry_points: Web dock Terminal app; compozy terminal open --shell; [terminal] shell_integration
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: isolated CLI lab walk (fish THEME-OK, walkfn, marker journal rows; zsh clean + marker row); docs/qa/reports/2026-08-31-terminal-stabilization.md
last_report: docs/qa/reports/2026-08-31-terminal-stabilization.md
overlaps: ET-terminal-journal-recording
---

## Verify authenticated prompts and preserve user hooks (PR #2394)

1. Test the first prompt with Bash string and array `PROMPT_COMMAND` values. Repeat with a user DEBUG trap.
2. Compare startup hooks, exit status after a failed command, and prompt rendering with the same shell outside the app.
3. Repeat with custom Zsh plugins and `ZDOTDIR`. For Fish, check `XDG_DATA_DIRS` and `$status`.
4. Run `cd` twice. Check each reported directory. Only commands create journal entries.
5. Check activity at the prompt, during a foreground command, and after starting a background child.
6. Disable integration or make process inspection inconclusive. Closing a live terminal now requires confirmation.
7. On Unix, use a disposable shell whose hangup handler starts a child. A conditional close must never force-kill that work.

Added 2026-08-31: the shim previously overrode fish's XDG_CONFIG_HOME, hiding
themes ("No such theme: rose-pine"), conf.d, functions, and fish_variables.
Markers now ride fish's vendor_conf.d through XDG_DATA_DIRS.

Walk:

1. With a fish config that sets a theme (for example rose-pine), open a terminal with fish; confirm the theme applies and `fish_config theme show` finds it.
2. Confirm user functions, completions, and universal variables behave exactly as in a stand-alone fish.
3. Run a command and confirm the journal records it with `detected_by: "marker"`.
4. Open interactive and login zsh terminals with ZDOTDIR unset and with a custom directory containing spaces and quotes. Compare with a standalone zsh: `.zshenv`, `.zprofile`, `.zshrc`, `.zlogin` and `.zlogout` run in the same order with the same ZDOTDIR state. Load a bundle through `${ZDOTDIR:-$HOME}/.zsh_plugins.txt` and confirm it loads.
5. Repeat with `.zshenv` setting or unsetting ZDOTDIR, and with `.zprofile` or `.zshrc` redirecting it. Confirm later files follow the changed directory and commands still emit authenticated start/finish markers.
6. Start a nested interactive zsh. Confirm its bundle loads from the user directory and it receives neither the shim path nor the parent's marker nonce.
7. In an isolated startup harness, launch a child between the env/profile and rc bridges, as a global startup file can do. Confirm it restores the user directory/export state and never installs the parent nonce.
8. Set `[terminal] shell_integration = false`; confirm the shell starts with no shim environment and journal rows degrade to `idle` detection.

2026-09-12: Issue #626's real-zsh PTY replay covers the changed startup slice, including
native/integrated trace equality and authenticated command markers. See
[Zsh startup fidelity](../reports/2026-09-12-zsh-startup-fidelity.md). Prior fish and Web evidence
is unchanged; this replay does not claim a new rendered Web or packaged-desktop walk.

9. After restarting the isolated daemon with shell integration disabled, compare fresh zsh terminals
   with `PROMPT=$'%F{blue}%~%f\n%F{magenta}❯%f '` and the identical prompt ending in `>`.
   Type `a`, `b`, and `c` separately; each key must appear before Enter. Compare `terminal quote`
   with the visible screen, reconnect, erase a character, and execute a command. Confirm Unicode
   and ANSI colors survive and input remains responsive.

2026-09-12 QA impact: step 9 owns the Unicode/C1 filtering regression in #629; its targeted replay
is tracked in [the Unicode prompt report](../reports/2026-09-12-terminal-unicode-prompt.md).
Earlier evidence remains applicable to unchanged fish and shell-config loading behavior.

2026-10-06 dependency follow-up: after the daemon restarts, the desktop must retain or recover
its active profile while profile-stream reconciliation replaces an in-flight selection read.
If the operator changes workspace during that read, subsequent route data must use the
destination workspace's remembered or locally selected profile.
The original step 9 browser scenarios exercise this restart before terminal input. Release
Nightly job `112266831267` reached a route error from a cancelled query before terminal
assertions. Both unchanged zsh prompt variants now pass three repetitions each with the
real daemon and production Web build (six passes, 2.8 minutes). Current-head CI remains
pending; the repair evidence is recorded in
[the dependency report](../reports/2026-10-05-dependency-upgrades.md).

2026-09-12 follow-up: the browser redraw checks reached their quote assertion after CI shell
permissions were repaired. PTY line reads now project the retained bytes through the VT emulator,
applying cursor edits before selecting the quote range. Native CLI/HTTP replay verifies both prompt
glyphs, separate keystrokes, Backspace and subsequent command execution. Browser replay remains
owned by the unchanged E2E cases; see [the integration report](../reports/2026-09-12-pr-630-634-integration.md).

## AppImage child environment (#945)

From a Linux AppImage launch, open a fresh Terminal and run `mise --version`.
Confirm `APPIMAGE`, `APPDIR`, `ARGV0`, and `OWD` are absent from the shell.
With a mixed `LD_LIBRARY_PATH`, current AppDir and stale `.mount_*` entries must
be removed while unrelated library directories retain their order. When only
AppImage directories were present, `LD_LIBRARY_PATH` must be unset. Repeat from
a plain launch without `APPIMAGE`; its inherited environment must be unchanged.

2026-10-24 targeted verification: the canonical procutil environment suite covers
mixed paths, extracted AppDir boundaries, stale mounts, empty-result removal,
and absent/empty AppImage markers. A real `/bin/sh` child receives no AppImage
variables or exhausted library path. Procutil and PTY suites pass with the race
detector on macOS. `ARGV0=/x/CompozyOS.AppImage mise --version` reproduced the
invalid-shim failure; launching the installed mise through `FilteredDaemonEnv`
with the simulated AppImage environment returned its version successfully.
The Linux packaged-AppImage walk remains unverified on this
host; these checks do not claim Linux dynamic-loader or packaged-desktop evidence.

2026-10-29 qa-impact (#1025): with no requested shell and an empty `[terminal].default_shell`, a new
terminal runs the account login shell (directory services on macOS, passwd/NSS on Linux) even when
the daemon inherited a different `SHELL`; a configured or requested shell still wins and a missing
account shell falls back to `$SHELL` and zsh/bash/sh. A PTY nobody has attached for writing gets
the daemon's answer to the startup Primary Device Attributes query, so fish 4.1+ reaches its prompt
without the 10-second "could not read response to Primary Device Attribute query" warning. Walk:
start an isolated daemon with `SHELL=/bin/bash` for an account whose login shell is fish; open a
terminal through the API with no shell and confirm `shell` is the fish path and the tail shows the
fish prompt within a few seconds; set `default_shell = "sh"` and confirm the next terminal is sh.
