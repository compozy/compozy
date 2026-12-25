# Tools And Skills: Marketplace

Read `references/tools-and-skills.md` first. It has the safety rules and the list of families.

## Marketplace Discovery

Source management is experimental: `compozy marketplace sources list|add|remove|refresh -o json`,
`GET/POST /api/marketplace/sources`, `PATCH/DELETE /api/marketplace/sources/{name}`, and
`POST /api/marketplace/sources/{name}/refresh` share the
same daemon-owned global configuration. Add accepts `{ref, name?}`; `?dry_run=true` inspects without
registering. PATCH takes `{enabled: boolean}`. Presets may be disabled but not removed; the CompozyOS
feed stays enabled. The read-only `compozy__marketplace_sources` tool takes `{}` and returns the
source list with state, counts, `stability: experimental`, and a `diagnostics` array.

On `marketplace_source_exists`, use `suggested_name`; on `marketplace_source_name_retained`, inspect
`retained_by` and choose another name or re-add the original ref. Reserved names cannot be reused.
`marketplace_not_a_marketplace` includes `checked` paths. Sources above 2 MiB return
`marketplace_document_too_large`; an unknown source returns `marketplace_source_not_found`.
Disabling/removing a source never removes its installed extensions. A failed refresh returns the
source's degraded state. CLI aggregate refresh fails only when all attempted sources fail.

Marketplace in the app is one extension catalog at `/marketplace`; its installed shelf opens
`/marketplace/installed`. Extension contents describe the included MCP servers, skills, tools, and
other resources. Do not reconstruct kind-specific app paths.

For structured catalog discovery, use `GET /api/marketplace` over HTTP or UDS. Read `items`, `total`,
`sources`, `revision`, `stale`, and optional `next_cursor`. Continue with the same query, profile, and
workspace. On `marketplace_cursor_stale` with `restart: true`, discard prior pages and restart.
Failed refreshes preserve cached entries; read source diagnostics before interpreting an empty list.
HTTP(S) and file catalog roots both use `v3/extensions.json` and `v3/marketplaces.json`.
Missing v3 is a source failure; there is no root-feed or v2 fallback.

Inspect `GET /api/marketplace/entries/{entry_id}?source=<source>` and optionally
`installed_name=<local-name>`. Identity is `(source_ref, entry_id)`, never the display name.
Use the returned `install_slug` with `compozy extension install`; use the installed extension's
local name for management, and follow `manage_path` rather than inventing a URL. The complete
installed inventory comes from `GET /api/extensions`, independent of catalog pagination.
`POST /api/extensions/update` with `{"all":true}` returns per-extension outcomes: a failed item does
not undo earlier successful updates. Inspect every status, even on HTTP 200.

Installing the same extension source in another workspace adds a scoped installation. Package
updates preserve existing installations, their inputs and profile enablement. Remove using the
selected workspace: `DELETE /api/extensions/{name}?workspace=<id>` detaches that installation and
keeps other installations; only the last removal retires the package. An active development link
in that workspace follows the development unlink lifecycle.

Native `compozy__marketplace_search` reads the canonical catalog with `query`, `limit`, and
`cursor`; obsolete `kind` input fails validation. CLI discovery uses `compozy marketplace search
[query] [--cursor <opaque>] -o json`, `compozy marketplace info <entry_id> [--source <name>]`,
and `compozy marketplace refresh`. Use the returned revision and continuation cursor when paging.
Installed-skill metadata stays local through `compozy skill info <name>`.

Entries carry the daemon's pre-install `trust` report. Read `decision`, `registry_tier`,
`allow_unverified`, and `warnings`; `checksum_verified` remains false until download verification.
Curated detail carries an HTTPS `artifact_url` and `digest_sha256`. The daemon installs that exact
archive and rejects digest mismatches regardless of unverified-install consent. GitHub, Git, and
local-folder installs have their own policy and consent gate.

Marketplace installs extension packages through the extension install API/CLI. Inspect the
entry's digest-pinned manifest inputs before installing. Secret input refs must belong to the
same extension instance; manual MCP credentials are not imported into extension inputs.
On `extension_inputs_required`, collect the missing fields described by `input_definitions`
and retry the same scoped operation with typed inputs. Definitions come from the validated
candidate and contain no stored values or secret refs. A native batch failure keeps this
metadata in `operation_error` alongside completed updates; retry the failed target only.

Manual MCP definitions remain managed through `GET /api/settings/mcp-servers` and
`PUT /api/settings/mcp-servers/{name}` with their exact scope. Existing MCP sidecars and credentials
remain in place. For extension-owned server reads, auth or override changes, pass
`owner=extension:<installed-name>` (CLI `--owner`) plus the logical manifest server name. Allocated
runtime names are not aliases for management, authorization or diagnostic calls. Omitting owner
addresses a manual definition. Read-only `compozy__mcp_status` and `compozy__mcp_auth_status` fall
back to the extension definition visible to the session when no manual server has that name, and
fail asking for an explicit owner when two extensions declare it.
Reads expose configured names and secret presence, never secret values or refs.

A bare HTTP remote without `auth`, `headers`, or `secret_headers` can sign in through
OAuth discovery with automatic client registration. A successful begin must discover protected-resource
metadata; a 401 alone does not make metadata or a provider grant valid. A client Agent Plugin with
declared headers also offers **Sign in** in Settings after an origin-bound
Bearer challenge advertises protected-resource metadata. Use the extension-qualified owner for
these sign-ins. Manual header-auth servers require an explicit OAuth policy to use OAuth.

For a server that requires OAuth, run `compozy mcp auth login <name>` to start the daemon-owned PKCE flow.
Use `--manual` to paste the complete redirect URL, especially for a remote operator or non-loopback
HTTP bind. Use `--scope user` for the user layer, `--scope profile --profile <name>` for a personal
profile layer, `--scope workspace --workspace <id>` for a workspace layer, and combine
`--scope profile --profile <name> --workspace <id>` for a workspace-profile layer. Treat authorization as complete only when redacted status is
`authenticated` with `token_present=true`. `--timeout` bounds the whole attempt, including manual
input and exchange, and the active PKCE session expiry may shorten it.

Configure pre-registered OAuth scopes as individual `auth.scopes` entries. Token responses can
return space-separated or comma-separated grants. After `compozy mcp check <name>` observes a 401
for the stored bearer credential, auth status reports `expired` when the credential can refresh or
`needs_login` when it requires sign-in. Run another check to trigger an available refresh. A
connection or protocol failure gives a redacted cause in the check diagnostic when available.

OAuth credentials belong to the scope that declares the effective server definition. Resolution
order, narrowest first: workspace-profile, workspace, profile, user. A workspace or profile that
only inherits a server declared at a broader scope uses that scope's credential at runtime. Status
reads for the narrower scope (`mcp auth status --scope workspace`, `compozy__mcp_status`,
`compozy__mcp_auth_status`) report that effective record with `inherited: true` (CLI shows
`user (inherited)`), and `repair_paths` name the declaring scope. Login, exchange, and logout for a
scope without its own definition fail with a validation error naming the declaring scope; authorize
at that scope, or declare the server in the narrower layer to give it its own credential.

Sign-in is availability, not consent: consent comes from where the server was declared (see
[MCP Activation And Consent](tools-and-skills-mcp.md#mcp-activation-and-consent)). A project server waiting for approval
refuses `auth/begin` with `409 mcp_server_waiting_approval` before any network call. Passing its
`definition_digest` (CLI `compozy mcp auth login <name> --digest <d>`) records the approval first and
then begins sign-in; a stale digest fails `mcp_approval_definition_changed`.

For remote MCPs configured with `method: oauth` and `registration: auto`, the daemon resolves
protected-resource metadata, then the client metadata document, then makes one Dynamic Client
Registration fallback attempt.

Authorization is bound to the exact scoped server definition. Replacing or deleting that definition
invalidates pending completion, and a stored token is never sent when the transport, remote URL, or
OAuth settings no longer match. A mismatched or pre-fingerprint token remains stored until explicit
logout but status reports that login is required; begin a new authorization for the current definition.

Sign-in adds `offline_access` alongside configured or resource-advertised scopes if the issuer
advertises it and the selected client metadata or registration allows it. When neither side
specifies resource scopes, the issuer's defaults apply. The issuer controls consent and whether
it issues a refresh token. Renewal is due in the final 10% of an access token's lifetime, up to
30 seconds before expiry. The daemon checks once after startup. Auth status reads can schedule
renewal in the background. Discovery and tool calls also renew when needed. Renewal uses the
client bound to the credential and requires no new login callback or replacement registration.
For a client ID metadata document (CIMD), renewal uses the persisted document URL as the public
client ID and sends no client secret. CIMD registrations from earlier releases renew the same
way when their bindings still match and a refresh token is present.
If the stored registration cannot renew, including an expired or unavailable client secret,
status shows that the target needs reauthorization. Discovery makes no refresh request until the
local credentials support renewal again. A discovered replacement issuer receives no stored
credential. The old refresh grant is removed and the bound access token remains usable until expiry.
Refreshing or logging out an extension-owned MCP leaves manual MCP credentials unchanged.

HTTP/UDS auth routes include `GET /api/settings/mcp-servers/{name}/auth/status`; it reads only the
target's redacted auth state and does not start a runtime probe. `/auth/begin`, `/auth/exchange`, and
`/auth/logout` use explicit `scope` and optional `workspace_id`; begin requires
`mode: "automatic" | "manual"`, with manual creating a fresh paste session. The HTTP-only callback
auto-completes only on the loopback origin configured by `mcp.oauth.redirect_uri`; it is not derived
from the daemon listener. Manual exchange accepts only the complete redirect URL returned by the
authorization server. Keep exchange codes/redirects out of status and events.

Inspect MCP management truth with `compozy__mcp_status`, `compozy__mcp_auth_status`, or
`GET /api/settings/mcp-servers`. Configuration, authorization, runtime, and probe are independent
signals; `configured` alone never means ready. Edit stdio or remote HTTP definitions through
`PUT /api/settings/mcp-servers/{name}` with explicit scope. A generic edit clears provenance; OAuth
repair requires `authenticated` plus `token_present=true`. Reads project `env_keys` and
`secret_env_keys`, never values/refs. Preserve headers and secret-header bindings for the same endpoint and write target with
`preserve_headers: true`; reads expose only `headers_configured`. Preserve other exact-target fields with `preserve_env` or
`preserve_secrets`; renames and target changes require replacement.

An `expired` OAuth status with `token_present=true` and `refreshable=true` keeps MCP tools
advertised: discovery or a call renews the token. Do not request manual sign-in solely for this
combination. Refreshes share one in-flight attempt per credential target and use jittered retry
backoff (about 1 s, doubling to at most 60 s). Transient failures retain the credentials, listed
tools, and the use of a still-valid access token. 5xx, 408, 429, `temporarily_unavailable`,
`server_error`, network errors and timeouts always stay retryable. Definitive rejection
(`invalid_grant`, `revoked`, `invalid_client`, or `unauthorized_client`) ends the grant at once on an HTTP 4xx answer;
any other 4xx answer (not 408/429) that carries an OAuth `error` code, such as a provider-specific
code, ends it after 8 consecutive such rejections (about two minutes of backoff). A 4xx without an
OAuth code (an HTML page from a proxy or captive portal), a 2xx/3xx answer, or any transient failure
never ends the grant and restarts that count. An ended grant clears the token and
reports `needs_login`. Expiry without a usable refresh path remains blocked. Successful sign-in or
renewal clears that server's authentication-related dead mark without clearing health-only failures.
`last_refresh_failure` on auth status (`compozy mcp auth status`, `compozy__mcp_auth_status`,
settings) records `class`, `http_status`, the sanitized provider `oauth_error`, `attempts`,
`occurred_at`, and `grant_rejected=true` when only a new sign-in helps; a new sign-in or logout
clears it. Definitive rejections survive daemon restarts. The daemon forgets transient failures on
restart. Tool errors and the extension `extension_mcp_server_unhealthy` diagnostic name the same
status and code.

An ended grant produces one attention bell item and one live desktop notification when the
operator is connected and the existing notification policy allows it. The notice has no session.
Workspace mutes apply. The notice opens Settings → MCP servers for the affected owner and scope.
Select **Reauthorize** to start a new sign-in. A new sign-in or logout clears the bell item.
`mcp.auth.refresh_failed` logs contain server, cause class, `http_status`, `oauth_error`,
`grant_rejected`, and attempt count, never credentials or the provider's `error_description`.

Extension source search is separate: `compozy extension search <query> [--sources curated,github]
[--limit N] [--cursor <opaque>]` and native `compozy__extensions_search` page
`GET /api/extensions/search`, tagging rows with `source`, `tier`, `integrity`, and `digest_matched`
and naming any failed or slow source in `sources_degraded`. Use `compozy skill info
<installed-name>` for effective installed metadata and resources, and do not call the deleted skill-
or extension-specific browse endpoints.
