---
id: REL-beta-install-paths
area: REL
title: Install CompozyOS through a documented stable channel
persona: Dora
journey: J-evaluate-compozy-beta
expected: The hosted installer, `brew install compozy/compozy/compozy` and `npm install -g @compozy/cli` each install the same latest published stable release (v0.4.0 or later); `https://compozy.com/install.sh` and the site install surfaces resolve that tag dynamically (no hand-maintained version literal anywhere), never select a prerelease while a stable release exists, and keep the last good tag when GitHub does not answer; the hosted installer does not replace a newer `compozy` with its default version; the hosted installer opens bootstrap on a first interactive installation without sudo, while Homebrew and npm require `compozy install`.
entry_points: README Installation; compozy.com install section; compozy.com/docs/getting-started/installation; npm registry
qa_status: untested
bug_ids: BUG-20260814-go-install-replace-directives
fix_status: fixed
retest_status: 
fix_commits: 107890a0; 614fe6e6; c38ba0fa
evidence: docs/qa/reports/2026-08-17-electron-shell.md
last_report: docs/qa/reports/2026-08-17-electron-shell.md
overlaps: REL-beta-installer-provenance; REL-beta-self-update
---

QA impact 2026-07-27: Compozy migration Task 10 moved public distribution to the explicit v0.3 beta
channels and removed Homebrew from every shipped beta install surface. Planning flag only; Task 10's
post-publish single-cut runbook owns live registry and install acceptance.

QA impact 2026-07-27: Task 11 rewrote the landing and launch post around the same hosted-installer,
npm `beta`, and pinned Go version contract. The scenario remains `untested`; no release channel was
published or retested in this content task.

Task 12 boundary: post-publish backlog only. Task 13 must not select or simulate this scenario.

QA impact 2026-07-29: the published beta.2 receipt now owns the living installer/docs default. Verify
all three channels report beta.2, each method reaches an explicit bootstrapped state without
repeating the hosted installer wizard, and the first session infers the current repository.

QA impact 2026-08-06: install surfaces moved from a hand-maintained pinned literal to dynamic
resolution. `compozy.com/install.sh` is now a site route that bakes the latest published release
tag into the served script (5-minute revalidation, committed fallback tag when GitHub is
unreachable); the installation page and landing render the pinned commands from the same resolver;
README and both migration guides link the latest release for the exact `go install` tag instead of
carrying a number. Local evidence: `public-install-contract.test.ts` (route headers/body, render
parity, dry-run of the rendered script, anti-literal guard) and `make installer-check`. Live
three-channel parity against the published latest release stays deferred to the post-publication
acceptance pass.

QA impact 2026-08-13: beta.15 exposed an npm package before its referenced GitHub archives were
public, so a successful registry publish still installed with HTTP 404. The release workflow now
requires public GitHub assets and real macOS/Linux package installation before npm publication.
Reset to `untested` until the repaired beta.15 install and the complete beta.16 flow are walked.

QA result 2026-08-14: beta.16 passed the hosted installer with checksum provenance, exact npm
installation, the npm `beta` channel, and both hosted public-asset install jobs. Every successful
path reported `compozy 0.3.0-beta.16`. The pinned Go path remains blocked because the published
module contains forbidden `replace` directives; deciding between removing that advertised channel
or cutting a corrected beta is tracked by BUG-20260814-go-install-replace-directives.

QA impact 2026-10-23: v0.4.0 is the first stable release and every later release is stable. README, the
installation page, the landing install section, and both migration guides now offer Homebrew and plain
`@compozy/cli` instead of the beta channel. Reset to `untested` until the published v0.4.0 is walked on
all four channels.

QA impact 2026-12-25: `go install` is no longer a method. Go refuses a published module that has
`replace` directives, and the release build needs them. The migration guide no longer gives the
command, and the update advice uses the hosted installer. Do not walk the Go method.

QA impact 2026-12-24: the fallback literal `v0.3.0-beta.5` is gone. The site reads the release list, then the
redirect of `https://github.com/compozy/compozy/releases/latest`. When both fail, the deployed site keeps
the last good `install.sh` and Installation page, and only a build uses the version of the root
`package.json`. A prerelease with a higher version does not become the default. The installer compares the
installed `compozy` with its default version. Walk on macOS and Linux:

1. `curl -fsSL https://compozy.com/install.sh | grep '^VERSION='` names the newest stable release.
2. Install the default version. Then run an older script from a release asset, for example
   `https://github.com/compozy/compozy/releases/download/<older tag>/install.sh`, once that asset has this
   check. It stops with exit code 1, names both versions and changes nothing.
3. Run the same script with `--version <older tag> --skip-bootstrap` in a test directory (`--dir`). It installs
   the older release. `COMPOZY_VERSION` does the same.

## Preserve existing settings

1. Set a custom default agent and `permissions.mode = "deny-all"`.
2. Repeat the interactive and noninteractive installations. Check the review screen and the saved settings.
3. Confirm that the agent and permissions stay unchanged. Check that the selected provider and model apply.
4. Run `sudo compozy install` in a disposable home. Verify refusal before the command creates a file.

## Standalone installation and upgrades

1. Start the installer in a clean home with an interactive terminal. Complete the wizard.
2. Set a custom agent and permission mode. Run the installer again and confirm it preserves both without another wizard.
3. Put an earlier binary first on PATH. Verify the final shell command selects the new binary.
4. Select a folder with a desktop link. Confirm the installer preserves the link and suggests a different folder.
5. On Apple silicon, use a Rosetta terminal. Confirm the plan selects the arm64 archive.
6. Use an isolated system folder with sudo. Confirm the wizard does not create a user home.
7. Run the installer with Homebrew cosign v3. Confirm it verifies the archive without another verifier download.

## npm and archive compatibility

1. On Windows x64, macOS and Linux, install the package normally and with install scripts disabled.
2. In a clean folder, run `compozy version`. Confirm stdout contains only the release version and the folder stays empty.
3. Extract the Windows zip and confirm it contains `compozy.exe`. Compare its hash with the program in the Windows tarball.
4. Confirm the publication report lists both compressed and extracted sizes. Keep the old clients' limits until a migration is available.

## License notices and completions

1. Inspect each release archive and desktop runtime folder for LICENSE and THIRD_PARTY_NOTICES.md.
2. In the Linux packages, locate both files under `/usr/share/doc/compozy` and the Bash, Zsh and Fish completion files.
3. Install with Homebrew and verify command completion in each supported shell.
