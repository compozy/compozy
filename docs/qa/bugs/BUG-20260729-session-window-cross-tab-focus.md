# BUG-20260729-session-window-cross-tab-focus: A session selected in another tab stays hidden behind an unrelated window

- **Status:** open
- **Impact (user-side):** Trust-Damage
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Théo
- **Journey Step:** J-13 Follow a live run, step 4
- **Scenarios:** RT-013; RT-015; ET-palette-registry-driven-root; ET-web-desktop-shell-lifecycle
- **Found:** 2026-07-29 · **Report:** docs/qa/reports/2026-07-28-untested-full.md

## Summary

A returning operator opened the same live session in multiple tabs. One tab showed the requested
session, while another remained on Marketplace even after the operator selected the session from the
Sessions catalog. The requested session existed and received lifecycle updates behind the unrelated
window, but it was not brought to the foreground until a reload.

## Reproduction

- **Charter:** CH-016 · **Tour:** Multi-Tab Tour
- **Environment:** desktop / 1440×900 / wifi-fast / en-US

1. Create an idle, attachable session through the public API.
2. Open `/agents/qa-hook-agent/sessions/<sid>` in two browser tabs.
3. In the tab showing Marketplace, open Sessions and select the newly created session.
4. Observe that Marketplace remains the foreground window even though the session window is mounted.
5. Stop the session in the other tab, then reload the affected tab.

**Expected:** Opening or selecting the session brings its window to the foreground in every tab, and
the second tab can observe the stop without an unrelated window obscuring it.

**Actual:** The session window remained behind Marketplace after both direct entry and explicit
selection. Reloading the canonical URL finally brought the stopped session to the foreground.

## Evidence

- `qa/evidence/046-session-lifecycle-browser/rt013-before-stop-a.png`
- `qa/evidence/046-session-lifecycle-browser/rt013-before-stop-b.png`
- `qa/evidence/046-session-lifecycle-browser/rt013-stop-a-session-selected.png`
- `qa/evidence/046-session-lifecycle-browser/rt013-after-stop-c-reload.png`
- Independent API and UDS reads confirmed the session changed to `stopped` and retained its transcript.

## Fix

- **Root cause:** Explicit route reconciliation issued focus against stale Window Manager topology and
  did not refresh/retry the rejected mutation. Separately, retained Home/Session windows kept their
  live transports when unfocused, minimized, or outside the active desktop because mount state was
  incorrectly acting as live-data ownership. The staged correction reconciles stale topology and
  grants per-window live ownership only to the focused, non-minimized window on the active desktop.
  Literal-tab replay then exposed the remaining cross-document transport gap tracked as the regression
  of `BUG-20260713-first-prompt-optimistic-stuck`; therefore this fix is not yet terminal.
- **Fix commit:**
- **Regression test:** `web/src/systems/os/lib/__tests__/routing-coordinator.test.ts`;
  `web/src/systems/os/hooks/__tests__/window-manager-runtime.test.ts`;
  `web/src/systems/os/apps/dashboard/__tests__/dashboard-window.test.tsx`;
  `web/src/systems/os/apps/session/__tests__/session-window.test.tsx`;
  `web/src/systems/dashboard/__tests__/use-home-dashboard.test.tsx`;
  `web/src/systems/session/components/__tests__/session-chat-runtime-provider.test.tsx`

## Verification

- **Retested:** 2026-07-29, isolated tabs and then two literal tabs in one browser
- **Result:** partial/fail — both literal tabs brought the requested session to the foreground, but the
  lifecycle stop remained queued until the background tab closed. RT-013 remains failed pending the
  structural document-visibility ownership TechSpec and a fresh original-persona replay.

## Re-found (2026-07-29) — RT-015

Théo opened a fresh attachable session through the canonical Web route in an isolated browser. The
URL remained correct, but Home stayed in the foreground with `Live layout disconnected` and no resume
control. One clean browser retry reproduced the same result. HTTP, UDS, and CLI attach operations all
passed against independent fixtures, isolating the failure to the document/window transport boundary.

- **Evidence:** `/Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-021949-664736-lab/qa-artifacts/qa/evidence/047-session-delete-attach`
- **Report:** `docs/qa/reports/2026-07-28-untested-full.md`

## Re-found and fixed (2026-08-16) — RT-web-attention-bell-jump

The Herdr parity replay exposed another stale-topology path in the shared attention jump. Selecting
the foreign `release-manager-agent` Finished row changed the active workspace from `ws_launch_hq` to
`ws_platform_control`, but the hook treated any live Window Manager client as sufficient and issued
the open against the previous workspace's projection. The route changed while no matching session
window opened.

The hook now derives the command workspace from the live Window Manager snapshot and waits until it
equals the target workspace before opening. A canonical hook regression first reproduced the stale
manager call, then passed with the workspace-bound barrier. During the same replay, the daemon's
window-manager settings response was found to encode disabled shortcut arrays as `null`; the Web
contract rejected that response and kept Window Manager commands unavailable. The API boundary now
copies every shortcut into a non-nil slice so disabled bindings encode as `[]` without weakening the
Web schema.

- **Regression tests:** `web/src/systems/os/hooks/__tests__/use-attention-jump.test.tsx`;
  `internal/api/core/settings_test.go`.
- **Retest:** pass in isolated lab `northstar-pay-20260816-141901-835450`. From `ws_launch_hq`, the
  Needs-you row for `sess-287ab2f0a074001d` switched to `ws_platform_control`, POSTed the target
  workspace's Window Manager command with HTTP 200, opened the named session, approved its pending
  permission in the Web UI, and returned it to `idle`. Opening the remaining Finished row acquired
  presence and reduced the daemon summary to `needs_you=0`, `finished=0`.
- **Evidence:**
  `/Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260816-141901-835450-lab/qa-artifacts/qa/screenshots/herdr-cross-workspace-needs-you-fixed.png`;
  `/Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260816-141901-835450-lab/qa-artifacts/qa/screenshots/herdr-attention-all-quiet-cleared.png`.
- **Report:** `docs/qa/reports/2026-08-16-herdr-parity.md`.

## Re-found and fixed (2026-08-20) — scoped settings cache

Opening Agents returned HTTP 200 with an authoritative snapshot containing the focused Agents
window, and the browser route changed to `/agents`, but no window rendered. The runtime looked up a
global bare config value while the live settings query cached a workspace/client-scoped settings
envelope, leaving desktop hydration pending despite valid topology.

- **Report:** `docs/qa/reports/2026-08-20-command-palette.md`
- **Root cause:** `WindowManagerRuntimeCore` used the wrong query key and the wrong cached value
  shape. TanStack Query's `select` transforms observer output, not the cache entry.
- **Fix commit:** `538777e`
- **Regression test:** `web/src/systems/os/hooks/__tests__/window-manager-runtime.test.ts` now seeds
  the canonical scoped `WindowManagerSettingsSection`; all 27 runtime cases pass. The same
  daemon-served Agents journey failed before the fix and passed afterward.
- **Retest:** Route and rendered window agreed from a fresh Playwright worker. The broader historical
  cross-document transport finding remains open until its original RT-013/RT-015 contract closes.

## Regression scope after the shell changes

The [October replay](../reports/2026-10-02-untested.md)
confirmed Stop and retained history with three documents open. It did not repeat the Marketplace selection.

The [RT-013 two-tab case](../scenarios/RT-013.md#two-browser-tabs-with-marketplace) covers direct entry,
catalog selection, Stop from the other tab, and reload. Each document keeps its own selected tab.
A hidden document can pause its window streams. Activation must show the stopped session before reload.

The [RT-015 attach lease](../scenarios/RT-015.md#current-attach-contract) has separate HTTP, UDS, and CLI coverage.
Commit `eb61135955` removed the Web Resume action. A browser focus check cannot verify a lease.
Keep the July observations as historical evidence. A new manual replay requires a separate record.
