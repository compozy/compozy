# Runtime Operations: Providers And Models

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Model Options And Reasoning

Reasoning levels are model-specific. Inspect the live catalog instead of assuming levels from a model name: Codex uses native `model/list` metadata (including `ultra` only when advertised), and Cursor uses exact CLI model variants for effort, thinking, and Fast. Provider-default reasoning remains distinct from explicitly disabling reasoning. For Cursor models without a declared default, a bare transport in any mode keeps unspecified effort. When every transport requires an effort, discovery prefers normal, non-Thinking bindings, then non-Thinking Fast, normal Thinking, and Fast Thinking bindings, and publishes the lowest supported effort from the first available mode in canonical order (`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, `ultra`). Web and runtime share that catalog default. Fast and Thinking are never enabled automatically; explicit unsupported efforts and unavailable combinations remain errors.

The model payload's `reasoning_known` distinguishes confirmed options from support-only enrichment.
`reasoning_apply=none` prevents live effort negotiation; `acp_option` permits model-specific ACP
updates. Neither source presence nor a reasoning-support flag alone confirms adjustable effort.

Local Codex and Claude adapters that advertise HTTP can use the daemon's authenticated loopback endpoint.
Check the hosted bind and tool list before you diagnose a missing helper process.
The daemon checks permissions on every call and refreshes the adapter's catalog on the next turn after a change.
Remote sessions, custom wrappers and providers with HTTP proxies keep their configured transport.
A positive `tool_list_threshold` requires the helper for deferred tools.
Compare `hosted_sessions_http` and `hosted_sessions_stdio` in the latest doctor sample.
After `hosted_mcp.transport_fallback`, the daemon uses the helper for that command until restart.
A configuration change applies to the next start. Active endpoints keep their transport.
Never record the bearer token or launch nonce.

On Windows, hosted Claude tools use the authenticated HTTP loopback bridge by default.
An explicit `session_mcp_transport = "stdio"` keeps the stdio transport.
For a direct Node adapter command, check the package entry point and the hosted bind result.
If `set_config_option` times out, check adapter responsiveness before you change a model that the provider lists.

For Claude, compare the exact catalog model ID with the installed ACP adapter's selected model and
returned `thought_level` options. Discovery selects each model in a disposable session; it does not
copy the initial model's effort profile across the catalog. Exact versions remain distinct, including
saved selections and favorites. Refresh only the affected source after an adapter or catalog upgrade.
Missing effort metadata is unconfirmed capability, not proof that the provider manages effort.
Confirm a requested effort through effective runtime and ACP current-value readback after a prompt;
selected intent alone is not evidence that the provider applied it.

For OpenCode, discovery follows the installed major and runs that major's catalog method; the
mechanics live in `references/native-tools-providers.md#provider-model-catalog`. The inherited command is
`opencode acp` and prefers the installed CLI; the `npx -y opencode-ai@latest acp` runner applies
only when no native executable exists, and a selected installation's failure never falls back to
another one. A derivable explicit command (`opencode acp`, optionally with `VAR=value` prefixes)
keeps its selector and still gets automatic version dispatch; configure
`models.discovery.command`/`endpoint` only for opaque wrappers, and such an override bypasses the
`--version` probe and runs that command unchanged, so a needlessly pinned v1 command cannot serve a
v2 installation. Opaque wrappers cannot prove installation equivalence, so actual ACP negotiation
stays authoritative. Refresh re-detects the version without replacing an active session; a fresh
bind or restart re-resolves the current configuration. Treat
`model_unavailable`/`reasoning_effort_unsupported` as terminal input diagnostics: the provider
rejected the selection before inference, and no silent substitution occurred. Executable presence
alone is not authenticated status: `compozy provider auth status opencode` reports the declared
native-CLI classification and login guidance, and the ACP session is the authentication authority.

## Model Metadata And Pricing

Provider model metadata is global config. Use Provider Settings HTTP/UDS or `config.toml` for the
five pricing fields and `models.reasoning.apply`; use atomic model curation for flags and default
effort or speed. A model's `default_speed` applies when the agent omits `speed`; an authored agent
value wins. `acp_option` applies an advertised ACP effort, while `none` exposes no selectable strategy.
Inspect the redacted effective state with `compozy config show` after a live apply or restart.
`compozy__provider_models_status` is read-only. `compozy__provider_models_refresh` accepts optional
provider/source filters, `force`, and `request_id`; it retains successful sources on partial failure
and redacts credential material from errors. CLI fallbacks are `compozy provider models status` and
`compozy provider models refresh`. Failed sources include optional `failure_reason`:
`auth_required` (sign in to the provider), `timeout` (retry discovery), or `refresh_failed`.
Use that classification for guidance; `last_error` is redacted diagnostic detail. One
provider's failed discovery does not invalidate other providers or cached/curated rows.

The Web Runtime selector's All models view browses curated rows plus any pinned recent or favorite,
curated or not. A provider chip or search exposes the full catalog without changing curation,
including when all curated entries are deprecated.
Authentication and runtime model validation still apply; OpenCode v1 and v2 share this behavior.

Provider discovery, automatic refresh, stale fallback, logical IDs, private aliases, and curated views
are defined once in
`references/native-tools-providers.md#provider-model-catalog`.

## Managed ACP Adapters

CompozyOS installs the npm ACP adapter of a built-in `npx` provider in
`$COMPOZY_HOME/tools/acp/<package>/<version>` and starts it directly with Node. This covers Claude,
Codex, Qwen Code, and the providers with the Pi harness. A custom command, a pinned version, an extra
argument, or a preceding npm or Node setting stays on the configured command.
A local setup wrapper can request a managed adapter with `<wrapper> --compozy-acp <exact built-in npx command>`.
The wrapper must remove the marker and execute the remaining arguments.
On Unix, the launcher applies npm settings after setup and replaces itself with Node.
Other systems and unavailable adapters keep the original `npx` command.
Do not add the marker to a wrapper that lacks this behavior.

- Read the state with `compozy provider adapter status <provider> [-o json]` or
  `GET /api/providers/{provider_id}` (`adapter`, absent without a managed adapter). States:
  `not_installed`, `current`, `update_available`, `installing`, `failed`, `blocked`.
- Change it with `compozy provider adapter check|update|rollback <provider>` or
  `POST /api/providers/{provider_id}/adapter/{check|update|rollback}`. A busy adapter, a missing
  previous version, or an unmanaged provider returns `409`. A failed registry check returns `502`.
- `update` returns while the install runs. Poll the status until the state is not `installing`.
- Only new sessions use a changed version. A running session keeps its version and its files.
- After `rollback`, `held` is `true`. Automatic updates wait for a newer release or for `update`.
- `last_error` has the last problem. A failed first install falls back to `npx`, so a session can start
  while the state is `failed`. Do not delete `$COMPOZY_HOME/tools/acp` to repair a state.

## Provider Usage (experimental)

The daemon collects subscription limits, reset times, credits, balances, and spending caps per
operator profile and keeps them in memory only. Every surface reads one envelope:
`compozy provider usage list [provider] [-o json]` (cache only, never contacts providers),
`compozy provider usage refresh [provider] [--wait 0s–30s, default 15s] [--max-age <dur>]`,
`GET /api/provider-usage`, `GET /api/provider-usage/providers/{provider_id}`,
`POST /api/provider-usage/refresh`, and SSE or WebSocket `GET /api/provider-usage/stream` (`ready`,
`provider_usage_changed`, each with `revision` and `boot_id`; re-read the envelope on every event; a
new `boot_id` means revisions restarted). The envelope's read-only `keychain_supported` is `true` only
when the daemon runs on macOS; a provider-filtered read or `refresh <provider>` returns only that row
with `tray: null`. `used_percent` is the used percentage on each surface of this list. Only the web shows the
remaining quota, so a web value of `12%` is `88` here. The unfiltered CLI table has one row per known provider. With a provider proxy, `list --accounts` has one row
per account of the proxy, and `--show-accounts` adds full names for the local operator. Both verbs
exit `0` even when rows fail and `1` for request errors (`invalid_request`, `provider_not_found`,
`provider_usage_disabled`, profile errors). A successful collection in the last 30 seconds is never
repeated; `--max-age` only raises that floor. Profiles that resolve the same account share one
collection: concurrent refreshes join one request and every profile publishes its result. A
provider `429` cools that account down for at least 5 minutes, even with `Retry-After: 0`;
consecutive `429`s back off 5, 10, 20, 40, then 60 minutes (a longer `Retry-After` wins, capped at
one hour), and a success resets the streak. `next_refresh_at` and `error.retry_after` carry the
effective cooldown end. During a cooldown, background refreshes send no request; one explicit
refresh per account may retry until the next success.

Collectors exist for `codex`, `claude`, `openrouter`, `vercel-ai-gateway`, `zai`, `moonshot`,
`kimi-cli`, `cursor`, `gemini`, `opencode`, and `agy`. A custom provider whose own ID has no collector collects through
its `runtime_provider`'s collector with its own launch environment (for example its own
`CLAUDE_CONFIG_DIR`) and bound secrets; every other provider reports `unsupported` (`no_collector`).
A native-CLI alias must set its account variable to a non-empty value in its own `command` (a leading
`NAME=value` or inside an `env` prefix): `CLAUDE_CONFIG_DIR` (or `CLAUDE_SECURESTORAGE_CONFIG_DIR`
when present), `CODEX_HOME`, `KIMI_CODE_HOME`, `XDG_DATA_HOME` for OpenCode, `HOME` for Gemini,
and for Cursor `XDG_CONFIG_HOME`
whenever its effective value is non-empty (including an inherited one), otherwise `HOME`. Otherwise
its row is `signed_out` (`auth_missing`, "Set `<KEY>` in this provider's command so CompozyOS reads
its own sign-in") and no credential is read; inherited daemon values never count. Alias rows carry
`collector_id` (the collector family) when it differs from `provider_id`. Collectors use only the
credentials the profile's route resolves. The Codex and OpenCode CLIs may renew their own logins.
Codex runs only with its file credential store. `keyring`/`auto` report
`unsupported` (`auth_store_unsupported`) and CompozyOS never changes that setting.

The OpenCode collector uses the native `opencode acp` command from the configured provider.
OpenCode 2.4.2 supports the local limits endpoint in standalone mode. It reports rolling, weekly,
and monthly OpenCode Go limits. Sign in to OpenCode with the same `XDG_DATA_HOME` as the alias.
An alias that sets `OPENCODE_DB` must assign its own absolute database path.
The collector skips databases with active automations or pending automation prompts.
An OpenCode Console account without a Go subscription reports `unsupported` (`no_plan`).

Refresh intent is `background` (scheduler, Usage panel open, agents, remote devices, app tokens) or
`explicit` (local desktop Refresh/Allow and the local CLI). Keychain reads require
`provider_usage.providers.<id>.keychain_access = true`, valid only for `claude` and `agy`. Background refreshes reuse a valid cached
Claude token, then silently reread the exact routed Keychain item after expiry, account changes, or
daemon restart. Before a background secret read, a noninteractive metadata check requires an unlocked
keychain, `/usr/bin/security` in the decrypt ACL, its `apple-tool:` partition, and no confirmation
flags. Unsafe or unreadable metadata returns `needs_consent` / `keychain_denied` without running the
secret reader. Both background and explicit reads use `/usr/bin/security`; osascript only checks
metadata with UI disabled. Explicit local refreshes may request OS authorization.
A concurrent item change can race the check: background reads have a 1.5-second deadline and kill
the process group on timeout, canceling a waiting client. A prompt could briefly appear in that
window; this is not an absolute macOS no-dialog guarantee. `keychain_read_timeout` is an additive
`needs_consent` diagnostic with an explicit Refresh action.
CompozyOS never redeems Claude Code refresh tokens or writes its credentials.
The `agy` collector reads the Antigravity CLI's go-keyring login (`gemini`/`antigravity`) after operator consent.
It uses Keychain on macOS, Secret Service over D-Bus on Linux, and Credential Manager on Windows.
On Linux, unlock the keyring on the daemon host before collecting usage. An unavailable store reports `provider_unavailable`.
The collector posts to Google's `retrieveUserQuotaSummary` and labels each percent-only window with its model group.
A `5h` bucket uses the `Session` label. An expired token reports `auth_expired` until the CLI renews it.
A missing CLI, an unsupported host, or an `agy` alias reports `unsupported` before any credential store read.
Foreign-origin app tokens may read but not refresh (`app_token_route_forbidden`). An agent without
a `profile` reads its own session profile; naming another fails with `profile_session_conflict`.

Per-row recovery: `signed_out` → the operator signs in with the provider's own CLI (on macOS this
includes a Claude login missing from the Keychain, `auth_missing`); `needs_consent`
`keychain_consent_required`/`keychain_denied` (OS denial or an unsafe background preflight) → the operator clicks
**Allow**/**Try again** or runs
`compozy config set provider_usage.providers.<claude|agy>.keychain_access true` then
`compozy provider usage refresh <claude|agy>` on the daemon host. Agents cannot grant consent: native
config tools refuse every `provider_usage.providers.<id>.keychain_access`. `keychain_token_expired` or
`keychain_read_timeout` → an explicit
local refresh; `rate_limited`/`error`/`stale` → retry later; `disabled` → re-enable under
`provider_usage.providers.<id>.enabled`. After a daemon restart rows are `refreshing` until their first
collection. With consent and readable credentials, Claude recovers automatically; if OS authorization
is required, refresh explicitly on the host. An expired native credential requires `claude /login`;
an expired agy login recovers after any `agy` run renews it (or `compozy provider auth login agy`).

## Provider Proxy (experimental)

The operator can connect one CLIProxyAPI server that holds several accounts for each provider. The accounts
of one provider are its pool. Only the built-in `claude`, `codex` and `agy` can use the proxy. Second-account
providers and `bound_secret` providers stay direct. `agy` with a custom command stays on that command.
`claude` and `codex` use the proxy also with a custom command. The provider ID, model and agent of a session
do not change.

Read the state with `compozy provider proxy status -o json`, `GET /api/provider-proxy` or
`compozy__provider_proxy_status`. Only the local operator can use the other verbs: `connect`, `check`,
`recheck <account_id>`, `on`, `off` and `disconnect --yes`. Never ask for a proxy key in chat. For a script,
the operator stores the keys in the Vault and uses `--keys-from-vault`.

Claude Code, Codex and Antigravity get a loopback address and a temporary token of a local bridge. The real
client key is not in the files, arguments or environment of an agent process. Do not search for it, and do
not copy the token: it stops with the process. The bridge asks the proxy for uncompressed answers. It decodes
gzip, and it refuses each other compression with HTTP `502`.

| Field          | Values                                                                                                           |
| -------------- | ---------------------------------------------------------------------------------------------------------------- |
| `state`        | `off`, `checking`, `connected`, `unreachable`, `client_key_refused`, `management_key_refused`, `update_required` |
| `route`        | The configuration: `automatic` or `direct`                                                                       |
| `active_route` | What a new session uses: `proxy`, `direct` or `custom_command`                                                   |
| `pool.state`   | `open`, `waiting` (no account available, one returns later), `no_account` (none is signed in), `unknown`         |
| `recheck`      | `enabled`, `available`, and `reason` when it is not available                                                    |

Rules for diagnosis:

- `unreachable` or `client_key_refused`: new sessions of the routed providers fail. CompozyOS does not change
  to the direct sign-in. The operator starts the server, corrects the key, or runs `compozy provider proxy off`.
- `management_key_refused`: sessions continue through the proxy, but pools and accounts are not visible.
  CompozyOS sends no more requests with that key after one refusal. The server blocks an address for 30 minutes
  after five wrong keys. Do not run `check` in a loop. The operator corrects the key first.
- `provider_proxy_management_key_missing`: an account test needs the management key, and none is saved. Sessions
  still use the proxy. The operator adds the key.
- `provider_proxy_no_account`: the operator signs in again in CLIProxyAPI. CompozyOS cannot do it. For `agy`, it also
  means that the server lists no Antigravity model. A connection then saves `direct`, and a request for `automatic` is
  refused. If the models disappear later, new `agy` sessions fail and do not use the direct sign-in.
- `provider_proxy_agent_unsupported`: run `compozy provider adapter update <provider>`.
- A route change applies to the next turn. The current turn finishes on its route. The session payload
  reports `runtime.provider_route` as `proxy` or `direct`.
- CompozyOS tests a waiting account only after its usage shows a known limit with free quota. A failed test
  pauses the automatic tests of that account for 30 minutes and does not change the management key. A manual `recheck` can use a small
  quantity of model quota, so only the operator starts it.

A session that waits for quota is not failed. See
`references/runtime-operations-supervision.md#waiting-for-quota`.

## Antigravity And Copilot

For the `agy` built-in, the runtime is the official Antigravity CLI launched as `agy acp`, and
authentication is protocol-owned: sign in explicitly with
`compozy provider auth login agy`, verify with `compozy provider list` (or `compozy provider auth status agy --remote`),
and retry the failed session without a daemon restart. For `needs_login`, run the explicit login.
For `missing_cli`, check `login.recommended_action`. If it is `install_cli`, install Antigravity CLI and verify `agy acp --help`.
For `inspect`, check the setting in the diagnostic. Keep intentional command overrides.
The built-in provider needs no standalone `agy_acp_server` archive or secret. For headless/SSH
setup Google's `agy acp --login` performs terminal sign-in; it is never a background probe. A
successful daemon probe clears a cached startup failure; failed or canceled probes change nothing.
If login names `agy_acp_server.par` or `agy_acp_server.exe`, check the local command override.
Identify the obsolete setting before you recommend its removal. Keep intentional overrides and their account selection.
Agy models come only from live `provider_live:agy` discovery: select an exact currently advertised
logical ID, use `view=all` before concluding a new model is absent, and treat a missing-login
diagnostic as a prompt to run the explicit operator sign-in, not a secret-binding or shell
workaround. Availability depends on the account, CLI version, and client identity. In Settings the
provider shows `Sign-in unverified` until a live probe succeeds (the daemon keeps each native_cli
provider's last live verdict from explicit probes, session pre-start checks and the startup check,
invalidated by a provider config change or daemon restart; a successful Usage collection drops a
stale `needs_login` and re-checks once, and Settings, `provider list`, and `auth_status.last_probe_at`
report it), and the runtime picker plus session attribution carry the exact selected model ID.
Effort is the model's own `thought_level` option, not an ID suffix: on the verified 1.5.9 CLI,
Argon advertises `low`/`medium`/`high` while Hydrogen adds `xhigh` after selection; `max` is
unsupported and fails as `reasoning_effort_unsupported` without a lower-effort prompt. A session
upgraded from the standalone server can also carry a preserved, provenance-ambiguous mode; the
runtime-selection rules in `references/runtime-operations-session-cli.md` govern its repair and confirmation, and the mode is never silently
dropped. Native narrow policies are refused: the CLI performs its own tool writes without asking the
host even in `plan` (a live `approve-reads` session acknowledged `plan` and still created a file), so
a native `agy acp` start under `deny-all`, `approve-reads`, `approve-edits`, or `auto` fails before
any prompt. Use `approve-all` for that route, keep the narrow policy on a route you author whose tool
calls return through the gateway, and never tell an agent to raise its own policy to get around the
refusal. The default transport stays stdio; an authored HTTP MCP configuration must satisfy Google's
`--process-per-session` prerequisite.

For the `copilot` built-in (GitHub Copilot CLI, ACP in public preview upstream), sign in with
`compozy provider auth login copilot`, which runs `copilot login` (browser or device code; token in
the system keychain). `needs_login` means run that login; `missing_cli` means install
`@github/copilot` (`npm install -g @github/copilot` or `brew install copilot-cli`). Never ask for or
export a GitHub token: CompozyOS filters token-shaped daemon variables. Models and effort come only
from live `provider_live:copilot` discovery and depend on the account's plan; a plan with one model
(Copilot Free) advertises no model option, so refresh reports it missing, Copilot picks Auto, and an
explicit model or effort fails before the first prompt. CompozyOS native tools reach Copilot through
the `session_mcp_transport = "http"` loopback bridge; if a Copilot session lacks `compozy__*` tools,
check that the provider override did not set `session_mcp_transport = "stdio"`. Copilot has no
read-only mode (triage is unsupported), no steering (a busy-mode message interrupts the turn;
use `--queue` to wait), and no provider-usage collector.

## Provider Overlays

Provider overlays inherit live-discovery adapters through `runtime_provider` while retaining their own
`provider_live:<id>` source, execution command, credentials, and catalog scope. Refresh and list the
overlay's models before curating them; a built-in provider's live result does not authorize another
account's model. Claude logical IDs resolve to aliases advertised by the selected overlay.
