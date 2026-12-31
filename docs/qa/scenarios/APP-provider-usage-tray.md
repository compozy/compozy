---
id: APP-provider-usage-tray
area: APP
title: See the remaining quota of each account from the menu bar, the Usage panel and the Usage app, and grant Claude and Antigravity Keychain consent
persona: Bruno
journey: J-provider-usage
expected: The Usage item in the menu bar shows the lowest remaining limit, the pinned account, or the count of available accounts with a provider proxy, with an accessible label. The Usage panel and the Usage app show accounts in provider groups with the remaining quota and the reset time of the selected period. A row that has no numbers gives its reason and its button in the row. Reset windows show the present and the next window of each account. Pin, hidden names, period and sort stay on the device per profile. Refresh and Allow run explicit refreshes, while opening the panel and the scheduler stay background. Claude Keychain authorization on macOS is requested by local explicit actions. Background reads enforce metadata checks and a short timeout, and denial, token expiry and daemon restart each show their recovery. Settings changes apply live. CLI, HTTP, UDS and native tools return the same profile-scoped envelope with used_percent.
entry_points: menu bar Usage item; Usage panel; Usage app (/usage); Settings → Provider usage; compozy provider usage list|refresh; GET/POST /api/provider-usage*; compozy__provider_usage_list; compozy__provider_usage_refresh
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-10-29-issue-1023.md
overlaps: ET-provider-usage-surfaces
---

Added 2026-10-21 for the Provider Usage spec (`.compozy/tasks/provider-usage/`). Walk it in the
desktop app on macOS with real Claude Code and Codex logins, then repeat the panel branches in a
plain browser. `ET-provider-usage-surfaces` owns the transport details (two-profile credentials,
SSE reconnect, app-token middleware); this scenario owns the operator journey. Untested until walked.

Never run an explicit Claude refresh against a lab whose `USER` differs from the Mac's login user:
the Keychain lookup uses the local username and would prompt for the operator's real item.

QA lab setup: bootstrap with `--profile targeted --required-surface provider
--enable-provider-usage` when walking account usage. Collection is disabled by default,
including playbook/live-provider labs. For a mock-only targeted API/runtime walk,
omit the provider surface: confirm no lab `.codex/auth.json` or global skills/cache
links, zero `provider_usage` log lines, and clean manifest teardown. Live-provider
setup must retain authentication under its declared operator/isolated home policy.
After teardown verify `provider_resources_removed`, no resource errors, and no copied
credential remains. Run stale-lab recovery only for labs you are authorized to stop.

The view changed on 2026-12-30 (spec `provider-proxy`). The web shows remaining quota for every operator, also without a
proxy. The sections below describe the new view. Dated records keep the words of the view that they tested.

Codex end to end (file credential store, `codex login` done, no provider proxy):

- the **Usage** item sits right before the bell, after the desktop pager and **All desktops**. While the first
  usage read is pending, it holds that slot in its loading shape, so the answer does not move the pager. An answer with no
  target removes the item and leaves no gap;
- the item shows the mark of a provider and the lowest remaining limit. The accessible name starts with `Usage`, then
  gives the account, the limit, the quota left and the reset time, for example `Usage, Codex, Weekly 28% left, resets in 2d 4h`.
  A warning mark appears at 10% left or less. Hover shows the lowest limit of each provider, and a line below it with the reset time;
- make a refresh fail and keep the old numbers. The card adds `Last reading failed` and `Read at 21:52` below the limit, and the
  accessible name of the item says the same. A reading of another day gives the day. Stop the daemon. The card shows
  `CompozyOS unavailable` with the time of the last reading. Repeat in `pt-BR`;
- with a proxy and a controlled server, return `allowed: false` or `limit_reached: true` for a Codex account that has quota in each
  limit. The account shows 0% left with no reset time, and `used_percent` is 100. Repeat for one model. Only the limit of that
  model changes. If a limit is already at 100%, the numbers and the reset time stay;
- click the item. The panel has the tabs **All** and one per provider, the periods **Weekly** and **5 hours**, and one group per
  provider with `1 of 1 available`. The Codex row shows the login, the plan, the remaining percentage and the reset wait. The value and `used_percent` of
  the CLI add up to 100;
- `unsupported` and `disabled` providers are in one closed group at the end (`N providers without usage data`) that opens to each
  name and reason;
- click the row. The details show each limit, the credits, the account, the plan, the source and the **Last reading**. Open a
  second row: the first one closes. Esc closes the panel, and the focus returns to the item;
- opening the panel refreshes only rows older than 60 s (background). **Refresh** in the panel head refreshes explicitly and keeps the
  numbers visible. A second **Refresh** within 30 s does not collect again;
- **Open Usage** opens the Usage window with the same content. It updates live while the panel refreshes. In a wide window, the
  accounts and the reset windows are side by side. In a narrow one, **Show reset windows** and **Show accounts** change the view;
- set `cli_auth_credentials_store = "keyring"` in `$CODEX_HOME/config.toml`: Codex moves to
  the closed group with the keyring message and no keyring prompt appears; restore `"file"`.

Claude on macOS (login in the Keychain, no usable `.credentials.json`):

- with consent off the row reads `Needs access to its login in Keychain` with **Allow** beside it, and the CLI table ends
  with the `keychain_access true` hint; no macOS prompt appears from opening the panel or waiting
  through a background interval;
- **Allow** saves the Settings switch; the daemon runs exactly one explicit collection and the web only invalidates its query (no follow-up refresh POST); macOS asks for
  `Claude Code-credentials`; **Allow** fills Session, Weekly, per-model weekly, and Extra usage;
- **Deny** shows `Keychain access denied` with **Try again**; background retries reject unsafe metadata without reading the secret and recover when OS access becomes available;
- with Claude Code signed out of the Keychain (no `Claude Code-credentials` item), **Allow** ends in
  `Signed out.` with the sign-in instruction, not a denial;
- while the loaded token is valid, background refreshes keep the row fresh without a prompt; once
  it expires the daemon silently rereads the exact routed item. If Claude Code has renewed it, usage
  recovers automatically; an actually expired credential directs the operator to `claude /login`;
- `compozy provider usage refresh claude` from the host terminal behaves like **Allow** once
  consent is on and prints only the Claude row; a gateway device sees `Approve on the host Mac: open CompozyOS there and refresh`
  and uses the background metadata gate;
- restart only the isolated lab daemon: rows read `Loading…` until their first collection; Claude
  recovers automatically when consent is still on and OS access is available;
- sign in to Claude Code with another account or sign out: the old numbers disappear instead of
  turning stale;
- within 30 seconds of a successful collection, switch the native Claude login to another account
  and let a background refresh reread the replacement login. Click the row's **Refresh** immediately:
  the new account's usage and plan appear without waiting for the previous collection's freshness
  window. The next background interval refreshes that account without another Keychain read;
- repeat with a provider route selecting another `CLAUDE_CONFIG_DIR`,
  `CLAUDE_SECURESTORAGE_CONFIG_DIR`, or `HOME`. Usage follows the provider route, and other profiles
  retain their own login. Missing or unreadable account evidence still forbids background token reuse;
- turn **Claude Keychain access** off: the loaded login and snapshot are dropped immediately.

Antigravity on macOS (`agy` signed in; its login is the `gemini`/`antigravity` Keychain item):

- with consent off the `agy` row reads `Needs access to its login in Keychain` with **Allow**, and the CLI table ends with
  `Google Antigravity: Needs Keychain access. Allow it with: compozy config set
  provider_usage.providers.agy.keychain_access true`; no macOS prompt appears;
- **Allow** (or the **Antigravity credential access** switch) saves consent and runs one explicit
  collection; the row shows the plan and one Session and one Weekly window per model group, labeled
  `<group> · Session`/`<group> · Weekly`, with reset times;
- background refreshes keep the row fresh without a prompt while `agy` keeps renewing its token;
  with `agy` idle past its token expiry the row reads `Signed out.` with the instruction to run `agy`,
  and a later `agy` run recovers it on the next refresh;
- a custom provider with `runtime_provider = "agy"` reads `Usage not available for this provider` and its consent is
  never used; disabling **Antigravity credential access** returns the row to its consent text and **Allow**;
- without `agy` on the daemon host, the row appears among providers without usage data, gives
  installation guidance, and never requests Keychain authorization;
- clicking **Allow** on both the Claude and Antigravity rows while the first save is in flight
  preserves both grants, including when the browser reports offline and the local daemon responds;
- `compozy__config_set provider_usage.providers.agy.keychain_access true` is refused.

Antigravity on Linux and Windows (`agy` signed in as the daemon user):

1. On Linux, use a D-Bus session with an unlocked Secret Service keyring. On Windows, use Credential Manager.
2. Refresh `agy` with consent off. Confirm `needs_consent` and no credential store read.
3. Click **Allow** in the Usage row. Confirm the plan, usage percentages, and reset times.
4. In Settings → Provider usage → Privacy, disable **Antigravity credential access**. Confirm that **Allow** returns.
5. Enable consent again. On Linux, lock the keyring and refresh. Confirm that the row asks you to unlock it.
6. On Linux, repeat without a session bus or Secret Service. Check the recovery message in the row and CLI.
7. On Windows, sign out of `agy` and refresh. Confirm `auth_missing` directs you to the Antigravity CLI.
8. With a personal Google account and no Gemini CLI login, refresh `gemini`. Confirm the message directs you to Antigravity.

The Linux and Windows live login walk is pending. WSL2 without D-Bus cannot use this collector.

Key-based providers and settings:

- with an OpenRouter or Vercel AI Gateway key bound to the profile, the row shows balance and cap
  amounts in native units; a z.ai key without a coding plan reads `No coding plan on this key`;
  a provider without a key reads `Signed out`;
- In Settings → Provider usage, confirm the interval announces the visible stale-data check
  when opening the Usage panel. Open **About background refresh** by keyboard and by touch.
  Only the manual Refresh instruction belongs in the hint. Dismiss with Escape or an outside
  tap and verify the interval is unchanged. The effects of turning off collection and privacy
  notices remain visible. This help interaction still needs a walkthrough.
- Settings → Provider usage: the interval select offers 1m–1h and applies live; a provider switch
  off removes its row from the menu bar, the Usage panel, the Usage app, and unfiltered CLI list (`list <id>` shows
  `disabled`); **Show provider usage** off removes the menu bar item, and `compozy provider usage list`
  prints the turned-off message while `refresh` exits 1 with `provider_usage_disabled`;
- with **Show provider usage** off, the Usage app offers one **Open settings** button and no second
  settings link;
- On a Linux or Windows host, `keychain_supported` remains `false`. The Antigravity privacy switch
  and consent action are available. Claude's macOS consent action stays hidden.

Parity and profile isolation:

- the CLI JSON, `GET /api/provider-usage` over HTTP and UDS, and `compozy__provider_usage_list`
  from an agent session return the same revision and rows for the same profile;
- `compozy__provider_usage_refresh` from an agent always uses the background metadata gate, even with consent on, and
  `compozy__config_set provider_usage.providers.claude.keychain_access true` is refused while
  `provider_usage.providers.<id>.enabled` is accepted;
- switch the shell to a second profile with different logins: the menu bar item, the panel, and
  `--profile <name>` CLI read only that profile's numbers; no surface combines profiles.

PR review regressions:
- Open the panel with a first-fetch Loading row and no active collection. Opening requests a
  background refresh; a row with an active collection is not requested again.
- Fail an explicit Refresh or Try again request, then let the envelope read succeed. One error toast
  explains the rejected action while cached numbers remain visible. Background failures do not toast.
- Fail Allow's settings save. One Keychain error toast appears, and no explicit refresh is sent.

2026-10-22 qa-impact (#900 shell UI polish): every provider row, signed-out ones included, now
starts collapsed to one line with a compact trailing cue (percent used, or a word such as
`Signed out`, backed by its status dot); the reason line and its action (**Allow**, **Retry**,
**Try again**, **Refresh**) and the per-window detail appear only after expanding the row. The
Usage app no longer opens every row expanded. The shared `ScrollArea` bar now overlays a reserved
gutter and shows only on hover, scroll, or keyboard focus. Re-walk the expand-then-act steps;
status stays `untested`.

### Automatic recovery and explicit feedback

- In two operator profiles with consent, open the tray and Usage app after a fresh lab startup.
  Each profile independently acquires its routed credentials without a prompt or a previous explicit
  refresh. Expire the cached credential and let Claude Code renew its native item; the next scheduled
  collection must recover. Never alter the operator's credential to manufacture expiry.
- Switch profiles and refresh a single row. Verify the POST names the displayed profile and provider,
  the busy indicator appears, and an unsuccessful collection ends with a precise visible result.
- From a gateway client, a cached-login refresh warning explains that OS authorization must happen
  on the host Mac. Refresh uses the background gate and never requests interactive intent.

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

## Alias split-string safety (#1250)

Configure a disposable Claude alias with `env -S` and a quoted
`CLAUDE_CONFIG_DIR` containing `\_`, then refresh usage. Collection must report
provider unavailable instead of reading the default account or an incorrectly
decoded path. Split strings with `$` expansion also report unavailable; plain
split strings continue to select the alias account.

Validation: covered by the focused resolver suite; live account walk not run in
the overloaded-host repair scope.

## Alias rows in Settings and logos (#1266)

QA-3 — With Claude aliases configured, plus a Codex alias whose `CODEX_HOME` keeps its login in the
system keyring (its row is `unsupported`):

- Settings → Provider usage lists the built-in providers, then each eligible alias by its display
  name (for example "Claude (mm1)") with the Claude mark. Aliases with an unsupported auth mode or no
  collector family are not listed; a saved toggle for a removed alias stays listed.
- Turn **Show provider usage** off: the refresh cadence hides, the Providers group stays visible and
  editable, and saving an alias switch writes only `provider_usage.providers.<alias>.enabled`.
- In the usage popover and Usage app, alias rows show the Claude mark; the unsupported Codex alias in
  the quiet group shows the Codex mark. Disabled rows stay hidden from the panel (unchanged).
  `data-provider`, row actions, and refresh targets keep the alias ID.

Supporting checks: `-provider-usage-settings-page.test.tsx` (UT-010–UT-012) and
`provider-usage-panel.test.tsx` (UT-013/UT-014).

Targeted evidence: [#1266 report](../reports/2026-11-04-provider-usage-runtime-alias.md) — QA-3 Pass. The
broader scenario keeps its status.

QA impact 2026-11-07 (issue #1326, provider enable toggle): The usage tray drops a turned-off provider's row immediately after a Settings toggle and makes no usage requests for it; it returns after re-enabling. Status reset to
`untested`; `RT-provider-enable-toggle` and the spec task_07 own the walk.

QA 2026-11-07 (issue #1326): not walked live — labs disable provider usage collection by contract. The tray row removal is covered by `TestProviderUsageResolverDisabledProviders` and the web usage tests; status stays `untested` until a live-provider lab walks it. See `docs/qa/reports/2026-11-07-provider-enable-toggle.md`.

## macOS leftover credential file (#1642)

Repeat Allow, explicit Refresh and background collection with an expired leftover
`.credentials.json` beside a valid routed Keychain login. The row must show the
Keychain account's usage, and background polls must never open a Keychain dialog.
With consent off and an unusable file, the row reads `Needs access to its login in Keychain` instead of a
login-expired message.

The fallback and platform matrix is owned by
[ET-provider-usage-surfaces](ET-provider-usage-surfaces.md#macos-leftover-credential-file-1642).
This change has not been walked locally: the operator requires CI-only verification
and forbids QA daemons and real credentials.

## OpenCode Go limits (#1540)

1. Sign in to an OpenCode Console workspace with a Go subscription on the daemon host.
2. Refresh OpenCode in Settings → Provider usage.
3. Check the rolling, weekly, and monthly percentages and reset times in the Usage app.
4. Sign in to a second account with a separate `XDG_DATA_HOME`. Refresh its OpenCode alias.
5. Check the alias's workspace label and limits. Remove its `XDG_DATA_HOME` assignment and refresh.
6. Check that the alias reports `signed_out` and displays no usage windows.
7. Refresh a signed-in test account with an active automation. Check that it reports `provider_unavailable`.

`TestCollectors`, `TestCollectorBoundaries`, `TestUsageService`, and `TestProviderUsageAliasSelector`
cover the collector, publication, and routing in CI. The live account walkthrough is pending.

### Reading limits in narrow panels

Applies to the open row of the new view. In both LTR and RTL, check that expanded details align with the provider name and limit figures align at the end when space permits. In the tray popover and a narrow Usage window, tab through provider rows and expand a row by keyboard. Check that the focus outline stays inside the scroll area and the active row remains identifiable while focus moves to its action. Read the entire balance, cap, currency, expiry and reset text without hovering. Compare a long source or account label against the provider response. If Antigravity returns a provider-unavailable message, it appears once with Retry. Check that a different diagnostic still appears below the status.

## New Usage view (spec `provider-proxy`, 2026-12-30)

Not walked. Use fictional account names in evidence, or turn on **Hide account names** first.

1. Select **Pin to menu bar** in an open row. The item shows the mark and the weekly limit of that account. Reload the app: the pin
   stays. Sign out of the pinned account: the item returns to the default number, and **Usage options** offers **Unpin**.
2. Turn on **Hide account names**. Rows, details, reset windows and the menu bar item show `Claude Code 1` and so on. No login stays
   visible. Search for a login in **Search accounts**, then clear the search.
3. Turn on **Sort by next reset**. The account that resets first is at the top of its group. The pinned account stays first.
4. Change between **Weekly** and **5 hours**. An account without that window says `No weekly window` or `No 5-hour window`. When a
   different limit is lower, the row names it, for example `Fable 5 at 12%`.
5. Open the reset windows. Move to the next and previous period, then select **Today** or **Now**. Click a name: its row opens.
6. In the Usage window, press ⌘F and ⌘R (Ctrl+F and Ctrl+R off Apple platforms). Repeat with the focus in another window: the
   shortcuts do nothing in Usage.
7. Make a reading fail after a success. The row keeps its numbers and says `Last reading failed`. Never show `0%` or an empty bar for a
   limit without a percentage. It says `Unknown`.
8. Change the profile. The period, pin, hidden names and sort belong to that profile.
9. Repeat steps 1 to 6 in `pt-BR`, with a 360 px wide window and with the keyboard only.

With a provider proxy:

1. The menu bar item shows the count of available accounts, for example `6/11`. The hover card shows the count of each provider. A
   provider without an available account adds the warning mark.
2. Groups show `2 of 3 available`, or `None available · first returns in 41m`. An account at its limit reads `Back in 41m`. Other rows
   read `Sign in again in the proxy` or `Off in the proxy`.
3. A second login on its direct sign-in has its own group with **Direct sign-in**.
4. Stop the proxy. The panel shows **The proxy does not answer**, the time of the numbers and **Check again**.
5. Connect without a management key. The panel shows **Accounts are not visible** and **Add management key**. The button is absent on a
   paired device.
6. **Open proxy** opens the page of the proxy. **Usage options** offers **Provider proxy settings** in place of **Usage settings**.
7. Open the row of an account at its limit and click **Test now**. The row says that the test passed or failed. The button is absent on
   an available account, on a paired device and while the proxy does not answer. Without a management key, the row asks for one.

`RT-provider-proxy` owns the connection, the quota wait and the walk with a real server.
