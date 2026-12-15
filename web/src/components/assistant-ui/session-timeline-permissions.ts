// Exact matches travel with their calls. Grouping uses only the recorded part,
// so a later interaction lookup can add attribution without moving the receipt.

import {
  isAgentEventPayload,
  normalizePermissionDecision,
  toPermissionRequest,
} from "@/systems/session/lib/message-parts";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";
import { canonicalCompozyToolName } from "@/systems/session/lib/session-terminal-tools";
import type { CompozyPermissionData } from "@/systems/session/types";

import type {
  SessionGroupReceipt,
  SessionRow,
  SessionWorkApprovals,
} from "./session-timeline-rows";

export interface PermissionPartition {
  /** The flow without the permissions a tool in that same flow now carries. */
  flow: readonly SessionTimelinePart[];
  /** The removed permissions by tool call id, in arrival order. */
  approvals: SessionWorkApprovals;
  /** Flow parts that directly follow a removed permission: prose on either side stays apart. */
  boundaries: ReadonlySet<SessionTimelinePart>;
}

const NO_APPROVALS: SessionWorkApprovals = new Map();
const NO_BOUNDARIES: ReadonlySet<SessionTimelinePart> = new Set();

export function isCompozyPermissionData(value: unknown): value is CompozyPermissionData {
  return isAgentEventPayload(value) && typeof value.request_id === "string";
}

function allowedPermission(part: SessionTimelineDataPart): CompozyPermissionData | null {
  if (part.name !== "data-compozy-permission" || !isCompozyPermissionData(part.data)) return null;
  const decision = normalizePermissionDecision(part.data.decision);
  if (decision !== "allow-once" && decision !== "allow-always") return null;
  return part.data;
}

/**
 * Hosted tools can receive an approval id independent of the provider call id.
 * After exact matches leave the flow, keep these receipts in sequence without
 * guessing a call from proximity or command text. Only use recorded metadata.
 */
export function isGroupReceipt(part: SessionTimelinePart): part is SessionGroupReceipt {
  if (part.kind !== "data") return false;
  const data = allowedPermission(part);
  if (!data) return false;
  if (data.resolved_by === "policy" || data.resolved_by === "rule") return true;
  const { toolId, toolName } = toPermissionRequest(data);
  return canonicalCompozyToolName(toolId ?? toolName).startsWith("compozy__");
}

/**
 * Matches across the whole flow, not by adjacency: the ACP request can arrive before its
 * `tool_call`. Only an exact id match may place a receipt under a particular call.
 */
export function partitionAllowedPermissions(
  parts: readonly SessionTimelinePart[]
): PermissionPartition {
  const tools = new Map<string, SessionTimelineToolPart>();
  for (const part of parts) {
    if (part.kind === "tool" && !tools.has(part.toolCallId)) tools.set(part.toolCallId, part);
  }

  const flow: SessionTimelinePart[] = [];
  const approvals = new Map<string, SessionTimelineDataPart[]>();
  const boundaries = new Set<SessionTimelinePart>();
  let removed = false;
  for (const part of parts) {
    const toolCallId = part.kind === "data" ? allowedPermission(part)?.tool_call_id : undefined;
    const tool = toolCallId?.trim() ? tools.get(toolCallId) : undefined;
    if (
      part.kind === "data" &&
      tool &&
      (!tool.turnId || !part.turnId || tool.turnId === part.turnId)
    ) {
      const held = approvals.get(tool.toolCallId);
      if (held) held.push(part);
      else approvals.set(tool.toolCallId, [part]);
      removed = true;
      continue;
    }
    if (removed) boundaries.add(part);
    removed = false;
    flow.push(part);
  }
  if (approvals.size === 0) {
    return { flow: parts, approvals: NO_APPROVALS, boundaries: NO_BOUNDARIES };
  }
  return { flow, approvals, boundaries };
}

/**
 * Work rows carry the receipts of their calls. The live-tool row shows only the running
 * line, so a call's receipt appears once it stops running and lands in a work row.
 */
export function attachApprovals(rows: SessionRow[], approvals: SessionWorkApprovals): SessionRow[] {
  if (approvals.size === 0) return rows;
  return rows.map(row => {
    if (row.kind !== "work") return row;
    const own = new Map<string, readonly SessionTimelineDataPart[]>();
    for (const entry of row.entries) {
      const held = entry.kind === "tool" ? approvals.get(entry.toolCallId) : undefined;
      if (entry.kind === "tool" && held) own.set(entry.toolCallId, held);
    }
    return own.size > 0 ? { ...row, approvals: own } : row;
  });
}

/** Receipt lines a work row draws when its entries are visible. */
export function approvalCount(approvals: SessionWorkApprovals | undefined): number {
  let count = 0;
  for (const held of approvals?.values() ?? []) count += held.length;
  return count;
}
