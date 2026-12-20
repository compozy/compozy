import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_mcp";
import type { PillTone } from "@compozy/ui";

import type { SettingsMCPAuthFilter, SettingsMCPServerEntry } from "../types";
import { mcpScopeEscalationScopes } from "./mcp-authorize-model";
import { deriveMCPManagementFilter } from "./mcp-management-target";

/**
 * Pure composition of the four INDEPENDENT MCP status signals
 * (configured x auth_status.status x runtime_status.{state,probe,tool_count})
 * into truthful, tone-mapped cells. This module owns the "no false green"
 * invariant: every rendered cell traces to a daemon payload field, and unknown
 * future daemon values render neutral while preserving the raw diagnostic.
 *
 * Vocabulary source of truth (shipped daemon, not prose):
 *  - auth:    internal/mcp/auth/types.go
 *  - runtime: internal/settings/models.go (transitional state is `auth_refresh_failed`)
 *  - probe:   internal/settings/models.go
 * The generated OpenAPI types flatten these to `string`; the local unions below
 * are the rendering contract, and the neutral fallback keeps the surface
 * forward-compatible with values the daemon may add later.
 */

export const MCP_AUTH_STATUSES = [
  "unconfigured",
  "needs_login",
  "authenticated",
  "expired",
  "invalid",
] as const;
export type MCPAuthStatus = (typeof MCP_AUTH_STATUSES)[number];

export const MCP_RUNTIME_STATES = [
  "off",
  "ready",
  "config_error",
  "auth_required",
  "auth_expired",
  "auth_invalid",
  "auth_refresh_failed",
  "permission_denied",
  "runtime_unavailable",
  "dead",
] as const;
export type MCPRuntimeState = (typeof MCP_RUNTIME_STATES)[number];

export const MCP_PROBE_STATES = ["skipped", "succeeded", "failed"] as const;
export type MCPProbeState = (typeof MCP_PROBE_STATES)[number];

const DANGER_RUNTIME_STATES = new Set<string>([
  "config_error",
  "auth_invalid",
  "auth_refresh_failed",
  "permission_denied",
  "runtime_unavailable",
  "dead",
]);

export interface MCPStatusCell {
  label: string;
  tone: PillTone;
  /** Secondary mono line under the pill; a raw daemon detail, never fabricated. */
  code?: string;
}

export interface MCPRowStatus {
  /** One worst-of status for the row, in plain words; the four cells below are its breakdown. */
  summary: MCPStatusCell;
  config: MCPStatusCell;
  auth: MCPStatusCell;
  runtime: MCPStatusCell;
  probe: MCPStatusCell;
  /** True only for OAuth-capable remotes that need repair (see isOAuthRepairable). */
  repairable: boolean;
  /** null unless `repairable`; "Sign in" for a first login, else "Reauthorize". */
  authorizeLabel: string | null;
}

/** snake_case daemon value -> "Sentence case" label (matches the reference). */
const statusLabels = new Map<string, typeof m.settings_mcp_status_unconfigured>([
  ["unconfigured", m.settings_mcp_status_unconfigured],
  ["needs_login", m.settings_mcp_status_needs_login],
  ["authenticated", m.settings_mcp_status_authenticated],
  ["expired", m.settings_mcp_status_expired],
  ["invalid", m.settings_mcp_status_invalid],
  ["off", m.settings_mcp_status_off],
  ["ready", m.settings_mcp_status_ready],
  ["config_error", m.settings_mcp_status_config_error],
  ["auth_required", m.settings_mcp_status_auth_required],
  ["auth_expired", m.settings_mcp_status_auth_expired],
  ["auth_invalid", m.settings_mcp_status_auth_invalid],
  ["auth_refresh_failed", m.settings_mcp_status_auth_refresh_failed],
  ["permission_denied", m.settings_mcp_status_permission_denied],
  ["runtime_unavailable", m.settings_mcp_status_runtime_unavailable],
  ["dead", m.settings_mcp_status_dead],
  ["skipped", m.settings_mcp_status_skipped],
  ["succeeded", m.settings_mcp_status_succeeded],
  ["failed", m.settings_mcp_status_failed],
]);

export function formatStatusLabel(value: string, locale: Locale = getLocale()): string {
  const label = statusLabels.get(value);
  if (label) return label({}, { locale });
  const spaced = value.replace(/_/g, " ").trim();
  if (spaced.length === 0) return value;
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export function authTone(status: string, tokenPresent: boolean): PillTone {
  if (status === "authenticated" && tokenPresent) return "success";
  if (status === "invalid") return "destructive";
  if (status === "needs_login" || status === "expired") return "warning";
  return "neutral";
}

export function runtimeTone(state: string): PillTone {
  if (state === "ready") return "success";
  if (state === "auth_required" || state === "auth_expired") return "warning";
  if (DANGER_RUNTIME_STATES.has(state)) return "destructive";
  return "neutral";
}

export function probeTone(probe: string): PillTone {
  if (probe === "succeeded") return "success";
  if (probe === "failed") return "destructive";
  return "neutral";
}

export function isOAuthCapable(server: SettingsMCPServerEntry): boolean {
  if (server.transport !== "http") return false;
  if (server.auth || server.auth_status?.auth_type === "oauth") return true;
  return !server.headers_configured && server.runtime_status?.state === "auth_required";
}

function canRenewExpiredOAuth(server: SettingsMCPServerEntry): boolean {
  const auth = server.auth_status;
  return auth?.status === "expired" && auth.token_present && auth.refreshable;
}

export function isOAuthRepairable(server: SettingsMCPServerEntry): boolean {
  if (server.disabled || !isOAuthCapable(server)) return false;
  const state = server.runtime_status?.state;
  if (
    state === "auth_required" ||
    state === "auth_refresh_failed" ||
    mcpScopeEscalationScopes(server).length > 0
  ) {
    return true;
  }
  if (canRenewExpiredOAuth(server)) return false;
  return server.auth_status?.status !== "authenticated";
}

type MCPRefreshFailure = NonNullable<
  NonNullable<SettingsMCPServerEntry["auth_status"]>["last_refresh_failure"]
>;

/** "HTTP 400 token_inactive": the token endpoint's status and OAuth code, never its description. */
export function refreshFailureReason(failure: MCPRefreshFailure): string {
  const code = failure.oauth_error?.trim() || failure.class;
  return failure.http_status ? `HTTP ${failure.http_status} ${code}` : code;
}

/**
 * The reason the provider ended this sign-in, or undefined. Renewal cannot repair an ended
 * grant, so the row asks for a new sign-in instead of reading as a passing expiry.
 */
export function endedSignInReason(server: SettingsMCPServerEntry): string | undefined {
  const auth = server.auth_status;
  const failure = auth?.last_refresh_failure;
  if (auth?.status !== "needs_login" || !failure?.grant_rejected) return undefined;
  return refreshFailureReason(failure);
}

export function authorizeLabel(
  server: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): string | null {
  if (!isOAuthRepairable(server)) return null;
  if (endedSignInReason(server)) return m.settings_mcp_reauthorize({}, { locale });
  const status = server.auth_status?.status;
  return !status || status === "needs_login" || status === "unconfigured"
    ? m.settings_mcp_sign_in_9({}, { locale })
    : m.settings_mcp_reauthorize({}, { locale });
}

/**
 * The auth filter targets the effective definition source. A workspace collection
 * can include global definitions, so the collection row scope is not authoritative.
 */
export function deriveMCPAuthFilter(server: SettingsMCPServerEntry): SettingsMCPAuthFilter | null {
  const management = deriveMCPManagementFilter(server);
  if (!management) return workspaceProfileAuthFilter(server);
  const owner = management.owner ? { owner: management.owner } : {};
  if (management.scope === "workspace") {
    return { scope: "workspace", workspace_id: management.workspace_id, ...owner };
  }
  if (management.scope === "profile") {
    return {
      scope: "profile",
      ...owner,
      profile: management.profile,
      workspace_id: management.workspace_id,
    };
  }
  return { scope: "user", ...owner };
}

/**
 * A project profile's own config or sidecar has no management filter, but it signs in: the daemon
 * reads `profile` plus `workspace_id` as that project profile's credential.
 */
function workspaceProfileAuthFilter(server: SettingsMCPServerEntry): SettingsMCPAuthFilter | null {
  const source = server.source_metadata?.effective_source;
  if (
    source?.kind !== "workspace-profile-config" &&
    source?.kind !== "workspace-profile-mcp-sidecar"
  ) {
    return null;
  }
  const profile = source.profile?.trim();
  const workspaceId = source.workspace_id?.trim();
  return profile && workspaceId ? { scope: "profile", profile, workspace_id: workspaceId } : null;
}

/**
 * The probe/tools code line. Tool count renders ONLY on a succeeded probe with a
 * real count; a skipped probe is never a failure and never fabricates a count.
 */
export function probeToolLabel(
  probe: string | undefined,
  toolCount: number | undefined,
  locale: Locale = getLocale()
): string | undefined {
  if (probe === "succeeded") {
    const count = typeof toolCount === "number" ? toolCount : 0;
    return count === 1
      ? m.settings_mcp_tool_one({ count }, { locale })
      : m.settings_mcp_tool_count_tools({ tool_count: count.toLocaleString(locale) }, { locale });
  }
  if (probe === "skipped") return m.settings_mcp_no_probe_attempted({}, { locale });
  if (probe === "failed") return m.settings_mcp_probe_attempted({}, { locale });
  return undefined;
}

function authCell(server: SettingsMCPServerEntry, locale: Locale = getLocale()): MCPStatusCell {
  const status = server.auth_status;
  if (!status) {
    // No auth block resolved -> the server has no OAuth configuration. This is a
    // truthful neutral, not a failure (matches the reference stdio rows).
    return {
      label: m.settings_mcp_unconfigured({}, { locale }),
      tone: "neutral",
      code: m.settings_mcp_no_oauth_configured({}, { locale }),
    };
  }
  const tokenPresent = Boolean(status.token_present);
  return {
    label: formatStatusLabel(status.status, locale),
    tone: authTone(status.status, tokenPresent),
    code:
      status.diagnostic?.trim() ||
      (tokenPresent
        ? m.settings_mcp_token_present({}, { locale })
        : m.settings_mcp_token_absent({}, { locale })),
  };
}

function runtimeCell(server: SettingsMCPServerEntry, locale: Locale = getLocale()): MCPStatusCell {
  const runtime = server.runtime_status;
  if (!runtime) {
    return {
      label: m.settings_mcp_unknown({}, { locale }),
      tone: "neutral",
      code: m.settings_mcp_runtime_unreported({}, { locale }),
    };
  }
  const daemonDetail = runtime.diagnostic?.trim() || runtime.reason?.trim() || runtime.state;
  const protocol = runtime.protocol_version?.trim();
  return {
    label:
      runtime.state === "dead"
        ? m.settings_mcp_unavailable({}, { locale })
        : formatStatusLabel(runtime.state, locale),
    tone: runtimeTone(runtime.state),
    code: [
      protocol ? m.settings_mcp_protocol_protocol({ protocol }, { locale }) : null,
      daemonDetail,
    ]
      .filter(Boolean)
      .join(" · "),
  };
}

function probeCell(server: SettingsMCPServerEntry, locale: Locale = getLocale()): MCPStatusCell {
  const runtime = server.runtime_status;
  if (!runtime) {
    return { label: m.settings_mcp_not_run({}, { locale }), tone: "neutral" };
  }
  return {
    label: formatStatusLabel(runtime.probe, locale),
    tone: probeTone(runtime.probe),
    code: probeToolLabel(runtime.probe, runtime.tool_count, locale),
  };
}

const SUMMARY_DANGER_LABEL = (locale: Locale): Record<string, string> => ({
  get config_error() {
    return m.settings_mcp_setup_problem({}, { locale });
  },
  get auth_invalid() {
    return m.settings_mcp_sign_in_failed({}, { locale });
  },
  get auth_refresh_failed() {
    return m.settings_mcp_sign_in_expired({}, { locale });
  },
  get permission_denied() {
    return m.settings_mcp_access_denied({}, { locale });
  },
  get runtime_unavailable() {
    return m.settings_mcp_unavailable({}, { locale });
  },
  get dead() {
    return m.settings_mcp_unavailable({}, { locale });
  },
});

/**
 * The row's single status: the most severe of runtime, auth, and probe, in plain words. It
 * never turns green unless the daemon reports the runtime ready; unknown values stay neutral.
 */
export function summarizeMCPStatus(
  server: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): MCPStatusCell {
  if (server.disabled) return { label: m.settings_mcp_off({}, { locale }), tone: "neutral" };
  const ended = endedSignInReason(server);
  if (ended && isOAuthRepairable(server)) {
    return {
      label: m.settings_mcp_sign_in_ended({}, { locale }),
      tone: "warning",
      code: m.settings_mcp_provider_ended_detail({ ended }, { locale }),
    };
  }
  const runtime = server.runtime_status;
  const auth = server.auth_status?.status;
  const dangerLabel = runtime ? SUMMARY_DANGER_LABEL(locale)[runtime.state] : undefined;
  if (dangerLabel) return { label: dangerLabel, tone: "destructive" };
  if (auth === "invalid")
    return { label: m.settings_mcp_sign_in_failed({}, { locale }), tone: "destructive" };
  if (runtime?.probe === "failed")
    return { label: m.settings_mcp_couldnt_connect({}, { locale }), tone: "destructive" };
  if (runtime?.state === "auth_required" || auth === "needs_login") {
    return isOAuthRepairable(server)
      ? { label: m.settings_mcp_needs_sign_in({}, { locale }), tone: "warning" }
      : { label: m.settings_mcp_access_denied({}, { locale }), tone: "destructive" };
  }
  if ((runtime?.state === "auth_expired" || auth === "expired") && !canRenewExpiredOAuth(server)) {
    return { label: m.settings_mcp_sign_in_expired({}, { locale }), tone: "warning" };
  }
  if (!runtime) return { label: m.settings_mcp_not_checked_yet({}, { locale }), tone: "neutral" };
  if (runtime.state === "ready")
    return { label: m.settings_mcp_ready({}, { locale }), tone: "success" };
  return { label: formatStatusLabel(runtime.state, locale), tone: "neutral" };
}

/**
 * Compose one server row's four independent status cells plus its repair action.
 * The `config` signal is always "Configured" — a rendered row IS a configured
 * settings entry — but auth/runtime/probe remain distinct and never collapse
 * into a single plausible green.
 */
export function composeMCPRowStatus(
  server: SettingsMCPServerEntry,
  locale: Locale = getLocale()
): MCPRowStatus {
  return {
    summary: summarizeMCPStatus(server, locale),
    config: {
      label: m.settings_mcp_configured({}, { locale }),
      tone: "neutral",
      code: "configured=true",
    },
    auth: authCell(server, locale),
    runtime: runtimeCell(server, locale),
    probe: probeCell(server, locale),
    repairable: isOAuthRepairable(server),
    authorizeLabel: authorizeLabel(server, locale),
  };
}
