import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import type { SettingsMCPServerEntry, SettingsMCPServerRequest } from "../types";

/**
 * Transport-aware MCP editor draft plus serialization/validation. This module
 * mirrors the daemon's transport-conditional field exclusivity client-side:
 *  - stdio keeps command, ordered args, non-secret env, and hybrid secret_env;
 *  - remote HTTP keeps its url and daemon-discovered OAuth policy, and OMITS
 *    command/args/env/secret_env.
 * Secret values and bindings are write-only. Read responses expose configured
 * presence only; unchanged bindings are retained through `preserve_secrets`.
 * Field-error strings mirror `internal/config/mcp_server_validation.go` so the
 * client message matches the daemon rejection.
 */

export type MCPTransport = "stdio" | "http";
export type MCPAuthRegistration = "auto" | "pre_registered";
export type MCPHomePolicy = "isolated" | "operator";
export type MCPSecretMode = "preserve" | "typed" | "ref";

export type MCPEnvPair = {
  key: string;
  value: string;
  /** Presence-only read state; the prior value is never returned. */
  existing?: boolean;
  /** Exact prior key eligible for same-target preservation. */
  originalKey?: string;
  /** Distinguishes an explicit value (including empty) from an untouched hidden value. */
  valueChanged?: boolean;
};

export interface MCPSecretBinding {
  mode: MCPSecretMode;
  /** Presence-only read state; the bound identifier is never available here. */
  existing: boolean;
  /** Write-only replacement value; sent via `secret_values`, never echoed back. */
  typedValue: string;
  /** An explicit `vault:mcp/**` ref selected from the separate Vault inventory. */
  vaultRef: string;
}

export interface MCPSecretEnvEntry {
  key: string;
  /** Original presence-bearing key; preservation is invalid after a rename. */
  originalKey?: string;
  binding: MCPSecretBinding;
}

export interface MCPOAuthDraft {
  enabled: boolean;
  registration: MCPAuthRegistration;
  issuerUrl: string;
  clientId: string;
  /** Space-separated scopes in the input; serialized to a string[]. */
  scopes: string;
}

export interface MCPDraft {
  name: string;
  transport: MCPTransport;
  // stdio fields
  command: string;
  args: string[];
  env: MCPEnvPair[];
  secretEnv: MCPSecretEnvEntry[];
  /** Start folder; empty uses the project folder or the server's own home. */
  cwd?: string;
  homePolicy?: MCPHomePolicy;
  // remote fields
  url: string;
  oauth: MCPOAuthDraft;
  headersEndpoint?: string;
  readOnlyTools?: string[];
  /** Longest time of one tool call, as a duration like "10m"; empty uses the general limit. */
  toolTimeout?: string;
}

export interface MCPDraftErrors {
  name?: string;
  command?: string;
  url?: string;
  clientId?: string;
  issuerUrl?: string;
  remoteFields?: string;
  /** Per-row plain-env errors, keyed by the draft `env` index. */
  env?: Record<number, string>;
  /** Per-row stdio secret-env binding errors, keyed by the draft `secretEnv` index. */
  secretEnv?: Record<number, string>;
}

export interface MCPDraftValidation {
  valid: boolean;
  errors: MCPDraftErrors;
}

function emptyBinding(): MCPSecretBinding {
  return { mode: "typed", existing: false, typedValue: "", vaultRef: "" };
}

function emptyOAuth(): MCPOAuthDraft {
  return {
    enabled: false,
    registration: "auto",
    issuerUrl: "",
    clientId: "",
    scopes: "",
  };
}

export function emptyDraft(transport: MCPTransport = "stdio"): MCPDraft {
  return {
    name: "",
    transport,
    command: "",
    args: [],
    env: [],
    secretEnv: [],
    url: "",
    oauth: emptyOAuth(),
  };
}

/**
 * Normalize a draft when its transport changes so the newly visible form starts
 * completable and no prior-transport field can leak or serialize. Crossing the
 * stdio↔remote boundary clears the other side's fields; a same-transport
 * selection is a no-op.
 */
export function withTransport(draft: MCPDraft, transport: MCPTransport): MCPDraft {
  if (draft.transport === transport) return draft;
  if (transport === "stdio") {
    return { ...draft, transport, url: "", oauth: emptyOAuth(), headersEndpoint: undefined };
  }
  return {
    ...draft,
    transport,
    command: "",
    args: [],
    env: [],
    secretEnv: [],
    cwd: undefined,
    homePolicy: undefined,
  };
}

function normalizeTransport(value: string | undefined): MCPTransport {
  return value === "http" ? "http" : "stdio";
}

function configuredBinding(configured: boolean): MCPSecretBinding {
  if (!configured) return emptyBinding();
  return { mode: "preserve", existing: true, typedValue: "", vaultRef: "" };
}

/** Seed an editor draft from an existing server entry (never reflects secret values). */
export function toDraft(entry: SettingsMCPServerEntry): MCPDraft {
  const transport = normalizeTransport(entry.transport);
  const env: MCPEnvPair[] = (entry.env_keys ?? []).map(key => ({
    key,
    value: "",
    existing: true,
    originalKey: key,
    valueChanged: false,
  }));
  const secretEnv: MCPSecretEnvEntry[] = (entry.secret_env_keys ?? []).map(key => ({
    key,
    originalKey: key,
    binding: configuredBinding(true),
  }));
  const auth = entry.auth ?? null;
  const oauth: MCPOAuthDraft = auth
    ? {
        enabled: true,
        registration: auth.registration === "pre_registered" ? "pre_registered" : "auto",
        issuerUrl: auth.issuer_url ?? "",
        clientId: auth.client_id ?? "",
        scopes: (auth.scopes ?? []).join(" "),
      }
    : emptyOAuth();
  return {
    name: entry.name,
    readOnlyTools: entry.read_only_tools ? [...entry.read_only_tools] : undefined,
    transport,
    command: entry.command ?? "",
    args: [...(entry.args ?? [])],
    env,
    secretEnv,
    cwd: entry.cwd,
    homePolicy: entry.home_policy === "operator" ? "operator" : undefined,
    toolTimeout: entry.tool_timeout,
    url: entry.url ?? "",
    headersEndpoint: entry.headers_configured ? entry.url : undefined,
    oauth,
  };
}

/** Remove effective-source presence when an edit creates a different-scope override. */
export function withoutMCPSecretPreservation(draft: MCPDraft): MCPDraft {
  const withoutPreservation = (binding: MCPSecretBinding): MCPSecretBinding => ({
    ...binding,
    existing: false,
    mode: binding.mode === "preserve" ? "typed" : binding.mode,
  });
  return {
    ...draft,
    headersEndpoint: undefined,
    env: draft.env.map(entry => ({ ...entry, originalKey: undefined })),
    secretEnv: draft.secretEnv.map(entry => ({
      ...entry,
      originalKey: undefined,
      binding: withoutPreservation(entry.binding),
    })),
  };
}

type ServerBody = SettingsMCPServerRequest["server"];

function withToolTimeout(server: ServerBody, draft: MCPDraft): void {
  const limit = draft.toolTimeout?.trim();
  if (limit) server.tool_timeout = limit;
}

type AuthBody = NonNullable<ServerBody["auth"]>;

type SecretResolution =
  | { kind: "preserve" }
  | { kind: "ref"; ref: string }
  | { kind: "typed"; value: string }
  | { kind: "none" };

/**
 * The single precedence rule for what a hybrid secret binding contributes to a
 * request, shared by stdio secret_env serialization and validation so the two
 * can never drift. Each explicit mode has one output: preservation by presence,
 * a selected Vault ref, or a typed write-only value.
 */
function resolveSecretBinding(binding: MCPSecretBinding): SecretResolution {
  if (binding.mode === "preserve") {
    return binding.existing ? { kind: "preserve" } : { kind: "none" };
  }
  if (binding.mode === "ref" && binding.vaultRef.trim()) {
    return { kind: "ref", ref: binding.vaultRef.trim() };
  }
  if (binding.mode === "typed" && binding.typedValue !== "") {
    return { kind: "typed", value: binding.typedValue };
  }
  return { kind: "none" };
}

function resolveSecretEnvBinding(entry: MCPSecretEnvEntry): SecretResolution {
  const resolved = resolveSecretBinding(entry.binding);
  if (
    resolved.kind === "preserve" &&
    entry.originalKey !== undefined &&
    entry.key.trim() !== entry.originalKey.trim()
  ) {
    return { kind: "none" };
  }
  return resolved;
}

/** Whether a named secret key would save without a value, Vault ref, or kept binding. */
export function isSecretEnvUnset(entry: MCPSecretEnvEntry): boolean {
  return entry.key.trim() !== "" && resolveSecretEnvBinding(entry).kind === "none";
}

function collectEnv(pairs: MCPEnvPair[]): {
  values: Record<string, string>;
  preserved: string[];
} {
  const env: Record<string, string> = {};
  const preserved: string[] = [];
  for (const pair of pairs) {
    const key = pair.key.trim();
    if (!key) continue;
    if (
      pair.existing &&
      !pair.valueChanged &&
      pair.originalKey !== undefined &&
      key === pair.originalKey.trim()
    ) {
      preserved.push(key);
    } else {
      env[key] = pair.value;
    }
  }
  return { values: env, preserved };
}

/**
 * Serialize a draft into the PUT body. stdio emits command/args/env + explicitly
 * selected refs on `server.secret_env`, unchanged names under `preserve_secrets`,
 * and typed replacements under `secret_values.secret_env`;
 * remote emits url + optional discovered OAuth policy and NEVER
 * command/args/env/secret_env. The daemon computes canonical scope-qualified
 * refs from typed stdio values.
 */
export function toRequest(draft: MCPDraft): SettingsMCPServerRequest {
  const name = draft.name.trim();
  if (draft.transport === "stdio") {
    const server: ServerBody = { name, transport: "stdio", command: draft.command.trim() };
    if (draft.readOnlyTools) server.read_only_tools = [...draft.readOnlyTools];
    // Arguments go to the program exactly as written: an empty or padded value is deliberate.
    if (draft.args.length > 0) server.args = [...draft.args];
    const cwd = draft.cwd?.trim();
    if (cwd) server.cwd = cwd;
    if (draft.homePolicy === "operator") server.home_policy = draft.homePolicy;
    withToolTimeout(server, draft);
    const env = collectEnv(draft.env);
    if (Object.keys(env.values).length > 0) server.env = env.values;
    const keptRefs: Record<string, string> = {};
    const preservedSecrets: string[] = [];
    const typedSecrets: Record<string, string> = {};
    for (const entry of draft.secretEnv) {
      const key = entry.key.trim();
      if (!key) continue;
      const resolved = resolveSecretEnvBinding(entry);
      if (resolved.kind === "preserve") preservedSecrets.push(key);
      else if (resolved.kind === "ref") keptRefs[key] = resolved.ref;
      else if (resolved.kind === "typed") typedSecrets[key] = resolved.value;
    }
    if (Object.keys(keptRefs).length > 0) server.secret_env = keptRefs;
    const request: SettingsMCPServerRequest = { server };
    if (env.preserved.length > 0) request.preserve_env = env.preserved;
    if (preservedSecrets.length > 0) {
      request.preserve_secrets = { secret_env: preservedSecrets };
    }
    if (Object.keys(typedSecrets).length > 0) {
      request.secret_values = { secret_env: typedSecrets };
    }
    return request;
  }
  const server: ServerBody = { name, transport: draft.transport, url: draft.url.trim() };
  withToolTimeout(server, draft);
  if (draft.readOnlyTools) server.read_only_tools = [...draft.readOnlyTools];
  const request: SettingsMCPServerRequest = { server };
  if (draft.headersEndpoint) request.preserve_headers = true;
  if (draft.oauth.enabled) {
    const auth: AuthBody = { registration: draft.oauth.registration };
    if (draft.oauth.issuerUrl.trim()) auth.issuer_url = draft.oauth.issuerUrl.trim();
    if (draft.oauth.clientId.trim()) auth.client_id = draft.oauth.clientId.trim();
    const scopes = draft.oauth.scopes.split(/\s+/).filter(Boolean);
    if (scopes.length > 0) auth.scopes = scopes;
    server.auth = auth;
  }
  return request;
}

function hasRemoteForbiddenFields(
  draft: MCPDraft,
  locale: Locale = getLocale()
): string | undefined {
  if (draft.command.trim())
    return m.settings_mcp_command_is_only_valid_for_stdio_transport({}, { locale });
  if (draft.args.some(arg => arg.trim()))
    return m.settings_mcp_args_is_only_valid_for_stdio_transport({}, { locale });
  if (draft.env.some(pair => pair.key.trim()))
    return m.settings_mcp_env_is_only_valid_for_stdio_transport({}, { locale });
  if (draft.secretEnv.some(entry => entry.key.trim())) {
    return m.settings_mcp_secret_env_is_only_valid_for_stdio_transport({}, { locale });
  }
  return undefined;
}

/**
 * A non-empty stdio secret key whose binding resolves to nothing (no typed
 * value, selected Vault ref, or preserved existing ref) would be silently
 * dropped from the save, so it is a per-row error. Blank-key rows are pristine
 * (matching serialization, which trims them out) and never flagged.
 */
function validateStdioSecretEnv(
  secretEnv: MCPSecretEnvEntry[],
  locale: Locale = getLocale()
): Record<number, string> {
  const errors: Record<number, string> = {};
  secretEnv.forEach((entry, index) => {
    if (entry.key.trim().length === 0) return;
    if (resolveSecretEnvBinding(entry).kind === "none") {
      errors[index] = m.settings_mcp_enter_a_value_or_select_a_vault_reference({}, { locale });
    }
  });
  return errors;
}

function validateStdioEnv(env: MCPEnvPair[], locale: Locale = getLocale()): Record<number, string> {
  const errors: Record<number, string> = {};
  env.forEach((entry, index) => {
    const key = entry.key.trim();
    if (!key || !entry.existing || entry.valueChanged) return;
    if (entry.originalKey === undefined || key !== entry.originalKey.trim()) {
      errors[index] = m.settings_mcp_enter_a_value_after_changing_this_existing_key({}, { locale });
    }
  });
  return errors;
}

/** Client-side mirror of the daemon's transport-conditional validation. */
export function validateDraft(draft: MCPDraft, locale: Locale = getLocale()): MCPDraftValidation {
  const errors: MCPDraftErrors = {};
  if (draft.name.trim().length === 0) errors.name = m.settings_mcp_name_is_required({}, { locale });

  if (draft.transport === "stdio") {
    if (draft.command.trim().length === 0)
      errors.command = m.settings_mcp_command_is_required({}, { locale });
    const envErrors = validateStdioEnv(draft.env, locale);
    if (Object.keys(envErrors).length > 0) errors.env = envErrors;
    const secretEnvErrors = validateStdioSecretEnv(draft.secretEnv, locale);
    if (Object.keys(secretEnvErrors).length > 0) errors.secretEnv = secretEnvErrors;
  } else {
    if (draft.url.trim().length === 0) {
      errors.url = m.settings_mcp_url_is_required_for_transport_transport(
        {
          transport: draft.transport,
        },
        { locale }
      );
    }
    if (draft.headersEndpoint && draft.headersEndpoint.trim() !== draft.url.trim()) {
      errors.url = m.settings_mcp_headers_can_only_be_kept_for_the_same({}, { locale });
    }
    const forbidden = hasRemoteForbiddenFields(draft, locale);
    if (forbidden) errors.remoteFields = forbidden;
    if (draft.oauth.enabled && draft.oauth.registration === "pre_registered") {
      if (draft.oauth.clientId.trim().length === 0) {
        errors.clientId = m.settings_mcp_client_id_is_required_for_oauth({}, { locale });
      }
      if (draft.oauth.issuerUrl.trim().length === 0)
        errors.issuerUrl = m.settings_mcp_issuer_url_is_required({}, { locale });
    }
  }

  return { valid: Object.keys(errors).length === 0, errors };
}
