// Exact matches travel with their calls. Grouping uses only the recorded part,
// so a later interaction lookup can add attribution without moving the receipt.

import {
  type CompozyPermissionData,
  isAgentEventPayload,
  isAllowPermissionDecision,
  normalizePermissionDecision,
  toPermissionRequest,
} from "@compozy/client-core";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";
import { canonicalCompozyToolName } from "@/systems/session/lib/session-terminal-tools";

import type { SessionGroupReceipt, SessionRow } from "./session-timeline-rows";

export interface PermissionPartition {
  /** The flow without the permissions a tool in that same flow now carries. */
  flow: readonly SessionTimelinePart[];
  /** The removed permissions by tool call id, in arrival order. */
  approvals: ReadonlyMap<SessionTimelineToolPart, readonly SessionTimelineDataPart[]>;
  audits: ReadonlyMap<string | undefined, readonly SessionTimelineDataPart[]>;
  /** Flow parts that directly follow a removed permission: prose on either side stays apart. */
  boundaries: ReadonlySet<SessionTimelinePart>;
  /** Flow parts that directly follow a removed operator-approved permission (keeps mark boundaries). */
  operatorBoundaries: ReadonlySet<SessionTimelinePart>;
  /** True when a removed operator-approved permission sat after the last remaining flow part. */
  trailingOperatorBoundary: boolean;
}

export function isCompozyPermissionData(value: unknown): value is CompozyPermissionData {
  return isAgentEventPayload(value) && typeof value.request_id === "string";
}

function allowedPermission(part: SessionTimelineDataPart): CompozyPermissionData | null {
  if (part.name !== "data-compozy-permission" || !isCompozyPermissionData(part.data)) return null;
  const decision = normalizePermissionDecision(part.data.decision);
  if (decision === null || !isAllowPermissionDecision(decision)) return null;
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

function findMatchingTool(
  tools: ReadonlyMap<string, SessionTimelineToolPart[]>,
  data: CompozyPermissionData,
  turn: string | undefined
): SessionTimelineToolPart | undefined {
  const id = data.provider_tool_call_id?.trim() || data.tool_call_id?.trim();
  if (!id) return undefined;
  const candidates = tools.get(id) ?? [];
  return (
    candidates.find(call => turn && call.turnId === turn) ??
    (candidates.length === 1 && (!turn || !candidates[0]?.turnId) ? candidates[0] : undefined)
  );
}

/**
 * Matches across the whole flow, not by adjacency: the ACP request can arrive before its
 * `tool_call`. Only an exact id match may place a receipt under a particular call.
 */
export function partitionAllowedPermissions(
  parts: readonly SessionTimelinePart[]
): PermissionPartition {
  const tools = new Map<string, SessionTimelineToolPart[]>();
  for (const part of parts) {
    if (part.kind !== "tool") continue;
    const calls = tools.get(part.toolCallId) ?? [];
    calls.push(part);
    tools.set(part.toolCallId, calls);
  }
  const flow: SessionTimelinePart[] = [];
  const approvals = new Map<SessionTimelineToolPart, SessionTimelineDataPart[]>();
  const audits = new Map<string | undefined, SessionTimelineDataPart[]>();
  const boundaries = new Set<SessionTimelinePart>();
  const operatorBoundaries = new Set<SessionTimelinePart>();
  let removed = false;
  let removedOperator = false;
  for (const part of parts) {
    if (part.kind === "data") {
      const data = allowedPermission(part);
      if (data) {
        const turn = part.turnId ?? data.turn_id;
        const tool = findMatchingTool(tools, data, turn);
        if (tool) {
          const held = approvals.get(tool) ?? [];
          held.push(part);
          approvals.set(tool, held);
          removed = true;
          if (!isAutomaticApproval(part)) removedOperator = true;
          continue;
        }
        if (isAutomaticApproval(part)) {
          const held = audits.get(turn) ?? [];
          held.push(part);
          audits.set(turn, held);
          removed = true;
          continue;
        }
      }
    }
    if (removed) boundaries.add(part);
    if (removedOperator) operatorBoundaries.add(part);
    removed = false;
    removedOperator = false;
    flow.push(part);
  }
  return {
    flow,
    approvals,
    audits,
    boundaries,
    operatorBoundaries,
    trailingOperatorBoundary: removedOperator,
  };
}

export function isAutomaticApproval(part: SessionTimelineDataPart) {
  const actor = allowedPermission(part)?.resolved_by;
  return actor === "policy" || actor === "rule";
}

function lastIndexOf<T>(items: readonly T[], match: (item: T) => boolean): number {
  for (let index = items.length - 1; index >= 0; index -= 1) {
    if (match(items[index]!)) return index;
  }
  return -1;
}

export function attachApprovals(rows: SessionRow[], partition: PermissionPartition): SessionRow[] {
  const { approvals, audits } = partition;
  const result = rows.map((row, index): SessionRow => {
    if (
      row.kind === "data" &&
      row.part.name === "data-compozy-permission" &&
      isCompozyPermissionData(row.part.data)
    ) {
      const previous = rows[index - 1];
      const data = row.part.data;
      const call =
        previous?.kind === "work" && !previous.summary ? previous.entries.at(-1) : undefined;
      const id = data.provider_tool_call_id?.trim() || data.tool_call_id?.trim();
      const matchesCall =
        call?.kind === "tool" &&
        call.turnId === row.turnId &&
        Boolean(id) &&
        call.toolCallId === id;
      if (matchesCall) return { ...row, pairedPermission: true };
    }
    if (row.kind !== "work") return row;
    const own = new Map<string, readonly SessionTimelineDataPart[]>();
    for (const part of row.entries) {
      if (part.kind !== "tool") continue;
      const held = approvals.get(part);
      if (held) own.set(part.toolCallId, held);
    }
    return own.size ? { ...row, approvals: own } : row;
  });
  for (const [turnId, audit] of audits) {
    const index = lastIndexOf(result, row => row.kind === "work" && row.turnId === turnId);
    const owner = result[index];
    if (owner?.kind === "work") {
      result[index] = { ...owner, audit };
    } else {
      const id = "permissions:" + audit[0]!.id;
      const last = lastIndexOf(result, row => row.turnId === turnId);
      result.splice(last < 0 ? result.length : last + 1, 0, {
        kind: "work",
        id,
        groupId: id,
        turnId,
        timestamp: audit[0]!.timestamp,
        entries: [],
        audit,
        summary: null,
        active: false,
        expanded: false,
      });
    }
  }
  return result;
}

function rowContainsAnyPart(row: SessionRow, targets: ReadonlySet<SessionTimelinePart>): boolean {
  switch (row.kind) {
    case "work":
    case "live-tool":
      return row.entries.some(entry => targets.has(entry));
    case "text":
    case "data":
    case "reasoning":
    case "subagents":
      return row.parts.some(part => targets.has(part));
    case "session-message":
    case "component":
      return targets.has(row.part);
    case "working":
    case "turn-fold":
    case "changed-files":
      return false;
  }
}

export interface EffectiveOperatorBoundaries {
  parts: ReadonlySet<SessionTimelinePart>;
  trailing: boolean;
}

const NO_EFFECTIVE_OPERATOR_BOUNDARIES: EffectiveOperatorBoundaries = {
  parts: new Set(),
  trailing: false,
};

/**
 * Propagates removed operator-approved permission boundaries across parts removed by later
 * partitions (such as moved components) and invisible progress ticks onto the surviving flow.
 */
export function effectiveOperatorPermissionBoundaries(
  partition: PermissionPartition,
  survivingFlow: readonly SessionTimelinePart[],
  isInvisible: (part: SessionTimelinePart) => boolean
): EffectiveOperatorBoundaries {
  if (partition.operatorBoundaries.size === 0 && !partition.trailingOperatorBoundary) {
    return NO_EFFECTIVE_OPERATOR_BOUNDARIES;
  }
  const surviving = new Set(survivingFlow);
  const parts = new Set<SessionTimelinePart>();
  let pending = false;
  for (const part of partition.flow) {
    if (partition.operatorBoundaries.has(part)) pending = true;
    if (!pending || !surviving.has(part) || isInvisible(part)) continue;
    parts.add(part);
    pending = false;
  }
  return {
    parts,
    trailing: partition.trailingOperatorBoundary || pending,
  };
}

export interface OperatorPermissionBoundaryPositions {
  beforeRowIds: ReadonlySet<string>;
  trailing: boolean;
}

const NO_OPERATOR_BOUNDARIES: OperatorPermissionBoundaryPositions = {
  beforeRowIds: new Set(),
  trailing: false,
};

/**
 * Maps propagated operator-approved permission boundaries onto the derived row IDs that contain
 * those boundary parts so mark boundaries stay at the permission's original position.
 */
export function operatorPermissionBoundaryPositions(
  rows: readonly SessionRow[],
  effective: EffectiveOperatorBoundaries
): OperatorPermissionBoundaryPositions {
  if (effective.parts.size === 0 && !effective.trailing) {
    return NO_OPERATOR_BOUNDARIES;
  }
  const beforeRowIds = new Set<string>();
  for (const row of rows) {
    if (rowContainsAnyPart(row, effective.parts)) beforeRowIds.add(row.id);
  }
  return {
    beforeRowIds,
    trailing: effective.trailing,
  };
}
