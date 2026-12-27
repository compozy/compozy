---
id: APP-app-auto-update
area: APP
title: Apply an app update through the product update surface
persona: Bruno
journey: J-desktop-update-moment
expected: One Update activation downloads and verifies the release, waits for native installer readiness while the app remains usable, then restarts on the new version. A desktop-owned runtime updates from that app bundle; a closed app stages for next launch. The boot window reports progress but never offers an update.
entry_points: Settings → General → Updates in Chrome or the app; product menubar update indicator; compozy update; signed release channel
qa_status: untested
bug_ids: BUG-20260817-macos-channel-manifest-includes-dmg; BUG-20260817-linux-channel-manifest-includes-deb
fix_status: fixed
retest_status: pending
fix_commits: 361c785e; 437cea3d
evidence: docs/qa/reports/2026-08-17-electron-shell.md
last_report: docs/qa/reports/2026-08-17-electron-shell.md
overlaps:
---

PRD stories: US-014 (AC-1 background check/download, AC-2 consent restart, AC-3 unverifiable never
applied, AC-4 silent no-op; EC-1 offline skip, EC-2 interrupted download, EC-3 pending applied
next launch, EC-5 sleep/wake). BR-6/BR-7/BR-10. Test IDs: E2E-016, E2E-020; IT-013, IT-014,
IT-015, IT-025; UT-056–UT-062, UT-064, UT-114, UT-115.

Per-OS evidence: E2E-016/E2E-020 run on Linux and macOS against the mock GitHub Release and
channel-beta fixture, including the macOS backup posture. Both release OSes record before/after
version indicators and the closed-app staged-update walk. Sleep/wake is a per-OS platform-smoke item with a
recorded resume-without-duplicate-prompt observation.

QA impact 2026-08-16: the decision surface moved from the shell overlay to the daemon-backed web UI
and app apply joined the durable multi-target operation. Reset for the Electron N→N+1 walk.


Journal-consumer regression (issue #804): stage the app after the runtime reaches `finalized`.
The desktop must parse the daemon journal's `swapping`, `health-checking`, and `finalized` phases,
and consume the staged app after runtime readiness. An archived failed install of an older app
release must not suppress the newly discovered release or replace its version with the failed one.

2026-10-21 regression: native `update-downloaded` must precede product-window disposal; ordinary
`window-all-closed` quitting must not win over installer handoff. E2E-016 uses different app and
bundled-runtime versions and verifies the running daemon after relaunch. On Rosetta, the signed
app plan and updater must select the same native-arm64 artifact without relaxing digest checks.

2026-10-21 targeted implementation verification: [update-flow report](../reports/2026-10-21-desktop-update-flow.md). The current full scenario is flagged
`untested`; native fixture and owning-suite results do not replace published-release or
cross-platform acceptance. Prior dated reports retain their historical evidence.

2026-10-27 update continuity regression: start concurrent work and a delegated child before
app Update. After native installation and runtime replacement, the same session IDs and partial
text remain; eligible parents and children continue without a manual prompt or a false failure.
The child completes and delivers its durable result once. An explicitly stopped control remains
stopped, and a subsequent restart does not duplicate continuation or child delivery. A failed
bundle install leaves the live daemon untouched; failure to request coordinated restart never
falls back to user-stop signaling. Existing opt-out, pending-interaction and binding-change gates
remain in force. E2E-016 owns the app/daemon handoff; session/daemon suites own recovery safety.
Evidence and execution limits: [continuity report](../reports/2026-10-27-update-session-continuity.md).

2026-11-13 feed-host regression (issue #1641): block `raw.githubusercontent.com` (for example
with a hosts entry) and apply an app update. The shell logs `read app update feed`, downloads the
recorded asset from the GitHub release, verifies its digest, and restarts on the new version. With
GitHub release downloads blocked too, the failed operation's `last_error` names the network error
(`net::ERR_…`) instead of "The app update could not be installed."; Retry update works once the
network allows it. Unit coverage: `electron-installer-policy.test.ts`, `app-update-consumer.test.ts`.

2026-11-20 stale-feed regression (issue #1898): publish release N while the desktop channel
feed still names N-1 (the window between `Publish GitHub Release` and `Publish Desktop Channel`,
plus CDN cache), then click Update. The shell logs `read app update feed` with "The update feed
names version N-1, not the recorded N.", downloads the recorded asset from the GitHub release,
verifies the daemon-recorded sha256, and restarts on N with no failed phase or red Retry update
pill. A feed that already names a version newer than the recorded one takes the same recorded
path and installs the recorded version, never the newer one. A payload whose digest differs
still fails the operation. Unit coverage: `electron-installer-policy.test.ts`.

## Windows desktop acceptance (2026-11-04)

For a release without a Windows installer, use a Windows test install from the native CI lane.
Confirm the app offers no desktop update for that release. Check that the standalone CLI still
reports the release through its normal update check.

Use a clean Windows x64 test profile with an unused default Compozy home. Use an installation
directory with spaces and non-ASCII characters. Install the signed NSIS baseline without administrator elevation. Confirm
offline bundled-runtime provisioning, product readiness and the existing `app status`, `app open`,
`app retry` and diagnostic export commands over the authenticated local named pipe. A second
launch must retain one shell and deliver the requested deep link.

Stage a verified next-version installer through the existing update journal. Observe actual NSIS
installation, relaunch on the new app version, matching owned-runtime version and archived
`updated` outcome. The original configuration and workspace data must remain readable. Uninstall
the app and verify its executable disappears while those files still exist. The native `Desktop (Windows install and update)` CI
lane owns this acceptance; pending CI is not a passing Windows receipt.

The installer can report `updated` before the product opens. Check the product record separately.
If `app.json` cannot change after runtime readiness, verify that the boot window offers **Try again**.
Follow the recovery steps in `APP-install-first-run-provision`. Confirm that retry keeps the installed version and the original configuration.

QA impact 2026-12-24 (download progress, walk pending): during an app download, the percentage must
advance in steps of about 5 points or 5 seconds, and it must reach 100. The app must start at most one
helper process for each step, and none for a repeated percentage.

## Mac signing transition

1. Start a signed pre-bridge stable install on Intel and Apple silicon. Preserve a session and an encrypted browser login.
2. With the bundled daemon, check Settings and `compozy update --check`. Both tracks must offer the Gennera bridge first.
3. Run the standalone CLI and daemon at the bridge version with an older Mac app. Compare JSON output and Settings.
4. Verify the runtime offers the promoted release and the app offers the bridge. Block raw GitHub access.
5. Apply both updates. Compare each recorded artifact with its signed catalog. Confirm the app downloads the bridge ZIP.
6. Verify the app signature, nested code and restart. Check again. Both tracks must now select the promoted version.
7. Install the Compozy app. Verify the session, browser login and daemon after restart.
8. Record permission and Keychain prompts without credentials. Check access after approval and recovery after denial.
9. Repeat from beta `0.3.0-beta.39`. Confirm the pre-bridge DR rejects the new ZIP and the bridge accepts it.
10. Use an isolated home with stale app state after removal. Verify the standalone CLI still offers the promoted release.
11. Repeat the CLI check with missing and malformed app state. Verify runtime-only installation succeeds.
12. With malformed app state, check the JSON output. Verify `app.status` is `unsupported` and `app.last_error` has the cause.
13. Check for updates while the bridge is public but not promoted. Verify neither track offers it.
