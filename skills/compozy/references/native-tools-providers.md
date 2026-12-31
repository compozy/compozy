# Native Tools: Providers And Vault

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Provider And Vault Tools

Provider model tools: `compozy__provider_models_list`, `compozy__provider_models_curate`, `compozy__provider_models_refresh`, `compozy__provider_models_status`.

Provider adapter tools (toolset `compozy__provider_adapters`): `compozy__provider_adapter_status`
(`provider_id`) reads the installed, previous, and available version of the ACP adapter that CompozyOS
manages. It never contacts npm. `compozy__provider_adapter_manage` (`provider_id`, `action`) runs
`check`, `update`, or `rollback`. `update` returns with the state `installing`. Read the status again
for the result. `tool_conflict` means that another operation runs, that no previous version exists, or
that the provider has no managed adapter. CLI fallback:
`compozy provider adapter status|check|update|rollback <provider>`. See
`references/runtime-operations-providers.md#managed-acp-adapters`.

Provider usage tools (experimental, toolset `compozy__provider_usage`): `compozy__provider_usage_list`
(optional `provider_id`) is read-only and returns the cached envelope for the session's own profile
without contacting providers. `compozy__provider_usage_refresh` (optional `provider_ids`,
`max_age_seconds`) is mutating, always runs with background intent, waits up to 15 seconds, and
returns the same envelope. Agent refreshes honor provider rate-limit cooldowns. With existing operator consent,
they may reread the exact routed macOS Keychain item through `security` after a noninteractive
ACL/partition/unlocked-state check. Unsafe metadata prevents the secret read. A concurrent item
change can still briefly prompt; a 1.5-second deadline kills the reader and reports
`keychain_read_timeout` / `needs_consent`. Agents cannot grant missing consent or
OS authorization, and
`compozy__config_set` refuses `provider_usage.providers.<claude|agy>.keychain_access`: report it to the
operator. CLI fallbacks are `compozy provider usage list|refresh`; statuses and recovery are
in `references/runtime-operations-providers.md#provider-usage-experimental`.

A row of a provider that uses the provider proxy adds `pool` (`state`, `accounts_total`,
`accounts_available`, `reopens_at`) and `accounts`. Each account has `id`, `plan`, `state`
(`available`, `waiting`, `off`, `needs_sign_in`), `available_at` and `windows`. The only window of the row
has the ID `pool`, and its `used_percent` is the share of accounts that are not available. Agents always
get hidden names for these accounts. These native tools also hide the e-mail address of a direct sign-in. The
CLI, HTTP and UDS output shows that address, so do not copy it. Do not ask the operator for the full names.

Provider proxy tool (experimental, same toolset): `compozy__provider_proxy_status` takes no input and is
read-only. It returns the state, the routes, the pools and the recheck state of the CLIProxyAPI connection,
without the address. Agents cannot connect, change or disconnect the proxy, or test an account. Those
actions fail with `provider_proxy_operator_only`. Report the state and the `error.action` to the operator.
CLI fallback: `compozy provider proxy status`. States, routes and recovery are in
`references/runtime-operations-providers.md#provider-proxy-experimental`.

With operator consent, Antigravity can also read the daemon user's unlocked Linux Secret Service keyring
or Windows Credential Manager during a background refresh.

Vault catalog tool: `compozy__vault_list`. It returns global reference names and redacted metadata,
optionally filtered by prefix. It never returns secret values.

Use [Computers](computers.md) to inspect routes and device access.

## Provider Model Catalog

`compozy__provider_models_list` accepts `view=curated|all` and defaults to curated; the CLI equivalents are `compozy provider models list` and `compozy provider models list --all`. `compozy__provider_models_curate` is mutating, requires `providers.models.write`, and accepts required `provider_id`/`model_id` plus optional `hidden`, `featured`, `deprecated`, `default_effort`, and `default_speed`. Speed accepts `normal` or `fast`; explicit model configurations that omit Fast reject it with `speed_rejected`. Its CLI fallback is `compozy provider models set`. Treat `model_not_found`, `reasoning_effort_unsupported`, and `speed_rejected` as terminal input diagnostics; when the descriptor reports the settings backend unavailable, do not retry blindly.
For providers with an explicit curated set, the default view contains visible explicit or featured rows; live-only rows appear there only through the no-explicit-set fallback.
Claude, Codex and Agy catalog discovery starts a short-lived ACP inspection and stores its live
model and configuration options under `provider_live:<id>`. Cursor runs `cursor-agent models`, groups
transport aliases into logical models, and keeps valid Reasoning, Fast, and Thinking combinations plus
private launch bindings. OpenCode discovery detects the installed major with `--version`, then uses
`models --verbose` (v1) or starts a disposable `opencode serve --stdio --port 0` server on the same
resolved installation (v2, requiring no pre-started background service). V2 waits for loopback
`/api/plugin` readiness (`404` falls through for older v2) and reads `/api/model` once with ephemeral
Basic Auth; it publishes clean native display names, token limits, tool support, status, and
per-model effort levels (stripping OpenCode's `"default"` sentinel), while lower-priority
`models.dev` rows only fill fields the live row leaves unknown. Discovery diagnostics are redacted
and distinguish server startup/handshake (`model catalog: OpenCode v2 server ...`), plugin readiness
(`model catalog: OpenCode v2 plugin readiness check failed`), model fetch (`model catalog: OpenCode
v2 model request failed`), timeout/cancellation, and payload validation errors. Session launch
keeps using ACP: the inherited launch prefers an installed `opencode acp` and uses the
`npx -y opencode-ai@latest acp` runner only when no native executable exists. Explicit
`models.discovery.command` or `models.discovery.endpoint` overrides run unchanged without version
detection or v2 server discovery.
An explicit provider `command` keeps its installation selector and never gains an npm fallback;
refresh re-detects the version without replacing an active session.
Live sources refresh periodically and after their five-minute TTL; failed refreshes keep the last
successful rows as stale data. Built-in curated Claude IDs and all Cursor IDs without a live transport binding less than ten
minutes old remain
listed but report `available=false`, `availability_state=unknown`, and a `last_error` beginning
`live catalog unavailable:`; do not select those rows for a session. Live discovery defaults to
60 seconds independently of models.dev; `providers.<id>.models.discovery.timeout` overrides it.
An explicit curated set may keep a new live model
out of the default view, so use `view=all` before concluding it is absent. Refresh through `compozy__provider_models_refresh` or
`compozy provider models refresh <provider>`.
Changing `providers.<id>.models.discovery.*` refreshes that provider source; model metadata-only
writes do not invoke the provider.
Model-list and curation results may include a `cost` object with independent `input_per_million`, `output_per_million`, `cache_read_per_million`, `cache_write_per_million`, and `reasoning_per_million` fields. A missing field means that bucket is unpriced; never infer it from another field.

## Provider Authentication

Provider authentication is a management surface. Write `providers.<id>.auth_login_command` only through `config.toml`, `compozy config set`, or `compozy__config_set`; it is write-only and redacted from config show, list, get, diff, and set reads. Provider status, doctor, API/UDS, Settings, and Web expose for it only `{configured, source, executable, presence, recommended_action}`, where `executable` is the basename. `compozy provider auth login <provider>` executes the configured login command internally and never returns the raw command.

Providers with `auth_acp_method` and no native login command (the `agy` built-in uses `oauth-personal`) log in through the exact advertised protocol method instead: login verifies readiness with a promptless session, remote probes never send `authenticate`, and read surfaces report `source: auth_acp_method` with basename and presence only. Never accept a key, token, or secret for these providers; a missing `agy` CLI executable is `install_cli`, not a credential prompt, and a standalone-server login is `needs_login`, never reused by copying credentials.
