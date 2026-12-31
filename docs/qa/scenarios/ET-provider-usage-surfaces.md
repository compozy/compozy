---
id: ET-provider-usage-surfaces
area: ET
title: Read and refresh provider usage through profile-scoped public surfaces
persona: Ada
journey: J-provider-usage
expected: HTTP, UDS, CLI and native tools expose the same profile-scoped cache without credentials; only local explicit actions can authorize Keychain access; rows of a provider proxy add pool and accounts with hidden names, and only the local operator can read full names.
entry_points: compozy provider usage; compozy provider usage list --accounts; /api/provider-usage; compozy__provider_usage_list; compozy__provider_usage_refresh; compozy__provider_proxy_status
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-11-07-provider-enable-toggle.md
overlaps: APP-provider-usage-tray; RT-provider-proxy
---

Provider Usage slice B2 adds the backend surfaces. The spec's trailing QA pair owns the integrated
walk and final verdict after all slices merge. Focused integration tests are supporting evidence,
not a completed operator walk.

1. Configure two profiles with distinct declared OpenRouter credentials. Refresh each through HTTP
   and UDS and compare its CLI JSON with the cache read. Verify the provider fixture receives only
   the credential belonging to that profile.
2. Read without a selector as an operator and as a profile-bound agent. Expect the default profile
   for the operator and the bound profile for the agent. Reject aggregate reads and conflicting
   agent selectors with the documented structured errors.
3. Connect SSE before refreshing. Capture `ready`, a subsequent `provider_usage_changed`, reconnect
   readiness and a changed boot ID after restarting the daemon. Frames contain revision metadata.
4. Invoke both native tools from the non-default profile. Confirm background refresh cannot request
   interactive intent or grant consent, and returned JSON excludes secrets and credential fingerprints.
5. On a non-default profile, turn Claude Keychain access on locally with the settings PATCH
   `collection_profile` selector, then off. Verify one explicit collection for that profile only,
   credential invalidation on revocation, and metadata-gated Keychain reads for gateway/app-token/agent actions with existing consent.
   After an OS denial, background ticks reject unsafe metadata and recover if OS access becomes available.
   After cached token expiry, reread the routed item: renewed credentials recover automatically;
   an actually expired native credential directs the operator to `claude /login`.
6. Disable usage during a collection. Verify cancellation, the disabled envelope and refresh 409.
   Change the refresh interval and verify the active scheduler adopts it. Disable/remove one target
   during a multi-request collection and verify it sends no further request while another profile
   continues. Cache reads stay responsive during canceled-flight cleanup. Delete a profile and verify its
   stream closes and no collection is scheduled for it.
7. Exercise foreign-origin app tokens: all three GET routes are allowed, refresh is forbidden, and
   revoked tokens retain the existing authentication failure.
8. Verify CLI `--wait 90s` exits one, consent guidance and experimental footer, and `--wait 0s`
   returns promptly while the daemon owns the collection.

B2 supporting checks: `TestProviderUsageTransportParity`, `TestProviderUsageIntent`,
`TestProviderUsageRefreshBounds`, CLI ProviderUsage tests, `TestProviderUsageResolver`,
`TestProviderUsageNativeProfile`, app-access policy and native descriptor registry suites.

A transient publication-fence resolution failure retains same-owner stale values; recovery retries only
the ownership/publication check, not another provider request.

Review remediation supporting checks: `TestUsageFenceAndWait` (same-ref credential rotation and
per-target cancellation), `TestUsageScheduling` (failed fence recovery and deleted profiles),
`TestProviderUsageConsentProfile` (IT-004/IT-005), `TestDaemonProfileEventRecorder` (deletion wiring),
and the real-daemon CLI journey E2E-005 in `web/e2e/__tests__/provider-usage.spec.ts`.

## PR review regression checks

- After a successful Claude Keychain collection, replace the native login's account evidence and
  credential. Background refresh discards the old account and requests local explicit Refresh.
  Send that explicit request within 30 seconds of the old success: it must collect the replacement
  immediately, publish its plan and usage, and support later background collection. Repeat with
  provider route changes to `CLAUDE_CONFIG_DIR`, `CLAUDE_SECURESTORAGE_CONFIG_DIR`, and `HOME`.
  `TestUsageService/Should_recover_Claude_usage_after_switching` exercises these branches with an
  isolated filesystem, fake Keychain, and local HTTP provider; it does not certify the desktop walk.
- Switch a file-backed native login from account A to B, then list usage before the refresh interval.
  Account A's values disappear immediately and background collection starts for B. Repeat with logout,
  unreadable credentials, and a Codex auth-store change; cache reads never touch the Keychain; scheduled collection may silently reacquire consented credentials.
- Override a native-login provider with bound-secret auth, or a key provider with native auth.
  Its row is `unsupported` with `no_collector`; no credential from the other auth mode is read.
- Add a second Claude account as a custom provider (`runtime_provider = "claude"`, `native_cli`, launch
  `command` prefixed with `env CLAUDE_CONFIG_DIR=<its dir>`) and sign it in. `compozy provider usage list`
  shows its own row with its own windows; the built-in `claude` row keeps the default account's values.
- Delete a custom provider with a saved usage toggle. The same config write removes its usage override.
- When Cursor returns only auto/API percentages, the monthly total remains unknown, including 100/0.
- Reload settings or change another section after enabling Claude Keychain access in config.
  Neither action may request interactive Keychain authorization, even with an ordinary profile selector. A local usage PATCH with
  the collection profile owns the initial consent collection; a cold restart uses the background metadata gate and offers explicit recovery if access is unavailable.
- Create or delete a profile while credential resolution is slow. The mutation completes independently
  of usage reconciliation; queued events coalesce and daemon shutdown cancels and joins reconciliation.
- Save a provider route after its startup collection finishes. Its old usage disappears and the
  replacement collects promptly without waiting for the refresh interval (E2E-001).
- Omit collection_profile from a local provider-usage consent PATCH: exactly one collection runs for
  default. An ordinary profile query must not redirect it; reload and remote writes remain background.
- Disable usage or shut down while scheduled profile/credential resolution is blocked. The owned
  scheduler context cancels that resolution and shutdown joins it without timing out.
- Create a profile after the scheduler's startup tick. Its eligible providers receive their first
  background collection promptly; repeated profile reconciliation joins existing flights.

## Targeted verification — 2026-10-24

The issue-955 isolated macOS walk verified startup collection for two profiles, missing-login
guidance, and browser Refresh targeting with real OAuth usage and independent API readback.
The profile mismatch was reproduced through the real HTTP middleware and repaired, then re-walked.
See [the run report](../reports/2026-10-24-issue-955.md) for evidence and limits. The broader scenario
remains untested because packaged desktop, all transport/security variants, and forced native-token
expiry were not part of this targeted walk.

## Claude Keychain rewrite regression (#1023)

- With existing consent and a fresh daemon cache, create a disposable generic-password item with
  `/usr/bin/security`, read it through the background reader, then update its synthetic secret with
  `add-generic-password -U ... -X` without `-T`. Both reads must succeed without a dialog.
- Create a disposable item that trusts only another application. The background metadata preflight
  must reject it as `needs_consent` / `keychain_denied` without launching `security -w`.
- An explicit refresh uses `security` as the secret reader, so any authorization prompt belongs to
  `security`, not osascript. The remaining osascript helper reads only metadata with UI disabled.
- A background reader that exceeds 1.5 seconds is killed as a process group, publishes no partial
  secret, and returns `needs_consent` / `keychain_read_timeout` with **Refresh**. The diagnostic must
  remain visible in the expanded row. An item mutation between preflight and read can briefly
  display a prompt before client termination; the timeout bounds this race, not macOS itself.
- Delete every disposable item. Never mutate the operator's Claude item or use a real token as
  test data. The widened-partition reset is established from Apple's `ItemImpl::updateSSGroup`
  source; it does not require a human grant on this host.

Targeted evidence: [issue-1023 report](../reports/2026-10-29-issue-1023.md). The broader scenario
retains its existing status; unrelated transports and packaged-desktop journeys are not claimed.

QA impact 2026-11-01 (responsiveness audit): hold a local credential-evidence read for one
profile while reading another profile and clearing/removing the original profile's provider
route. Unrelated reads and authoritative invalidation must complete independently of that I/O;
a late read result must not restore quota/account data after credential reset or route removal.
Repeat the existing logout, atomic credential-file replacement and ownership-change checks,
including A-to-B-to-A login while a read waits and a newer verified A publication succeeds
without a credential-clear operation. The delayed B mismatch must not clear that newer quota.
The controlled fixture uses temporary synthetic credentials and loopback quota HTTP only;
measurements of its injected I/O delay are not production/provider latency claims. Focused
service tests and the contention benchmark are recorded in
`../reports/2026-11-01-performance/usage-dashboard.md`; real transport/browser re-walk remains
owned by the enclosing audit until evidence is recorded there.

2026-11-02 review follow-up: repeat A-to-B-to-A with a newer successful `Envelope`
read instead of a collection, including a restored unchanged-file cache hit. The
older B mismatch must not clear the successfully revalidated A snapshot. A newer
failed validation must not suppress that mismatch. The existing `TestUsageService`
table covers these boundaries with real temporary files and loopback HTTP; both
positive races failed before the correction and the final focused race suite passes.
This adds no claim about live provider credentials or the broader scenario verdict.

2026-11-02 reverse-order review follow-up: pause an owner-A credential probe, write
owner B, and pause a second probe after it reads B. Let A apply first, then release
B. The second `Envelope` must obtain fresh evidence after the sequence collision
and discard A's quota while B remains current. Repeat across three collisions;
cancel during a recheck and verify that no further credential probe starts. A
recheck that observes the same owner with a validation error must retain the
last-good quota without inventing an ownership mismatch. Existing A-to-B-to-A,
cached-read, failed-read and unrelated-profile checks remain required.

Targeted evidence: the reverse-order case failed before the production correction;
the canonical `TestUsageService` race suite and package lint pass, with behavioral
negative controls for rereading, the sequence fence, cancellation and error handling.
See the reverse observation-order section of
`../reports/2026-11-01-performance/usage-dashboard.md`. This uses temporary synthetic
credentials and loopback HTTP; it does not change the broader scenario verdict.

## Alias account selector (#1266)

Run in an isolated lab with synthetic Claude config dirs only; never the operator's accounts.

1. QA-1 — Configure aliases `claude-mm1` and `claude-mm2` (`runtime_provider = "claude"`,
   `native_cli`) whose `command` assigns their own `CLAUDE_CONFIG_DIR`, one as a leading
   `CLAUDE_CONFIG_DIR=<dir> …` and one inside `env -u ARGV0 CLAUDE_CONFIG_DIR=<dir> …`. Refresh each.
   Neither row carries the "Set … in this provider's command" message, each refresh leaves the daemon
   (observable through a logging `HTTPS_PROXY` stub), and `compozy provider usage list -o json`
   matches `GET /api/provider-usage` rows, including `collector_id: "claude"` on both aliases and no
   `collector_id` on built-in rows.
2. QA-2 — Add `claude-mm5` with no `CLAUDE_CONFIG_DIR` in its command (the daemon environment may
   still define one). Refresh it: the row is `signed_out` / `auth_missing` with
   "Set CLAUDE_CONFIG_DIR in this provider's command so CompozyOS reads its own sign-in", no request
   leaves the daemon for it, and the daemon log has `provider_usage.alias_selector_missing` without
   any path value. Repeat with `CLAUDE_CONFIG_DIR=` (empty) and `env -u CLAUDE_CONFIG_DIR`. When the
   effective selector changes (for example the daemon environment gains
   `CLAUDE_SECURESTORAGE_CONFIG_DIR`), the next refresh shows the new key in the message. Remove the
   alias: its row disappears.

Supporting checks: `TestApplyLaunchEnvironment`, `TestProviderUsageResolver/Should_fail_closed_…`,
`TestProviderUsageAliasSelector` (IT-001/IT-002 with the real Claude collector), `TestAccountSelector`,
`TestUsageService/Should_publish_a_changed_resolver_error_under_the_same_status`.

Targeted evidence: [#1266 report](../reports/2026-11-04-provider-usage-runtime-alias.md) — QA-1/QA-2 Pass
(BUG-20261104-alias-selector-log-repeats fixed). The broader scenario keeps its status.

## Rate-limit backoff and one collection per account (#1302)

Isolated lab only: a loopback usage fixture that counts requests per account header and answers
`429` with `Retry-After: 0`, synthetic Codex auth files, two profiles that resolve the same account.

1. Refresh the account from profile A with `compozy provider usage refresh codex -o json`. Expect
   `status: rate_limited`, and `next_refresh_at` and `error.retry_after` five minutes after the check.
   The fixture logs one request.
2. Refresh again with background intent before the cooldown ends, from A and from B. Expect no new
   fixture request; profile B shows the same `rate_limited` row and the same `next_refresh_at`.
3. Trigger a second 429 inside the same daemon run (an explicit refresh spends the bypass; a
   restart would clear the in-memory streak). Expect a ten-minute cooldown, then 20, 40, and 60 minutes on later strikes. One successful response resets
   the next cooldown to five minutes.
4. With the fixture answering 200, refresh both profiles at the same time. The fixture logs one
   request for the account, and both profiles show the same windows.
5. Reuse A's successful result from B before its `MaxAge` expires. Both rows retain the original
   `measured_at` and `next_refresh_at`. Refresh B after the original collection exceeds `MaxAge`;
   expect a new fixture request even if B reused the data recently.
6. Run one explicit refresh during a cooldown. It sends one request; a second explicit refresh from
   either profile sends none until a success.

Automated evidence: `internal/providerusage` `TestUsageRateLimitBackoff`,
`TestUsageSharedAccountCollection`, the `rateLimitUntil` table in `TestFoundations`, and the
pre-existing ownership, read-fence, and scheduling suites (race-enabled).

Verification 2026-11-05: isolated lab walk PASS (floor, explicit-bypass strike 2, cross-profile single request for 429 and 200). See `../reports/2026-11-05-usage-backoff-signin-boot.md`.
This section-level walk leaves the scenario-level `qa_status` unchanged; the scenario's original
steps 1-8 (top of this file) still need their integrated walk.

QA impact 2026-11-07 (issue #1326, provider enable toggle): A turned-off provider resolves to the usage `disabled` status: it leaves the aggregate usage views and is not collected (no provider requests). Settings → Provider usage shows "Provider disabled" on its row. `provider_usage.providers.<id>.enabled` is never rewritten by the toggle. Status reset to
`untested`; `RT-provider-enable-toggle` and the spec task_07 own the walk.

QA 2026-11-07 (issue #1326): walked in an isolated lab — see `docs/qa/reports/2026-11-07-provider-enable-toggle.md`.

### Incomplete profile provider at startup (#1505)

In an isolated home, add `[providers.ghost]` with `enabled = false` to the default
profile config, without defining `ghost` globally. Repeat with a disabled alias that
sets `runtime_provider = "claude"` but has no command. Start the daemon with usage
collection enabled, then repeat with `[provider_usage] enabled = false`. Startup
must reach readiness, resolvable built-ins and configured aliases must retain their
usage targets, and `ghost` must be absent. The daemon emits
`provider_usage.provider_unresolved` once per unresolved profile/provider pair. Reads
do not repeat the warning; resolving the provider clears it so a recurrence warns again. Session
admission still rejects the undefined provider. Malformed profile TOML remains an
error. Do not use an operator's real home for this check.

Supporting regression: `TestProviderUsageResolverDisabledProviders` exercises the
real profile overlay and full daemon boot with collection disabled for credential
isolation, using temporary homes and dedicated sockets/ports. This is automated runtime
evidence, not a completed UI walk.

## macOS leftover credential file (#1642)

In an isolated macOS fixture with synthetic credentials, place an expired
`.credentials.json` beside a valid routed Keychain login. With consent enabled,
background collection must show the Keychain account's usage with one silent
Keychain read, then reuse the cached login on later polls without another read or
any prompt. Explicit Refresh may read the Keychain as it does without a file. A
valid file must still win without any Keychain read. With an expired file and
consent off, show `Needs access to its login in Keychain`; with denied or timed-out background
access, show the existing access-recovery state; with no Keychain login, keep the
file's `Run claude /login` diagnosis. Linux and Windows still use only the file.
Never read or modify real credentials.

Owning automated coverage: `TestClaudeKeychain` and `TestClaudeCollector` in
`internal/providerusage/claude_test.go`. Not walked locally for this change: the
operator requires CI-only verification and forbids QA daemons and real credentials.

### Disclosure preferences

Expand a provider with a long plan name and an unavailable provider group in a narrow Usage
window. Confirm the expanded name, plan and status remain readable. With reduced motion set in
the app, disclosure arrows should update without animation even when OS animations are enabled.

With RTL enabled, open the Usage window and expand a provider with a spend cap. Compare the row
cue, reset countdown, measured time and spend with the LTR view. Confirm the controls mirror
while the values still read `12%`, the reset wait and `$12.40 of $50.00` in that order.

## Provider proxy accounts (spec `provider-proxy`, 2026-12-30)

Not walked. Use a controlled server and fictional account names.

1. Read `GET /api/provider-usage` over HTTP and UDS with a connected proxy. A routed provider has `pool`, `accounts` and one window with
   the ID `pool`. Its `used_percent` is the share of accounts that are not available: two of five gives 40.
2. Read `compozy provider usage list`, then add `--accounts`, then `--show-accounts`. The first has one row per provider. The second has one
   row per account of the proxy, hidden names and the hint. The third has full names on the host.
3. Read `?account_names=full` as the local operator, as an agent, from a paired device and with an app token. Only the first gets full
   names. `?account_names=other` returns `invalid_request`.
4. Call `compozy__provider_usage_list` for a direct sign-in. Its e-mail address is hidden too.
5. Confirm that `used_percent` of a direct sign-in agrees with the CLI, and that the web shows 100 minus this value.
6. Refuse the client key and then the management key. The row keeps the code `provider_proxy_client_key_refused` or
   `provider_proxy_management_key_refused`, and no response contains a key.
