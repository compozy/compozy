---
id: MS-web-provider-auth-gate
area: MS
title: Provider editor offers credential controls only under bound-secret ownership
persona: Dora
journey: J-22
expected: Creating or editing a provider shows "Who owns authentication?" as three cards — Native CLI, Bound secret, None. Under Native CLI the surface carries only the provider-owned login and status commands plus the last reported native-CLI status; no credential slot, key field, or secret ref is rendered anywhere. Choosing Bound secret reveals one credential slot (slot name, target env, secret ref, required toggle); leaving Bound secret removes every slot and its pending value, and the saved request carries no credential_slots. A write input appears only for a vault: ref — an env: ref shows that the value resolves outside Compozy instead of offering a box to type one. On edit a stored credential shows presence and its reference only, with an explicit Rotate; the plaintext is never read back and cancelling a rotation leaves the binding untouched. RuntimeSelector never appears on this surface.
entry_points: web Settings window → Providers → New provider / provider card → Configure
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status: partial
fix_commits:
evidence: .compozy/tasks/modals-redesign/evidence/visual/task_04/VC-03;.compozy/tasks/modals-redesign/evidence/visual/task_04/VC-04;/Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa;docs/qa/evidence/2026-11-21-agy-native-acp-open-qa/live-agy-settings-card.png;docs/qa/evidence/2026-11-21-agy-native-acp-open-qa/live-agy-settings-editor.png;docs/qa/evidence/2026-11-21-agy-native-acp-open-qa/live-agy-settings-375px.png
last_report: docs/qa/reports/2026-11-21-agy-native-acp-open-qa.md
overlaps: MS-provider-detail-modal; MS-web-settings-providers-redesign; MS-web-entity-modal-shell
---


story: As a person running agent work I decide who owns provider authentication, and Compozy asks me for a key only when it is the one that has to hold it.

Introduced by the modal redesign (`.compozy/tasks/modals-redesign/`, `_techspec.md` §4.15–4.16 and §5.2 T3), task_04, implemented 2026-07-25. Before this change the credential fields were always rendered and merely disabled outside `bound_secret`.

The gate is a security boundary, not a layout choice: native ACP providers own their login state and MUST NOT require Compozy-bound credential slots (`internal/CLAUDE.md` § Provider auth boundary), and the daemon rejects `credential_slots` under any mode other than `bound_secret`.

src: web/src/systems/settings/components/provider-edit-form-auth-fields.tsx; web/src/systems/settings/components/provider-edit-form-credential-fields.tsx; web/src/systems/settings/lib/provider-draft.ts


## Reauthentication invalidates startup failures

1. With a native CLI provider logged out, attempt to create a session and observe the authentication-required diagnostic.
2. Complete the provider-owned login, then run the live authentication probe through the provider surface (`POST /api/providers/:provider_id/auth/probe`). Confirm it reports `authenticated`.
3. Immediately retry session creation, within the 30-second pre-start cache TTL. The daemon must probe readiness again and accept the authenticated provider, without restarting the daemon or changing provider settings.
4. Repeat through the UDS provider probe. A failed or canceled probe must not be treated as successful authentication. Other workspaces and profiles must still verify their own credentials.

## Settings keeps the last live sign-in verdict (#1249)

1. Configure a signed-in `native_cli` provider with a working `auth_status_command` and restart the daemon. Settings → Providers and `compozy provider list` show `Sign-in unverified` / `unknown`; opening the page runs no status command.
2. In the provider's overview choose **Check sign-in**. The probe runs in place (the editor does not open) and the row turns `Ready` with `Checked … ago`; `compozy provider list` reports `authenticated`.
3. Restart the daemon, start a session on that provider, then reopen Settings: the session's pre-start check alone turns the row `Ready`.
4. Edit the provider's command or status command. The row returns to `Sign-in unverified` until the next probe or session start.

2026-09-05 sessions-stability task02: shared HTTP/UDS success invalidates the daemon-owned pre-start cache. Focused API/cache tests cover the transition; this real-provider walk remains pending for final QA.

QA 2026-09-06 — sessions-stability selected scope: The real reauthentication/cache branch remains blocked-verify. The native Claude account reports loggedIn=true and successful prompts; Compozy classifies its auth probe unknown because no auth_status_command is configured. A separate real account/session with controllable expiry or provider rate limiting is required; no operator logout or credential changes were made. Existing owning cache/API evidence is reused, not substituted for that live branch. Evidence: docs/qa/reports/2026-09-06-sessions-stability.md.

The adjacent editor canary passed: Native CLI exposes no credential slot; switching only the unsaved draft to Bound secret reveals the declared slot fields, and switching back removes them. Cancel discarded changes. Root inspected provider-canary-{native-editor,bound-editor,restored-editor}.png and their DOM records. This does not close the real reauthentication branch.

## Protocol-owned login renders no credential controls

The `agy` built-in (Native CLI with `auth_acp_method = "oauth-personal"`, no native login
command) must render the same Native CLI card with provider-owned login only: no credential slot,
key field, or secret ref anywhere, and the login descriptor shows `source: auth_acp_method` with
the `agy` executable basename and `presence: present`.

2026-10-16 Task 04 browser check (E2E-003 Test A, deterministic Settings seed,
no Google account): `web/e2e/__tests__/settings.spec.ts` → "operator can inspect and edit the
Antigravity sign-in method without credential controls" passes. Observed: `Google Antigravity`
card reads `Sign-in unverified` (never Ready); keyboard Enter opens the inspector; the editor
shows `Sign-in method = oauth-personal` with zero credential slots and no `write-only config`
badge; an unrelated display-name edit preserves the method across save and reopen; focus returns
to the card; the 375px viewport keeps the method input reachable with no horizontal overflow.
Captures: `.compozy/tasks/agy-acp/evidence/task_04/captures/agy-settings-{card-unverified,method-preserved,method-narrow}.png`.
Unit/integration ownership stays UT-003/IT-005/IT-006, and the deterministic peer-backed
public-entry walk lives in `internal/daemon/agy_acp_entry_integration_test.go`.

QA impact 2026-11-16: the built-in now launches the Antigravity CLI as `agy acp`, so the Settings
fixture and login descriptor basename use `agy`; no credential controls were added or removed. The
2026-10-16 browser receipt covers the same surfaces under the superseded server name, and the
re-based deterministic browser walk remains CI-owned and was not executed for this change.

QA 2026-11-16 (native CLI, headed Chromium): Settings exposed provider-owned authentication and
no credential inputs, including at 375 px. Remote readiness reused existing CLI login; a clean-HOME
local probe returned `needs_login` without consent. A fresh Google consent/cancellation was not
performed. The environment restart removed the lab receipts before final audit; see
`docs/qa/reports/2026-11-16-agy-native-acp.md` for the scoped observations and acceptance blocker.

## Consented native CLI re-walk

QA 2026-11-17 (consented native re-walk): real Settings inspection passed in headed Chromium.
Enter opened the Antigravity card; Configure retained `oauth-personal`, named the available
`agy` app, and mounted no credential-slot/value controls. At 375 px the method remained reachable
without inspector-body horizontal overflow. No provider edit was saved.
Round 2 completed the provider-owned authentication boundary in a separate clean HOME:
real Google consent through the native CLI's documented headless login, product probe
`authenticated`, and `compozy provider auth login` reusing the store without a second consent.
A genuinely pending login was interrupted and stayed `needs_login`. This closes the AGY
native-CLI branch, not the unrelated bound-secret/rotation branches.
See `docs/qa/reports/2026-11-17-agy-native-acp-consented.md` and its persistent screenshot receipts.

## Harness switches preserve authentication ownership

Edit `agy`, keep Native CLI, switch the harness to `pi_acp`, clear the sign-in
method, and save. Reopening must retain `pi_acp` and `native_cli` without the
inherited `oauth-personal` method. An explicitly supplied nonempty ACP method
with `pi_acp` must still be rejected; unrelated edits with `acp` retain inheritance.
The saved provider overlay must retain `auth_acp_method = ""` for the explicit
clear rather than omit the key.

2026-10-17 automated regression: `TestAgyProviderSettingsUpgradeBoundary` saves
and reloads this switch through the Settings service; `TestProviderACPMethodValidation`
rejects explicit incompatible methods on both custom and built-in providers.
`TestProviderACPMethodMutationSemantics` and the AGY save/reload case also assert
that an explicit empty method is present in the persisted overlay.
`CGO_ENABLED=1 go test -race -cover ./internal/config ./internal/settings` passes.
This does not claim a browser re-walk or change the existing scenario verdict.

## Sign-in is re-verified after a restart, and the CLI agrees with Settings (#1302)

Isolated lab only: two or more synthetic `native_cli` providers whose `auth_status_command` is a
fake script (one reports `Logged in`, one reports `not logged in`), plus an alias whose
`runtime_provider` is `claude`.

1. Restart the lab daemon and wait for `provider_auth.startup_probe_done` in the daemon log. Without
   any manual probe, `compozy provider list -o json` reports `authenticated` with `last_probe_at` for
   the signed-in provider and `needs_login` for the other. Providers without an installed CLI and
   ACP-only providers are not probed.
2. Settings → Providers shows `Ready` with a success-tone dot and a muted label on the signed-in card,
   and the warning dot on the signed-out card. The alias card shows the Claude logo.
3. With the daemon running, `compozy provider auth status <provider> -o json` reports
   `probe_source: daemon`, and Settings shows the same verdict afterwards. With `--local`, it reports
   `probe_source: local`. With the daemon stopped, the default also reports `probe_source: local`.
   `--local --remote` is rejected, and `--remote` output keeps its daemon probe payload.

Automated evidence: `internal/daemon` `TestProviderAuthStartup`, `internal/providers`
`TestRunAuthStatusProbe`, `internal/cli` `TestProviderAuthStatusProbeSource`, the existing probe
route tests in `internal/api/core`, and the web `provider-detail-dialog` and `provider-logo-key` tests.

Verification 2026-11-05: isolated lab walk PASS (startup probe after two restarts, `probe_source` daemon/local/stopped, flag conflict, Ready success dot, alias logo). See `../reports/2026-11-05-usage-backoff-signin-boot.md`.
The scenario-level `qa_status` stays `blocked-verify`: the real-provider reauthentication branch above
is still unwalked.

## Signed out at daemon start, signed in afterwards (#1695)

Isolated lab only: a synthetic `native_cli` provider with a usage collector family (for example a
Claude alias with its own `CLAUDE_CONFIG_DIR`) and an `auth_status_command` whose result the lab controls.

1. Sign the provider out and restart the lab daemon. After `provider_auth.startup_probe_done`,
   `compozy provider list` reports `needs_login` and Settings → Providers shows `Needs sign-in`.
2. Sign the provider in outside CompozyOS. Do not run a manual probe or restart the daemon.
3. After the next successful usage collection (`provider_usage.collect ... status=ok`, at INFO because the
   status changes; a repeated result is DEBUG), the daemon log
   shows one `provider_auth.startup_probe` for that provider with `state=authenticated`.
   `compozy provider list` reports `authenticated` and Settings shows `Ready`, matching the Provider usage
   popover. Until that re-check finishes, the provider reads `Sign-in unverified`, never `needs_login`.
4. Further successful collections run no more status commands while the provider stays signed in.

Automated owners: `internal/providers` `TestAuthVerdicts` (a newer verified sign-in drops only an older
`needs_login`) and `internal/daemon` `TestProviderAuthStartup` (a dropped verdict is re-checked once and
converges to `authenticated`). Real-lab walk pending.

## A check that nobody waits for still finishes

Isolated lab only: a synthetic `native_cli` provider whose `auth_status_command` is a script. The script
writes `started`, waits for the file `release`, and then writes `stored`.

1. Select **Check sign-in** in Settings → Providers. Reload the page after `started` exists, then create
   `release`. The script writes `stored`, and no status process remains.
2. Repeat with `compozy provider auth status <provider> --remote` and Ctrl-C. The script writes `stored`.
3. Repeat, and stop the lab daemon after `started` exists. Create `release` immediately. The script writes
   `stored` before the daemon exits.
4. Repeat without `release`. After 30 seconds the script receives the stop signal, and 5 seconds later no
   status process remains.

Automated owners: `internal/providers` `TestAuthStatusCommandStoresItsLogin` and `internal/daemon`
`TestProviderAuthStartup`. Lab walk pending.

## A stored verdict never hides a current failure (#1267)

1. With a `native_cli` provider whose status command succeeds, run **Check sign-in** (or
   `POST /api/providers/:provider_id/auth/probe`). Settings shows `Ready · Checked …`;
   `compozy provider list` and `GET /api/providers` report `authenticated` with `last_probe_at`.
2. Make CLI resolution fail with a non-not-found error (remove execute permission from the
   resolved executable). Settings, `compozy provider list`, and `GET /api/providers` show the
   declared resolver error (`unknown`, message names the failure) and no `last_probe_at`.
3. Restore the permission. The row returns to `Ready` with the earlier check time (the verdict is
   still valid for the same config and auth home).

A plain missing binary yields `missing_cli` and does not exercise this branch. Automated owners:
`TestAuthVerdicts`, `TestPreStarter` (session auth home), `TestProviderAuthHandlers` (IT-001),
`TestProviderAGYACPProbe` (IT-002: ACP deadline/cancel never records).

QA 2026-11-04 (#1267, build df98dd0b6): PASS in an isolated lab with a synthetic native CLI —
steps 1–3 verified on `compozy provider list --json`, `GET /api/providers`, and
`GET /api/settings/providers`. Report: `docs/qa/reports/2026-11-04-provider-auth-verdict-cache.md`.

## QA 2026-11-21 (AGY Settings & Playwright E2E PASS)

- Playwright E2E `web/e2e/__tests__/settings.spec.ts -g "Antigravity"` (4.3s) and unit suites (`provider-detail-dialog.test.tsx` 20 tests, `use-provider-detail-body.test.tsx` 4 tests) passed on rebased `3bf59ba3a`.
- Live Chromium Settings walkthrough verified `Google Antigravity` (`Ready · 9 models`), keyboard `Enter` inspector opening, `oauth-personal` + `agy Available` with zero credential slots/inputs, and `375px` viewport horizontal overflow `<= 1px`.

## A routed provider does not ask for its own sign-in (spec `provider-proxy`, 2026-12-30)

Not walked. Use an isolated lab with the controlled proxy server of `RT-provider-proxy`.

1. Sign out Claude Code and connect the proxy with an available Claude Code account. Its card reads **Ready**, not **Needs sign-in**.
   A new session starts without a sign-in on this computer.
2. Open **Configure** for this provider. Native CLI ownership is the same as before, and no field contains a proxy key.
3. Open **Edit…** in the **Provider proxy** group. A saved key reads **Saved**. The value does not return to the form, the page or the
   API response.
4. Turn off the proxy. The card reads **Needs sign-in** again.
5. Change a provider to a bound secret. It keeps its direct route, and its row says **This provider uses its own API key.**
