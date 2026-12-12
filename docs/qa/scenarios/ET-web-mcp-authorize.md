---
id: ET-web-mcp-authorize
area: ET
title: MCP OAuth authorize/repair flow (browser auto path)
persona: Bruno
journey: J-mcp-authorize-repair
expected: Sign in on a needs_login OAuth remote begins an explicit `mode=automatic` daemon PKCE session and always renders the live `auth/begin` authorization_url copyable (browser open optional). The waiting sign-in panel polls the scoped list and confirms ONLY on `authenticated && token_present`. A tools/list-style success alone never flips the UI. Automatic begin failure offers retry and a manual-callback fallback; cancel/failure preserves the prior public status and token.
entry_points: web `/settings/mcp` Sign in action; `POST /api/settings/mcp-servers/{name}/auth/begin`; daemon callback `GET /api/mcp/oauth/callback`
qa_status: blocked-verify
bug_ids: BUG-20260715-mcp-oauth-name-segment
fix_status: fixed
retest_status: pass
fix_commits: 8eeb8a38
evidence: /Users/pedronauck/dev/qa-labs/compozy-mcp-2026-catalog-v2-final-rerun-20260730-204949-514647-lab/qa-artifacts/qa/screenshots/mcp-guided-linear-installed.png; /Users/pedronauck/dev/qa-labs/compozy-mcp-2026-catalog-v2-final-rerun-20260730-204949-514647-lab/qa-artifacts/qa/notes/mcp-status-after-linear.json; /Users/pedronauck/dev/qa-labs/compozy-mcp-2026-catalog-v2-final-rerun-20260730-204949-514647-lab/qa-artifacts/qa/screenshots/mcp-status-matrix.png
last_report: docs/qa/reports/2026-07-30-mcp-2026-catalog-v2.md
overlaps: ET-api-mcp-oauth-endpoints; ET-cli-mcp-authorize; ET-web-mcp-authorize-manual
---

story: As a builder I authorize a remote MCP server from the product, following the browser handoff, and see it confirmed only when the credential is truly present.

src: docs/design/opendesign/mcp-management.html

inventory: Needs QA

CI repair retest 2026-11-05: the existing `marketplace.spec.ts` browser OAuth journey
passes against the fake authorization server and an isolated real daemon after selecting
the current **Sign in** action. The previous **Authorize** selector timed out before
OAuth began; the later connection refusal came from fixture cleanup. Token exchange
and scoped-list confirmation assertions remain intact. This does not establish vendor consent.

Historical QA note: the begin-attempt race and truthful begin-failure recovery remain pending.

QA impact 2026-07-15: new behavior from Task 08 (ADR-006/016). Flagged untested for the next QA cycle.

QA impact 2026-07-16: OAuth begin attempts now have monotonic ownership; an older response cannot
replace a retry, and a begin failure offers Retry authorization without exposing an unusable exchange.

QA impact 2026-07-17: automatic begin now sends `mode=automatic`; begin failure offers a manual
fallback that creates a new `mode=manual` session rather than exchanging against the failed attempt.

QA impact 2026-07-18: global MCP definitions included in workspace reads authorize against their
global effective source instead of an unavailable workspace target.

QA impact 2026-07-26: browser and manual authorization completion is fenced and delivered by the
store even if the initiating hook unmounts; retries cannot settle an older attempt. Status remains
untested; no QA replay ran.

QA impact 2026-07-30 deep-review remediation: configured scopes missing from the granted token now
open an explicit review dialog. Verify no OAuth begin occurs before approval, only newly configured
scopes are requested, cancel preserves the existing token, and approval sends
`approve_scope_escalation=true` with normalized deduplicated scopes. Human vendor consent remains
`blocked-verify`; the local fixture and deterministic Web flow must still pass.

QA result 2026-07-30: the installed Linear target truthfully exposed the authorization handoff and
remained authorization-required; the UI did not claim completion or expose token material. Human
Linear consent and the resulting authenticated refetch remain `blocked-verify`.

QA impact 2026-11-14 (MCP hot activation spec): Sign in on a project server waiting for approval sends the row's `definition_digest`, so one click allows and signs in. Sign in is also offered from the session composer MCP control (ET-mcp-signin-from-session-control); a completed sign-in reaches open sessions on their next message.

QA impact 2026-11-16 (MCP redesign S2): the authorize dialog is gone. Sign in / Reauthorize opens
the sign-in panel beside the pressed button (Settings row, Marketplace Set up / Authorize, composer
row) and opens the browser by itself (a tab reserved by the press, navigated when `auth/begin`
answers; the desktop app hands the address to the system browser). The panel shows three steps,
Open again ↗, a copy-link button, and confirms ("Connected to <server>", with the server's real tool
count) only on `authenticated && token_present`. Begin failure reads "Sign-in didn't finish" with
"Nothing changed: <server> keeps its previous sign-in." and Try again; extra scopes show "<server> asks
for more access" with Not now / Continue before any begin. Verify: a popup blocker never blocks the
tab, a failed begin closes the reserved tab, closing the panel cancels the attempt.

QA impact 2026-11-19 (MCP OAuth callback page): the browser tab the provider redirects to now renders
the branded CompozyOS page instead of a bare "Authorization complete". Verify the connected page names
the server, where it applies, granted scopes and renewal, and offers Open CompozyOS
(`compozyos://open/settings/mcp`); declining on the provider shows "<server> didn’t grant access"
with the provider's error code; a reused or stale link shows "This sign-in link has expired". The
page follows the system light/dark theme and loads with no CSP console errors.

### Narrow browser callback

In an isolated connected callback at 320px, read the entire synthetic server hostname and every long scope. The connection graphic fits, and labels sit above their values. On a failed callback, expand the diagnostic and tab to the recovery action. Check that the status dot stays with the status, the time includes its AM or PM marker on the same line, and the footer hint starts on its own centered line. Try a long localized value and verify it wraps inside the page. Repeat at desktop width with reduced motion and check the single-line footer. Keep codes, tokens and provider data out of captures.
