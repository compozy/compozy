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
  | "timestamp"
  | "title"
  | "action"
  | "resource"
  | "turn_id"
  | "tool_call_id"
  | "raw"
>;

/** One permission request as the transcript and the decision surfaces show it. */
export interface PermissionRequest {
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

function permissionToolInput(raw: Record<string, unknown> | undefined): Record<string, unknown> {
  return isRecord(raw?.tool_input) ? raw.tool_input : {};
}

export function toPermissionRequest(data: PermissionPartData): PermissionRequest {
  const raw = data.raw;
  const toolId = typeof raw?.tool_id === "string" ? raw.tool_id.trim() : "";
  return {
    requestId: data.request_id,
    timestamp: data.timestamp,
    ...(toolId ? { toolId } : {}),
    toolName: data.title ?? "unknown",
    toolInput: permissionToolInput(raw),
    action: data.action ?? "",
    resource: data.resource ?? "",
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
 * containing no canonical decisions intentionally renders no decision buttons.
 */
export function permissionDecisionOptions(
  permission: Pick<PermissionRequest, "supportedDecisions">
): PermissionDecision[] {
  if (permission.supportedDecisions == null || permission.supportedDecisions.length === 0) {
    return ACP_PERMISSION_DECISIONS;
  }
  const supported = new Set(permission.supportedDecisions);
  return PERMISSION_DECISIONS.filter(decision => supported.has(decision));
}
