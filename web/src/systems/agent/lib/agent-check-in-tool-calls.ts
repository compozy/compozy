import type { PillTone } from "@compozy/ui";

import type { AgentInstanceCheckIn, AgentInstanceReadStatus } from "../types";

/** One audited tool call of a check-in, as `GET …/check-ins` or `GET …/occurrences/{id}` returns it. */
export type CheckInToolCall = AgentInstanceCheckIn["tool_calls"][number];

/** The projected per-report counts (`tool_calls` on a report read). */
export interface CheckInToolSummary {
  total: number;
  writes_done: number;
  writes_maybe: number;
  denied: number;
  errors?: number;
}

/** Plain words for each closed deny code; anything else reads as blocked. */
const BLOCKED_REASON: Record<string, string> = {
  check_in_write_not_allowed: "Not allowed in check-ins",
  check_in_write_needs_approval: "Would need your approval",
  check_in_tool_not_writable: "Not available in check-ins",
  check_in_tool_budget_exhausted: "Tool limit reached",
};

const UNSATISFIED_READ_REASON: Record<string, string> = {
  expected_args_mismatch: "Read did not match the expected arguments",
  coverage_incomplete: "Read returned partial or incomplete results",
  read_access_required: "Call was a change, not a read",
  missing_call: "Required read tool was not called",
  not_called: "Required read tool was not called",
  tool_error: "Tool call returned an error",
  call_failed: "Tool call returned an error",
  call_denied: "Tool call was blocked by permissions",
  permission_denied: "Tool call was blocked by permissions",
};

export type ReadStatusDisplayKind = AgentInstanceReadStatus | "briefing";

const READ_STATUS_META: Record<ReadStatusDisplayKind, { label: string; tone: PillTone }> = {
  ok: { label: "Verified clean", tone: "success" },
  briefing: { label: "Briefing sent", tone: "info" },
  incomplete_read: { label: "Incomplete read", tone: "warning" },
  failed: { label: "Tool error", tone: "destructive" },
  skipped: { label: "Skipped", tone: "neutral" },
};

export function blockedReason(code: string | undefined) {
  return BLOCKED_REASON[code ?? ""] ?? "Blocked";
}

export function readStatusMeta(
  status: string | null | undefined
): { label: string; tone: PillTone } | null {
  if (!status) return null;
  return Object.hasOwn(READ_STATUS_META, status)
    ? READ_STATUS_META[status as ReadStatusDisplayKind]
    : null;
}

export function unsatisfiedReadReasonLabel(reason: string | undefined): string {
  const code = reason?.trim() ?? "";
  if (!code) return "Read could not be verified";
  if (Object.hasOwn(UNSATISFIED_READ_REASON, code)) {
    return UNSATISFIED_READ_REASON[code]!;
  }
  return code.replace(/_/g, " ");
}

export function toolCallSummaryHasErrors(summary: CheckInToolSummary | null | undefined): boolean {
  return (summary?.errors ?? 0) > 0;
}

function plural(count: number, one: string, many: string) {
  return `${count} ${count === 1 ? one : many}`;
}

/**
 * "Check-in used N tools · M changes · E failed · K blocked"; `null` when it used none, so the line hides.
 * Changes count writes that may have changed something too.
 */
export function toolCallLine(summary: CheckInToolSummary | null | undefined) {
  if (!summary || summary.total <= 0) return null;
  const changes = summary.writes_done + summary.writes_maybe;
  const errors = summary.errors ?? 0;
  return [
    `Check-in used ${plural(summary.total, "tool", "tools")}`,
    changes > 0 ? plural(changes, "change", "changes") : "",
    errors > 0 ? `${errors} failed` : "",
    summary.denied > 0 ? `${summary.denied} blocked` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The same counts, read from an occurrence's rows; like the daemon, only allowed writes are changes. */
export function summarizeToolCalls(calls: readonly CheckInToolCall[]): CheckInToolSummary {
  const writes = calls.filter(call => call.access === "write" && call.decision === "allowed");
  return {
    total: calls.length,
    writes_done: writes.filter(call => call.effect === "done").length,
    writes_maybe: writes.filter(call => call.effect === "maybe").length,
    denied: calls.filter(call => call.decision === "denied").length,
    errors: calls.filter(call => call.decision === "allowed" && call.outcome === "error").length,
  };
}

export interface ToolCallRowView {
  key: string;
  title: string;
  server?: string;
  access: "Read" | "Change";
  allowed: boolean;
  /** "Allowed", or the blocked reason in plain words. */
  decision: string;
  /** Execution outcome returned by the tool gateway (`ok`, `error`, `denied`, ...). */
  outcome: string;
  /** True when an allowed call failed during execution. */
  failed: boolean;
  /** Machine error code when `failed` is true. */
  errorCode?: string;
  /** Required-read rule IDs satisfied by this call's raw arguments. */
  matchedReadIds: readonly string[];
  /** Set when a change may or may not have landed. */
  effect?: string;
  duration?: string;
}

/** `mcp__server__tool` and `compozy__tool` read as their tool name, spaced. */
function toolTitle(id: string) {
  const name = id.split("__").at(-1) ?? id;
  return name.replace(/_/g, " ");
}

function durationLabel(ms: number) {
  if (!ms || ms < 0) return undefined;
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}

export function toolCallRows(calls: readonly CheckInToolCall[]): ToolCallRowView[] {
  return calls.map(call => {
    const allowed = call.decision !== "denied";
    const outcome = call.outcome || (allowed ? "ok" : "denied");
    const failed = allowed && outcome === "error";
    return {
      key: String(call.seq),
      title: toolTitle(call.tool_id),
      server: call.mcp_server || undefined,
      access: call.access === "write" ? "Change" : "Read",
      allowed,
      decision: allowed ? "Allowed" : blockedReason(call.deny_reason),
      outcome,
      failed,
      errorCode: call.error_code?.trim() || undefined,
      matchedReadIds: Array.isArray(call.matched_read_ids) ? call.matched_read_ids : [],
      effect: call.effect === "maybe" ? "May have changed" : undefined,
      duration: durationLabel(call.duration_ms),
    };
  });
}

/** `tools_status` an occurrence ran with, in words; tools that ran normally say nothing. */
export function toolsStatusLabel(status: string | null | undefined) {
  if (status === "disabled") return "Tools off";
  if (status === "unavailable") return "Tools unavailable";
  return null;
}
