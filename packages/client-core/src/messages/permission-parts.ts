import type { components } from "@compozy/client";

import { isRecord } from "../internal/records";
import type { CompozyPermissionData } from "./event-payloads";

/** The decisions that the approve call accepts. */
export type PermissionDecision = components["schemas"]["ApproveSessionRequest"]["decision"];

/** Each permission decision, in canonical order. Only the reach question offers `allow-session`. */
export const PERMISSION_DECISIONS: readonly PermissionDecision[] = [
  "allow-once",
  "allow-session",
  "allow-always",
  "reject-once",
  "reject-always",
];

/** The four ACP decisions, for a request that advertises none. */
export const ACP_PERMISSION_DECISIONS = PERMISSION_DECISIONS.filter(
  decision => decision !== "allow-session"
);

export function isAllowPermissionDecision(decision: string): boolean {
  return decision === "allow-once" || decision === "allow-session" || decision === "allow-always";
}

/**
 * The fields of a `compozy-permission` transcript data part that the permission models read.
 * The runtime appends one part per state change of a request; the latest part per `request_id`
 * carries the current state.
 */
export type PermissionPartData = Pick<
  CompozyPermissionData,
  | "request_id"
  | "decision"
  | "resolved_by"
  | "resolver"
  | "timestamp"
  | "title"
  | "action"
  | "resource"
  | "turn_id"
  | "tool_call_id"
  | "raw"
>;

/** What a copy of a permission request does not show. */
export interface IncompletePermission {
  /** The fields that the daemon removed or masked. Empty when it does not name the missing part. */
  readonly hiddenFields: readonly string[];
}

/** One permission request as the transcript and the decision surfaces show it. */
export interface PermissionRequest {
  /**
   * Present when this copy does not show the full action. Nobody can allow the request from it. The
   * transcript has the full request, so a request from there never sets this.
   */
  incomplete?: IncompletePermission;
  requestId: string;
  timestamp?: string;
  /** Stable runtime identity when the permission originated from a CompozyOS native tool. */
  toolId?: string;
  toolName: string;
  toolInput: Record<string, unknown>;
  action: string;
  resource: string;
  supportedDecisions?: string[];
  turnId?: string;
  toolCallId?: string;
}

export function normalizePermissionDecision(value: unknown): PermissionDecision | null {
  const decision = typeof value === "string" ? value.trim() : "";
  return PERMISSION_DECISIONS.find(known => known === decision) ?? null;
}

/** The recorded names of the agent that decided. A side is null when the record has no name for it. */
export interface DecisionAgent {
  agent: string | null;
  computer: string | null;
}

/** The agent to name, or null for an old record, a hidden agent and an agent without a name. */
export function decisionAgent(
  resolver: PermissionPartData["resolver"] | null
): DecisionAgent | null {
  if (!resolver || resolver.hidden) return null;
  const agent = resolver.agent_name?.trim() || null;
  const computer = resolver.computer_name?.trim() || null;
  return agent || computer ? { agent, computer } : null;
}

export function permissionCancellationStatus(
  data: Pick<PermissionPartData, "decision" | "resolved_by">
): "canceled" | "timed_out" | null {
  if (data.decision?.trim() !== "canceled") return null;
  return data.resolved_by === "timeout" || data.resolved_by === "provider"
    ? "timed_out"
    : "canceled";
}

function permissionSupportedDecisions(
  raw: Record<string, unknown> | undefined
): string[] | undefined {
  const options = Array.isArray(raw?.options) ? raw.options : [];
  if (options.length === 0) return undefined;
  const decisions: string[] = [];
  const seen = new Set<string>();
  for (const option of options) {
    if (!isRecord(option)) continue;
    const candidate = option.decision ?? option.option_id;
    const decision = typeof candidate === "string" ? candidate.trim() : "";
    if (decision.length > 0 && !seen.has(decision)) {
      seen.add(decision);
      decisions.push(decision);
    }
  }
  return decisions;
}

/** An input that is not an object stays visible under its own name. */
export function toolInputRecord(input: unknown): Record<string, unknown> {
  if (isRecord(input)) return input;
  return input == null ? {} : { input };
}

/** The daemon names only the first file, so a request for more files reads them all. */
function permissionResource(data: PermissionPartData): string {
  const toolCall = data.raw?.tool_call;
  const locations =
    isRecord(toolCall) && Array.isArray(toolCall.locations) ? toolCall.locations : [];
  const paths = locations.flatMap(location =>
    isRecord(location) && typeof location.path === "string" ? [location.path] : []
  );
  return paths.length > 1 ? [...new Set(paths)].join("\n") : (data.resource ?? "");
}

export function toPermissionRequest(data: PermissionPartData): PermissionRequest {
  const raw = data.raw;
  const toolId = typeof raw?.tool_id === "string" ? raw.tool_id.trim() : "";
  return {
    requestId: data.request_id,
    timestamp: data.timestamp,
    ...(toolId ? { toolId } : {}),
    toolName: data.title ?? "unknown",
    toolInput: toolInputRecord(raw?.tool_input),
    action: data.action ?? "",
    resource: permissionResource(data),
    supportedDecisions: permissionSupportedDecisions(raw),
    turnId: data.turn_id,
    toolCallId: data.tool_call_id,
  };
}

/** Shared command → resource subject used by both live docks and receipts. */
export function primaryPermissionSubject(
  permission: Pick<PermissionRequest, "toolInput" | "resource">
): string | null {
  const command = permission.toolInput.command;
  if (typeof command === "string" && command.trim().length > 0) {
    return command.trim();
  }
  const resource = permission.resource.trim();
  return resource.length > 0 ? resource : null;
}

/** The mono subject a decision surface shows — command, resource, or the raw input. */
export function permissionSubject(
  permission: Pick<PermissionRequest, "toolInput" | "resource">
): string | null {
  const primary = primaryPermissionSubject(permission);
  if (primary) return primary;
  if (Object.keys(permission.toolInput).length > 0) {
    try {
      return JSON.stringify(permission.toolInput, null, 2);
    } catch {
      return null;
    }
  }
  return null;
}

/**
 * The decisions a decision surface may offer, in canonical order. An absent or empty
 * advertisement falls back to all four ACP decisions; a non-empty advertisement
 * containing no canonical decisions intentionally renders no decision buttons. An incomplete
 * request offers only its rejections, so no button and no shortcut allows an action that the
 * surface does not show.
 */
export function permissionDecisionOptions(
  permission: Pick<PermissionRequest, "supportedDecisions" | "incomplete">
): PermissionDecision[] {
  const advertised = permission.supportedDecisions ?? [];
  const supported = new Set(advertised.length > 0 ? advertised : ACP_PERMISSION_DECISIONS);
  return PERMISSION_DECISIONS.filter(
    decision =>
      supported.has(decision) && !(permission.incomplete && isAllowPermissionDecision(decision))
  );
}
