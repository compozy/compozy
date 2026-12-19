# QA Run Report — 2026-12-19 — Integrated Browser

- **Scope** Local Browser behavior on macOS with a synthetic checkout.
- **Environment** The lab used an isolated home, loopback network, two projects, Chromium and a packaged Electron shell.
- **Boundaries** The lab used no personal profile, paid provider, remote computer or external account.
- **Cadence tier** Targeted
- **Build** `61824994e` with local repairs · Apple silicon · isolated daemon and Chromium
- **Started** 2026-12-19T11:24:07-03:00 · **Status** complete for the targeted local scope

## Personas

| Persona | Device / Network / Locale | Charter |
|---|---|---|
| Dora | Desktop / local / en-US | CH-integrated-browser-dora |
| Bruno | Desktop / local / en-US | CH-integrated-browser-bruno |
| Vera | Desktop / local / en-US | CH-integrated-browser-vera |
| Ada | Desktop / local / en-US | CH-integrated-browser-ada |
| Marina | Desktop / local / en-US | CH-integrated-browser-marina |
| Iris | Desktop / local / en-US | CH-integrated-browser-iris |
| Ana | Desktop / local / en-US | CH-integrated-browser-ana |

## Flows in Scope

[Review a workspace page with an agent](../journeys/J-integrated-browser.md)

## Session Matrix & Results

| # | Charter | Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | CH-integrated-browser-dora | BR-browser-bind-import-consent | Dora | Feature Tour | Fixed | [BUG-20261219-browser-user-settings](../bugs/BUG-20261219-browser-user-settings.md) | d2261b1a0 |
| 2 | CH-integrated-browser-ada | BR-browser-cancel-one-loop | Ada | Feature Tour | Skipped |  |  |
| 3 | CH-integrated-browser-marina | BR-browser-export-offline-evidence | Marina | Interrupt Tour | Pass |  |  |
| 4 | CH-integrated-browser-vera | BR-browser-guard-navigation | Vera | Multi-Tab Tour | Fixed | [BUG-20261219-browser-popup](../bugs/BUG-20261219-browser-popup.md), [BUG-20261219-browser-hooks](../bugs/BUG-20261219-browser-hooks.md) | 33ce93bfa |
| 5 | CH-integrated-browser-ada | BR-browser-inspect-checkout | Ada | Feature Tour | Pass |  |  |
| 6 | CH-integrated-browser-vera | BR-browser-isolate-accounts | Vera | Multi-Tab Tour | Fixed | [BUG-20261219-browser-repeat-clear](../bugs/BUG-20261219-browser-repeat-clear.md) | d2261b1a0 |
| 7 | CH-integrated-browser-ana | BR-browser-limit-extension-access | Ana | Feature Tour | Skipped |  |  |
| 8 | CH-integrated-browser-bruno | BR-browser-open-worktree-server | Bruno | Multi-Tab Tour | Skipped |  |  |
| 9 | CH-integrated-browser-dora | BR-browser-prepare-engine | Dora | Feature Tour | Skipped |  |  |
| 10 | CH-integrated-browser-iris | BR-browser-reconnect-remote-viewer | Iris | Network Tour | Skipped |  |  |
| 11 | CH-integrated-browser-bruno | BR-browser-resolve-login | Bruno | Multi-Tab Tour | Skipped |  |  |
| 12 | CH-integrated-browser-bruno | BR-browser-restore-window | Bruno | Multi-Tab Tour | Fixed | [BUG-20261219-browser-global-restart](../bugs/BUG-20261219-browser-global-restart.md), [BUG-20261219-browser-display](../bugs/BUG-20261219-browser-display.md) | d2261b1a0, 328e9537e, 07214a251, bd2e0e282, fe5e7edb4 |
| 13 | CH-integrated-browser-vera | BR-browser-restrict-vault-fill | Vera | Multi-Tab Tour | Pass |  |  |
| 14 | CH-integrated-browser-marina | BR-browser-review-style-preview | Marina | Interrupt Tour | Fixed | [BUG-20261219-browser-preview-escape](../bugs/BUG-20261219-browser-preview-escape.md), [BUG-20261219-browser-resize-annotation](../bugs/BUG-20261219-browser-resize-annotation.md) | 059d8cd6f, 77d563e7a |
| 15 | CH-integrated-browser-marina | BR-browser-send-annotation | Marina | Interrupt Tour | Skipped |  |  |
| 16 | CH-integrated-browser-bruno | BR-browser-switch-runtime | Bruno | Multi-Tab Tour | Fixed | [BUG-20261219-browser-desktop-attach](../bugs/BUG-20261219-browser-desktop-attach.md), [BUG-20261219-browser-inspector](../bugs/BUG-20261219-browser-inspector.md) | f47e46421, 04030535a |
| 17 | CH-integrated-browser-marina | BR-browser-take-control | Marina | Interrupt Tour | Skipped |  |  |
| 18 | CH-integrated-browser-bruno | BR-browser-use-page-files | Bruno | Multi-Tab Tour | Fixed | [BUG-20261219-browser-dialog](../bugs/BUG-20261219-browser-dialog.md), [BUG-20261219-browser-pdf](../bugs/BUG-20261219-browser-pdf.md) | d2261b1a0, 65e229c31, 65d385164, bd2e0e282, 07214a251, 0bf891ec4, fe5e7edb4 |
| 19 | CH-integrated-browser-ada | BR-browser-wake-on-error | Ada | Feature Tour | Skipped |  |  |

### Coverage boundaries

Verdicts describe the local checks below. A fixed row records the regression and its replay.
Skipped rows lack a complete live walk. Automated coverage alone does not establish a live result.

| Scenario | Observed result and remaining coverage |
|---|---|
| BR-browser-bind-import-consent | User settings loaded once. The bundled host returned 403 while disabled and 503 without an adapter. The lab had no consent adapter. |
| BR-browser-cancel-one-loop | No concurrent provider runs. The local operator opened independent tabs. This does not establish cancellation behavior between Loops. |
| BR-browser-export-offline-evidence | Both archives opened offline with relative image links. The receipt matched. Session and time filters had no live session fixture. |
| BR-browser-guard-navigation | Headless Chromium blocked the direct URL, link, form, redirect and popup. A required timeout blocked navigation. An optional timeout allowed it. No desktop hook or live login replay. |
| BR-browser-inspect-checkout | CLI checkout returned receipt 817. The old reference returned 409. The PNG and log sequence matched. No live transcript card. |
| BR-browser-isolate-accounts | A workspace, an OS profile and an incognito tab each retained isolation. Repeated clearing removed the account without a desktop. |
| BR-browser-limit-extension-access | TestBrowserHostAPI and TestAppTokenBrowserAdmission ran. No installed extension used a live snapshot capability. |
| BR-browser-open-worktree-server | The operator opened the loopback fixture. TestListWorkspaceDevServers ran. No paired worktree terminals or terminal opener. |
| BR-browser-prepare-engine | Two concurrent tabs used Chromium on macOS. The runtime suite checked limits. No missing-library Linux host or sandbox override walk. |
| BR-browser-reconnect-remote-viewer | Local stream and reconnect tests ran. No paired Remote Computer was available for device revocation or bandwidth comparison. |
| BR-browser-resolve-login | The fixture accepted a synthetic account. TestLoginHandoff covered outcomes. No live agent waited for Needs you. |
| BR-browser-restore-window | All projects and project windows survived restart. The sibling retained its defaults. The same tab recovered after a connection refusal and a blocked scheme. No linked session split. |
| BR-browser-restrict-vault-fill | A synthetic secret required its exact origin. Recreating it invalidated the grant. Tests covered frame focus and popup taint. |
| BR-browser-review-style-preview | The operator drew two marks, erased one and applied a color preview. Escape restored the heading color. The next resize succeeded. No live dictation or agent delivery. |
| BR-browser-send-annotation | The operator opened and canceled annotation mode. No prompt or queued steer reached a live provider. |
| BR-browser-switch-runtime | DevTools paused automation. A new snapshot succeeded after the inspector closed. Two desktop guests kept their IDs and login after an explicit profile switch. The response warned about localStorage and IndexedDB. |
| BR-browser-take-control | The operator took and released control. TestFenceTakeover covered stale input. No concurrent agent drag. |
| BR-browser-use-page-files | Both dialog answers worked. A 5 MiB upload succeeded. Stale and oversized uploads failed. The PDF preview and both downloads matched. No remote upload. |
| BR-browser-wake-on-error | TestBrowserMonitors ran. The fixture generated a console error. No managed session received a live wake. |

## Session Debriefs

### CH-integrated-browser-bruno — Bruno

The Browser start page in All projects returned HTTP 503.
The project dock opened a live page. The iPhone 14 Pro Max preset rotated to 932 × 430.
Two attempts to start the daemon then failed with `workspace_reserved`.
The lab retained its original files for the restart test.
At 566 pixels, Close intercepted clicks at the center of More. After repair the menu opened and the tab remained visible.
The recovery test kept an unavailable project's windows and restored the other project. The loop test excluded a canceled guest during attachment.

### CH-integrated-browser-ada — Ada

The first two headless tabs used Chromium 158.0.8127.88.
The checkout accepted a synthetic address. The receipt showed order 817.
The streamed PDF showed the same order in both themes at 840 and 1861 pixels. Escape returned to the page.
Selecting Open from Settings or another Browser tab returned to the original receipt. Both downloads matched the fixture.
Navigation invalidated the old Email reference with HTTP 409.
Log pages returned sequences 1 and 2. The artifact API returned a 1280 × 800 PNG.
The transcript card requires a session.

### CH-integrated-browser-vera — Vera

The Berry profile retained its synthetic account across a restart.
The default profile and the Ledger project showed Guest.
Clearing Berry removed the account. A private tab rejected both screenshot and journal export.
The closed private tab had no journal entries.
The local daemon and file URLs returned HTTP 403. The checkout received no request for a denied link, form, redirect or popup.
The original tab loaded a permitted page after each denial. The navigation hook ran once per request.
Navigation, console error and control events had timestamps. They excluded query values and console text.

### CH-integrated-browser-marina — Marina

The first Escape left a red heading on the checkout. The same keys restored the original color after repair.
The journal showed the receipt after tab closure and a daemon restart.
Both ZIP formats used relative paths. Both PNG files matched the receipt while the daemon was offline.

### CH-integrated-browser-dora — Dora

User scope rejected the engine, profile and policy reads. One capture showed 1,614 failed policy requests.
After the repair the page loaded each section once. Worktree access still returned HTTP 400 in User scope.
The import wizard explained why the host could not import cookies. The lab used no personal profile.

### CH-integrated-browser-ana — Ana

The automated suites checked host API permissions and app token admission.
The lab did not install an extension. The live extension walk remains outside this result.

### CH-integrated-browser-iris — Iris

The local viewer received a frame through the production WebSocket.
The lab lacked a second computer. The local viewer cannot prove remote device revocation.

## What Was Fixed

| Finding | Cause | Regression and replay |
|---|---|---|
| [Global restart](../bugs/BUG-20261219-browser-global-restart.md) | The global desktop identifier reached the project database lookup. | TestWindowManagerRepositoryReconcile failed before the change. The original layout reopened with the same tab after restart. |
| [User settings](../bugs/BUG-20261219-browser-user-settings.md) | The route guard rejected User scope. A failed policy query remounted. | TestUserWorkspaceReferenceGuard and BrowserSettingsPage passed. The page requested each section once. |
| [Display](../bugs/BUG-20261219-browser-display.md) | The tab saved constants instead of the selected values. | TestBrowserPersistence passed. The tab retained Dark and 110% after restart. Its sibling retained System and 100%. |
| [Confirmation](../bugs/BUG-20261219-browser-dialog.md) | A pending click held the input queue during the dialog. | Chromium and the CLI confirmed one release per press after each answer. |
| [PDF navigation](../bugs/BUG-20261219-browser-pdf.md) | Chromium waited for the response while the daemon waited for the frame tree. | Both themes displayed order 817. The PDF and attachment matched the fixture byte for byte. |
| [Profile cleanup](../bugs/BUG-20261219-browser-repeat-clear.md) | A pending desktop purge prevented a second headless cleanup. | TestServiceRuntime passed. Two subsequent clear operations each removed the fixture login. |
| [Desktop attachment](../bugs/BUG-20261219-browser-desktop-attach.md) | The renderer needed a tab before its driver was ready. Reconciliation removed the window before persistence. | TestServiceRuntime reproduced the 404 before the change. Two Electron tabs retained their IDs and login after a profile switch. |
| [DevTools](../bugs/BUG-20261219-browser-inspector.md) | The partition denied the internal inspector document. | The API showed the pause during inspection. A snapshot succeeded after the inspector closed. |
| [Resize](../bugs/BUG-20261219-browser-resize-annotation.md) | Fill mode sent a resize during annotation startup. | The request returned HTTP 409 before repair. Escape restored resizing in both themes at both widths. |
| [Popup](../bugs/BUG-20261219-browser-popup.md) | Startup blocked the event loop that checked the first request. | Four Chromium runs and a live checkout replay kept the opener usable. |
| [Hook delivery](../bugs/BUG-20261219-browser-hooks.md) | The caller canceled queued events. The payload had no event time. | Six live cases verified timestamps and sanitized fields. Required and optional timeouts produced HTTP 403 and 200 respectively. |
| [Style preview](../bugs/BUG-20261219-browser-preview-escape.md) | Enter removed focus from the annotation panel. | The keyboard test passed. The live stream showed the selected color and its removal on Escape. |

## Paper Cuts

The Browser page repeated the tab title in a separate row.
Commit `328e9537e` moves Close after More. The tooltip wraps a long page title.
The packaged shell showed the complete title. The operator closed the window from the same toolbar.
The desktop capture pair uses 1280 × 800. See `visual-contract/VC-01/review.md` in the evidence directory. The Web checks cover both themes at 840 × 850 and 1861 × 1214.
The start page and Journal retain their own headers.

## Runtime Errors Observed

- Startup reported `workspace_reserved` after a layout request returned HTTP 503. See the global restart finding.
- User settings returned HTTP 400 before the guard change. The worktree rejection remains intentional.
- A modal click returned HTTP 504. Repeated profile cleanup returned HTTP 409. Both paths succeeded after repair.
- Electron reported `browser_tab_not_found` and `window_manager_revision_conflict`. The second response identified a missing window.
- Electron blocked its bundled inspector with `ERR_BLOCKED_BY_CLIENT`. The same menu opened DevTools after repair.
- Two early desktop probes inherited the parent session context. The final probe used the packaged page's own HTTP origin.
- The fixture emitted a synthetic console error. The journal retained the expected event.

## Human Verifications Needed

None for the local repairs. The report excludes real account credentials, paid provider calls and external devices.

## Decisions for a Human

None.

## Learnings

A successful open response can precede an unexpected fallback to headless Chromium.
Check the guest, the runtime and a snapshot after the window manager saves the layout.

## Final Status

**Verdict** PASS for the twelve local repairs and the requested toolbar change.
The lab did not establish full feature parity. The scenario table identifies each remaining gap.
[PR #2358](https://github.com/compozy/compozy/pull/2358) tracks repository checks and review separately.

- **Electron E2E** — Two packaged tests passed. Two additional walks verified DevTools and profile switching. Zero failures and zero skips on replay.
- **Local gates** — `make gate` passed code generation, Go race tests, Go lint and both Go SDK checks. A syntax highlighting test timed out.
- **JavaScript rerun** — All 1,298 UI tests passed. The Web run recorded 11,594 passes and two failures during edits.
- **API fixture** — A later Go lint check found a missing PDF name in the integration fixture. Both Go lint configurations passed after the correction.
- **Affected gate rerun** — All six lanes passed, including 11,597 Web tests. The run started at `dc80df6ab`. Later edits invalidated the fingerprint.
- **Regression rerun** — The annotation test now waits for an enabled preview control and checks panel focus. The stopped transcript test remained unchanged.
  Both suites passed with two workers. The combined run recorded 156 passes, zero failures and zero skips, including the 109 Web checks below.
- **Evidence audit** — The strict lab audit recorded zero blockers and zero warnings. All 19 Browser scenarios produced valid tracker rows.
  The repository tracker rejected the existing `depends_on` field in `ET-extension-child-sessions.md`. The Browser rows were checked separately.
- **Impact** — Blocks-Completion 6, Trust-Damage 3, Friction 3, Data-Loss 0, Cosmetic 0.
- **Coverage** — One local journey, 19 scenario rows. Seven fixed, three passed within the stated scope, nine skipped. Twelve verified fixes.
- **Go** — Browser race and integration tests recorded 218 passes, zero failures and one subprocess-only skip.
- **Integration** — API, storage, CLI, session and window tests recorded 171 passes, zero failures and zero skips.
- **Web** — Browser, Settings, tabs and split controls recorded 109 passes, zero failures and zero skips.
- **Desktop** — The full suite recorded 569 passes, zero failures and one skip. Branch coverage reached 83.77%.
- **Review checks** — The shared UI suite recorded 1,300 passes, zero failures and zero skips. Both PDF stories displayed two pages.
- **Web E2E** — `make web-build` passed. The daemon-served `integrated-browser.spec.ts` recorded one pass, zero failures and zero skips.
- **Coverage note** — The isolated desktop Browser tests passed all 120 cases but missed the repository-wide branch threshold. The full suite met it.
- **Focused rerun** — One Settings lookup timed out under concurrent builds. The focused replay with two workers passed with the original assertions.
- **Evidence** — Local captures and sanitized responses use `docs/qa/evidence/2026-12-19-integrated-browser/`.
