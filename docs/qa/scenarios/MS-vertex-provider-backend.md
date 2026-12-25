---
id: MS-vertex-provider-backend
area: MS
title: Configure and verify Google Vertex AI backend on Claude Code and Gemini CLI providers
persona: Dora
journey: J-22
expected: Native Claude Code and Gemini CLI providers (built-in overrides and named overlays) route cleanly through Google Vertex AI via `[providers.<id>.vertex]` with ADC or Gemini Express Mode API key, skip `claude auth status` and `claude.ai` usage polling, project isolated Vertex env vars without conflicting direct API keys, report actionable `needs_login` or `missing_credential` diagnostics with zero secret leakage, enrich/discover Vertex models with exact `@YYYYMMDD`/`@default` IDs preserved, and round-trip cleanly through CLI, native config tools, and Settings → Providers.
entry_points: config.toml [providers.<id>.vertex]; compozy config set providers.<id>.vertex.*; compozy__config_set; compozy provider list|inspect|auth status|models list|models refresh; HTTP/UDS settings & provider routes; web Settings → Providers Vertex AI section
qa_status: blocked-verify
bug_ids: BUG-20261213-gemini-vertex-model-start
fix_status: fixed
retest_status: pass
fix_commits: 20478f564
evidence: reports/2026-12-13-vertex-adc.md
last_report: reports/2026-12-13-vertex-adc.md
overlaps: MS-provider-detail-modal; MS-web-settings-providers-redesign; MS-live-model-release-refresh
---

Verification charter for issue #2271 (Google Vertex AI backend support on native ACP `claude` and
`gemini` providers). Run every leg in an isolated `COMPOZY_HOME` with disposable credentials only.

The [live ADC run](../reports/2026-12-13-vertex-adc.md) confirmed both native providers with an
explicit ADC file reference. The broader scenario still needs a separate Express Mode key and the
remaining operator checks.

## Claude Code on Vertex AI (ADC + overlay coexisting with `claude`)

1. In an isolated lab home with an ambient `ANTHROPIC_API_KEY` set in the daemon environment and no
   `claude.ai` OAuth login, keep the built-in `claude` provider intact and add a named overlay
   `[providers.claude-vertex]` with `runtime_provider = "claude"`,
   `command = "npx -y @agentclientprotocol/claude-agent-acp@latest"`, and
   `[providers.claude-vertex.vertex]` (`project = "demo-project"`, `location = "us-east5"`,
   `auth = "adc"`). Provide a disposable `application_default_credentials.json` under
   `CLOUDSDK_CONFIG` (or bind `vertex.credentials_file_ref`).
2. Run `compozy provider auth status claude --remote -o json` and
   `compozy provider auth status claude-vertex --remote -o json`. Confirm `claude` still runs
   `claude auth status` and reports signed out / `needs_login`, while `claude-vertex` skips
   `claude auth status` and `claude auth login` and reports `authenticated` without a `claude.ai`
   login.
3. Inspect the launch environment projected for `claude-vertex` (using a command fixture or runtime
   trace). Confirm `CLAUDE_CODE_USE_VERTEX=1`, `ANTHROPIC_VERTEX_PROJECT_ID=demo-project`, and
   `CLOUD_ML_REGION=us-east5` are present, and `ANTHROPIC_API_KEY` is unset.
4. Confirm that the Claude executable receives `ENABLE_PROMPT_CACHING_1H=1` with default cache settings. Repeat with an explicit five-minute override and verify that the operator setting wins.
5. Query provider usage (`compozy provider usage list -o json` / `/api/provider-usage`). Confirm
   `claude-vertex` skips `claude.ai` subscription polling and reports `no_collector`
   (`Usage collection is not supported for Vertex AI routes`) while standard `claude` retains its
   own collector route.
6. Refresh and list models for `claude-vertex` (`compozy provider models refresh claude-vertex` and
   `compozy provider models list claude-vertex --all -o json`). Confirm `models.dev` enrichment
   maps from `google-vertex-anthropic`, exact Vertex Anthropic model IDs (such as `@YYYYMMDD` or
   `@default` suffixes) remain verbatim, and live rows do not leak into or borrow from the built-in
   `claude` provider catalog.

## Gemini CLI on Vertex AI (ADC and Express Mode API key)

1. Configure `[providers.gemini-vertex]` (`runtime_provider = "gemini"`, `command = "gemini --acp"`,
   `vertex.project = "demo-project"`, `vertex.location = "global"`, `vertex.auth = "adc"`) with
   ambient `GOOGLE_API_KEY` and `GEMINI_API_KEY` in the daemon environment and a disposable gcloud
   ADC file (or `vertex.credentials_file_ref`). Confirm readiness reports `authenticated`, launch
   environment sets `GOOGLE_GENAI_USE_VERTEXAI=true`, `GOOGLE_CLOUD_PROJECT=demo-project`, and
   `GOOGLE_CLOUD_LOCATION=global`, and neither API key has a value. Put a disposable direct API key in the workspace dotenv and confirm Gemini still uses ADC.
2. Configure `[providers.gemini-express]` (`runtime_provider = "gemini"`,
   `command = "gemini --acp"`, `vertex.auth = "api_key"`,
   `vertex.api_key_ref = "vault:providers/gemini-express/vertex-api-key"`) with `project` and
   `location` omitted and an ambient `GOOGLE_APPLICATION_CREDENTIALS` and `GEMINI_API_KEY` in the
   daemon environment. Seed a disposable key in Vault. Confirm readiness reports `authenticated`,
   launch environment sets `GOOGLE_GENAI_USE_VERTEXAI=true`, injects the Vault value into
   `GOOGLE_API_KEY`, and clears `GOOGLE_APPLICATION_CREDENTIALS`, `GEMINI_API_KEY`,
   `GOOGLE_CLOUD_PROJECT`, and `GOOGLE_CLOUD_LOCATION`. Repeat with an `env:VERTEX_API_KEY` ref.
3. Verify catalog behavior for both Gemini Vertex routes: `models.dev` maps `google-vertex`,
   Express Mode live discovery authenticates with `vertex.api_key_ref`, and ADC live discovery uses
   Vertex routing without falling back to `GEMINI_API_KEY`.
4. Verify config validation rejects invalid combinations with clear path-scoped errors:
   - `auth = "api_key"` on `claude` or a `claude` overlay
   - `api_key_ref` combined with `auth = "adc"`
   - `credentials_file_ref` combined with `auth = "api_key"`
   - missing `project` or `location` under `auth = "adc"`
   - `[providers.<id>.vertex]` on a `pi_acp` provider or non-`claude`/`gemini` family (for example `codex`)

5. Start fresh Gemini ACP sessions for ADC and Express Mode using a clean Gemini home. Pin a specific advertised model and confirm the selected model in the completed turn. Send a short prompt with each disposable credential. Repeat with a pre-existing Gemini consumer login. Verify the Gemini CLI loader selects Vertex in both cases and the personal settings file is unchanged. Check that a conflicting system-enforced login prevents startup. Verify two profiles and workspaces receive distinct Gemini homes and disposable catalog homes are removed.
6. Stop a session using project A, change the same provider to project B, and resume or fork. Verify that B does not receive A's ACP session ID. Try a failed catalog refresh in B and verify that A's model availability is absent.
7. Give a non-default profile its own Vertex credential, with the global binding missing. Compare `provider inspect`, the remote status, discovery and startup in that profile. Confirm all four use the profile binding. Use a failed discovery to check that the bound value stays out of stored errors.

8. With `home_policy = "isolated"`, set a tool exclusion and folder trust in the managed provider home. Point the inherited `GEMINI_CLI_HOME` at a different home. Verify the Vertex session honors the managed restrictions and trust without copying the other home's login or MCP settings.
9. Change a control while keeping the confirmed Gemini model. Verify the process stays active without a model write. Select a different read-only model during a turn. Verify that turn finishes and the next prompt uses a replacement process with the new model and the previous conversation.

## ADC account selection and launch overrides

1. Provide different disposable ADC files in the default and team gcloud directories. Set `session_env.CLOUDSDK_CONFIG` to the team directory through an environment reference. Repeat with a leading `CLOUDSDK_CONFIG` command assignment. Verify that the team file wins in provider status, model discovery and session launch. Remove the team file and verify that none of those paths falls back to the default account. Check that a startup error mentioning the credential path is redacted.
2. Try a leading `GOOGLE_APPLICATION_CREDENTIALS` assignment on the provider, agent and fallback commands with an explicit Vertex file binding. Each must fail before launch and name only the conflicting variable.
3. Confirm that an installed Vertex provider with local ADC appears in subagent capabilities. In Automatic mode, put a provider with verified access after it. Confirm that the verified provider wins.
4. Remove the last additional credential in the Vertex editor. Save and reopen the provider. Confirm the Vertex binding is intact and the auxiliary slot is absent.
5. Put a disposable ADC file with a short name such as `x.json` only in the registered workspace. Bind its relative name through an environment reference. Refresh the workspace catalog and start a session. Confirm both use that workspace and mask the filename in diagnostics. Repeat in another workspace and confirm the first workspace's models and credentials are unavailable there.
6. Delegate from a worktree whose relative ADC file exists only in that checkout. Check the parent profile and workspace model list under both inherited and pinned runtime policies. Make one provider home inaccessible. Verify another provider remains available for delegation.

## Catalog recovery

With a direct Gemini provider in the daemon, activate Vertex only in a workspace. Check that the native model list and HTTP response report `discovery_scope: "daemon_provider"`. Align the daemon provider with the workspace and refresh before comparing availability.

1. Populate direct Gemini enrichment, stop the daemon and switch to Vertex. Restart with the enrichment service offline. Verify that direct rows are absent. Repeat with a previously cached Vertex route and verify that compatible rows remain available as stale data.
2. Simulate a failed profile lookup for Gemini. List, inspect and refresh a different provider. Confirm its models remain available and no Gemini rows from another profile appear.
3. Feed discovery a duplicated model ID, an empty page with a continuation token and an empty final page. Verify that each model appears once. Return invalid JSON on a later page and verify that partial results stay unpublished.
4. Refresh the same Vertex provider in three workspaces. Remove one registration and temporarily unmount a second workspace. Edit the provider in the third workspace and confirm the change persists. Only the accessible workspace should run workspace discovery. Remount the second workspace and confirm a new refresh uses its own credential and directory.

## Missing ADC / missing Vault key diagnostics and secret redaction

1. Point `claude-vertex` (with no `credentials_file_ref`) at an isolated environment containing no
   `GOOGLE_APPLICATION_CREDENTIALS` and no `application_default_credentials.json` under
   `CLOUDSDK_CONFIG`, `XDG_CONFIG_HOME/gcloud`, `~/.config/gcloud`, or `%APPDATA%\gcloud`. Run
   `compozy provider auth status claude-vertex --remote -o json` and `compozy provider list -o json`.
   Confirm state is `needs_login`, code is `provider_auth_required`, action is `login`, and the
   message instructs the operator to run `gcloud auth application-default login` or configure
   `vertex.credentials_file_ref`.
2. Set `vertex.credentials_file_ref = "env:MISSING_VERTEX_CREDS"` (and separately point the env var
   to a non-existent file path), then run `compozy provider auth status claude-vertex --remote -o json`.
   Confirm state is `missing_credential`, code is `provider_credential_unresolved`, and action is
   `bind_secret`.
3. Configure `gemini-express` with `vertex.api_key_ref = "vault:providers/gemini-express/vertex-api-key"`
   without storing the secret in Vault. Confirm readiness reports `missing_credential` /
   `bind_secret`, and model catalog refresh returns a redacted diagnostic for the missing binding. Verify configured curated rows remain available.
4. Seed a unique disposable sentinel string as the Vault value for `gemini-express` (and separately
   in `env:` for `credentials_file_ref`). Inspect `compozy config show`, `compozy config get providers.gemini-express.vertex -o json`,
   `compozy provider inspect gemini-express -o json`, `compozy provider auth status gemini-express --remote -o json`,
   `compozy provider models status gemini-express -o json`, HTTP/UDS provider settings responses, and
   `$COMPOZY_HOME/logs/compozy.log`. Confirm only reference strings and presence metadata appear and
   the disposable secret value is absent across every surface.

## Settings → Providers Vertex editor persistence and round-trip

1. Open Web **Settings → Providers**, click `claude` or create/open a `claude-vertex` /
   `gemini-express` provider, and switch to **Configure**.
2. Fill in the Vertex AI section (`enabled`, `project`, `location`, `auth`, and
   `credentials_file_ref` or `api_key_ref`) and click **Save provider** / **Create provider**.
3. Reload the browser and reopen the provider modal. Confirm the Overview summary reflects the
   Vertex AI backend and readiness state without requiring `claude.ai` sign-in, and **Configure**
   shows every saved Vertex field verbatim.
4. Compare with `compozy config get providers.<id>.vertex -o json` and update a field via
   `compozy config set providers.<id>.vertex.location global -o json` (and `compozy__config_set`).
   Reopen **Configure** in Web Settings and verify the updated value round-trips.
5. Toggle Vertex AI off (`vertex.enabled = false` in Settings or via
   `compozy config set providers.<id>.vertex.enabled false -o json`) and save. Confirm Vertex
   routing disables cleanly while saved `project`, `location`, and credential reference fields remain
   intact when re-enabled.

## Readiness and rollback

1. With a disposable configured key, check that Settings and the CLI distinguish unverified access from a successful live check. The local check must leave recovery callbacks untouched.
2. Configure a direct Gemini endpoint, then enable Express Mode. Confirm that the direct endpoint receives no requests. Repeat with a discovery-only command and verify only the approved session command runs. Verify that `vertex.express_discovery_endpoint` rejects HTTP before any request. Repeat with an approved HTTPS server and confirm cross-origin redirects remain blocked.
3. Back up the complete disposable home before upgrading. After the two migrations, confirm the previous release rejects the migrated home even with Vertex disabled. Restore the backup with its matching release using [Update and roll back](/docs/operations/upgrade-and-rollback). Restore compatible workspace overlays or remove the full Vertex tables. Verify startup and unrelated providers.
