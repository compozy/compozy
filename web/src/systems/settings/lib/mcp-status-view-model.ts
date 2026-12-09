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

export type MCPAuthorizeLabel = "Sign in" | "Reauthorize";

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
  authorizeLabel: MCPAuthorizeLabel | null;
}

/** snake_case daemon value -> "Sentence case" label (matches the reference). */
export function formatStatusLabel(value: string): string {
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

export function authorizeLabel(server: SettingsMCPServerEntry): MCPAuthorizeLabel | null {
  if (!isOAuthRepairable(server)) return null;
  if (endedSignInReason(server)) return "Reauthorize";
  const status = server.auth_status?.status;
  return !status || status === "needs_login" || status === "unconfigured"
    ? "Sign in"
    : "Reauthorize";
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
  toolCount: number | undefined
): string | undefined {
  if (probe === "succeeded") {
    const count = typeof toolCount === "number" ? toolCount : 0;
    return `${count} ${count === 1 ? "tool" : "tools"}`;
  }
  if (probe === "skipped") return "no probe attempted";
  if (probe === "failed") return "probe attempted";
  return undefined;
}

function authCell(server: SettingsMCPServerEntry): MCPStatusCell {
  const status = server.auth_status;
  if (!status) {
    // No auth block resolved -> the server has no OAuth configuration. This is a
    // truthful neutral, not a failure (matches the reference stdio rows).
    return { label: "Unconfigured", tone: "neutral", code: "no OAuth configuration" };
  }
  const tokenPresent = Boolean(status.token_present);
  return {
    label: formatStatusLabel(status.status),
    tone: authTone(status.status, tokenPresent),
    code: status.diagnostic?.trim() || (tokenPresent ? "token present" : "token absent"),
  };
}

function runtimeCell(server: SettingsMCPServerEntry): MCPStatusCell {
  const runtime = server.runtime_status;
  if (!runtime) {
    return { label: "Unknown", tone: "neutral", code: "no runtime status reported" };
  }
  const daemonDetail = runtime.diagnostic?.trim() || runtime.reason?.trim() || runtime.state;
  const protocol = runtime.protocol_version?.trim();
  return {
    label: runtime.state === "dead" ? "Unavailable" : formatStatusLabel(runtime.state),
    tone: runtimeTone(runtime.state),
    code: [protocol ? `protocol ${protocol}` : null, daemonDetail].filter(Boolean).join(" · "),
  };
}

function probeCell(server: SettingsMCPServerEntry): MCPStatusCell {
  const runtime = server.runtime_status;
  if (!runtime) {
    return { label: "Not run", tone: "neutral" };
  }
  return {
    label: formatStatusLabel(runtime.probe),
    tone: probeTone(runtime.probe),
    code: probeToolLabel(runtime.probe, runtime.tool_count),
  };
}

const SUMMARY_DANGER_LABEL: Record<string, string> = {
  config_error: "Setup problem",
  auth_invalid: "Sign-in failed",
  auth_refresh_failed: "Sign-in expired",
  permission_denied: "Access denied",
  runtime_unavailable: "Unavailable",
  dead: "Unavailable",
};

/**
 * The row's single status: the most severe of runtime, auth, and probe, in plain words. It
 * never turns green unless the daemon reports the runtime ready; unknown values stay neutral.
 */
export function summarizeMCPStatus(server: SettingsMCPServerEntry): MCPStatusCell {
  if (server.disabled) return { label: "Off", tone: "neutral" };
  const ended = endedSignInReason(server);
  if (ended && isOAuthRepairable(server)) {
    return {
      label: "Sign-in ended",
      tone: "warning",
      code: `The provider ended this sign-in (${ended}). Sign in again.`,
    };
  }
  const runtime = server.runtime_status;
  const auth = server.auth_status?.status;
  const dangerLabel = runtime ? SUMMARY_DANGER_LABEL[runtime.state] : undefined;
  if (dangerLabel) return { label: dangerLabel, tone: "destructive" };
  if (auth === "invalid") return { label: "Sign-in failed", tone: "destructive" };
  if (runtime?.probe === "failed") return { label: "Couldn't connect", tone: "destructive" };
  if (runtime?.state === "auth_required" || auth === "needs_login") {
    return isOAuthRepairable(server)
      ? { label: "Needs sign-in", tone: "warning" }
      : { label: "Access denied", tone: "destructive" };
  }
  if ((runtime?.state === "auth_expired" || auth === "expired") && !canRenewExpiredOAuth(server)) {
    return { label: "Sign-in expired", tone: "warning" };
  }
  if (!runtime) return { label: "Not checked yet", tone: "neutral" };
  if (runtime.state === "ready") return { label: "Ready", tone: "success" };
  return { label: formatStatusLabel(runtime.state), tone: "neutral" };
}

/**
 * Compose one server row's four independent status cells plus its repair action.
 * The `config` signal is always "Configured" — a rendered row IS a configured
 * settings entry — but auth/runtime/probe remain distinct and never collapse
 * into a single plausible green.
 */
export function composeMCPRowStatus(server: SettingsMCPServerEntry): MCPRowStatus {
  return {
    summary: summarizeMCPStatus(server),
    config: { label: "Configured", tone: "neutral", code: "configured=true" },
    auth: authCell(server),
    runtime: runtimeCell(server),
    probe: probeCell(server),
    repairable: isOAuthRepairable(server),
    authorizeLabel: authorizeLabel(server),
  };
}
