import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { localeFormatter, type PillTone } from "@compozy/ui";

import type { AgentInstanceCheckIn, AgentInstanceReadStatus, UnsatisfiedRead } from "../types";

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
const BLOCKED_REASON = (locale: Locale): Record<string, string> => ({
  get check_in_write_not_allowed() {
    return m.agent_editors_not_allowed_in_check_ins({}, { locale });
  },
  get check_in_write_needs_approval() {
    return m.agent_editors_would_need_your_approval({}, { locale });
  },
  get check_in_tool_not_writable() {
    return m.agent_editors_not_available_in_check_ins({}, { locale });
  },
  get check_in_tool_budget_exhausted() {
    return m.agent_editors_tool_limit_reached({}, { locale });
  },
});

const UNSATISFIED_READ_REASON = (locale: Locale): Record<string, string> => ({
  get expected_args_mismatch() {
    return m.agent_editors_read_did_not_match_the_expected_arguments({}, { locale });
  },
  get coverage_incomplete() {
    return m.agent_editors_read_returned_partial_or_incomplete_results({}, { locale });
  },
  get read_access_required() {
    return m.agent_editors_call_was_a_change_not_a_read({}, { locale });
  },
  get missing_call() {
    return m.agent_editors_required_read_tool_was_not_called({}, { locale });
  },
  get not_called() {
    return m.agent_editors_required_read_tool_was_not_called({}, { locale });
  },
  get tool_error() {
    return m.agent_editors_tool_call_returned_an_error({}, { locale });
  },
  get call_incomplete() {
    return m.agent_editors_tool_did_not_finish_the_call({}, { locale });
  },
  get call_failed() {
    return m.agent_editors_tool_call_returned_an_error({}, { locale });
  },
  get call_denied() {
    return m.agent_editors_tool_call_was_blocked_by_permissions({}, { locale });
  },
  get permission_denied() {
    return m.agent_editors_tool_call_was_blocked_by_permissions({}, { locale });
  },
});

export type ReadStatusDisplayKind = AgentInstanceReadStatus | "briefing";

const READ_STATUS_META = (
  locale: Locale
): Record<ReadStatusDisplayKind, { label: string; tone: PillTone }> => ({
  ok: {
    get label() {
      return m.agent_editors_verified_clean({}, { locale });
    },
    tone: "success",
  },
  briefing: {
    get label() {
      return m.agent_editors_briefing_sent({}, { locale });
    },
    tone: "info",
  },
  incomplete_read: {
    get label() {
      return m.agent_editors_incomplete_read({}, { locale });
    },
    tone: "warning",
  },
  failed: {
    get label() {
      return m.agent_editors_tool_error({}, { locale });
    },
    tone: "destructive",
  },
  skipped: {
    get label() {
      return m.agent_editors_skipped({}, { locale });
    },
    tone: "neutral",
  },
});

export function blockedReason(code: string | undefined, locale: Locale = getLocale()) {
  return BLOCKED_REASON(locale)[code ?? ""] ?? m.agent_editors_blocked({}, { locale });
}

export function readStatusMeta(
  status: string | null | undefined,
  locale: Locale = getLocale()
): { label: string; tone: PillTone } | null {
  if (!status) return null;
  return Object.hasOwn(READ_STATUS_META(locale), status)
    ? READ_STATUS_META(locale)[status as ReadStatusDisplayKind]
    : null;
}

export function unsatisfiedReadReasonLabel(
  reason: string | undefined,
  locale: Locale = getLocale()
): string {
  const code = reason?.trim() ?? "";
  if (!code) return m.agent_editors_read_could_not_be_verified({}, { locale });
  if (Object.hasOwn(UNSATISFIED_READ_REASON(locale), code)) {
    return UNSATISFIED_READ_REASON(locale)[code]!;
  }
  return code.replace(/_/g, " ");
}

/** One read that the check could not complete. Equal failures of one tool share a row. */
export interface UnsatisfiedReadRow {
  key: string;
  /** The tool in words for an observed read, or the ID that the author declared. */
  name: string;
  server?: string;
  reason: string;
  /** The machine code, only for a declared read: its author fixes the rule by this code. */
  code?: string;
}

export function unsatisfiedReadRows(
  reads: readonly UnsatisfiedRead[],
  locale: Locale = getLocale()
): UnsatisfiedReadRow[] {
  const rows = new Map<string, UnsatisfiedReadRow>();
  for (const read of reads) {
    const key = `${read.read_id}:${read.reason}`;
    if (rows.has(key)) continue;
    const reason = unsatisfiedReadReasonLabel(read.reason, locale);
    rows.set(
      key,
      read.observed
        ? { key, name: toolTitle(read.read_id), server: toolServer(read.read_id), reason }
        : { key, name: read.read_id, reason, code: read.reason }
    );
  }
  return Array.from(rows.values());
}

/** A check without declared reads fails on the calls that it made, so its text names the sources. */
export function isObservedFailure(reads: readonly UnsatisfiedRead[]): boolean {
  return reads.length > 0 && reads.every(read => read.observed);
}

const SOURCES = localeFormatter(Intl.ListFormat, { type: "conjunction" });

/** The sources that did not answer, in words and once each. Empty for a declared read. */
export function unreadSources(
  reads: readonly UnsatisfiedRead[],
  locale: Locale = getLocale()
): string {
  if (!isObservedFailure(reads)) return "";
  const names = new Set(reads.map(read => toolServer(read.read_id) ?? toolTitle(read.read_id)));
  return SOURCES(locale).format(names);
}

export function toolCallSummaryHasErrors(summary: CheckInToolSummary | null | undefined): boolean {
  return (summary?.errors ?? 0) > 0;
}

/**
 * "Check-in used N tools · M changes · E failed · K blocked"; `null` when it used none, so the line hides.
 * Changes count writes that may have changed something too.
 */
export function toolCallLine(
  summary: CheckInToolSummary | null | undefined,
  locale: Locale = getLocale()
) {
  if (!summary || summary.total <= 0) return null;
  const changes = summary.writes_done + summary.writes_maybe;
  const errors = summary.errors ?? 0;
  return [
    (summary.total === 1 ? m.agent_editors_used_tools_one : m.agent_editors_used_tools_many)(
      {
        count: summary.total.toLocaleString(locale),
      },
      { locale }
    ),
    changes > 0
      ? (changes === 1 ? m.agent_editors_tools_changes_one : m.agent_editors_tools_changes_many)(
          {
            count: changes.toLocaleString(locale),
          },
          { locale }
        )
      : "",
    errors > 0 ? m.agent_editors_errors_failed({ errors }, { locale }) : "",
    summary.denied > 0
      ? m.agent_editors_denied_blocked({ denied: summary.denied }, { locale })
      : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

const UNFINISHED_OUTCOMES = new Set(["cancelled", "unknown", "running"]);

/** The rule of the daemon: an allowed read that never gave its result is a failed read. */
function callFailed(call: CheckInToolCall): boolean {
  if (call.decision === "denied") return false;
  return (
    call.outcome === "error" || (call.access === "read" && UNFINISHED_OUTCOMES.has(call.outcome))
  );
}

/** The same counts, read from an occurrence's rows; like the daemon, only allowed writes are changes. */
export function summarizeToolCalls(calls: readonly CheckInToolCall[]): CheckInToolSummary {
  const writes = calls.filter(call => call.access === "write" && call.decision === "allowed");
  return {
    total: calls.length,
    writes_done: writes.filter(call => call.effect === "done").length,
    writes_maybe: writes.filter(call => call.effect === "maybe").length,
    denied: calls.filter(call => call.decision === "denied").length,
    errors: calls.filter(callFailed).length,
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

/** `mcp__server__tool` names its server; a built-in tool has none. */
function toolServer(id: string) {
  const parts = id.split("__");
  return parts[0] === "mcp" && parts.length > 2 ? parts[1] : undefined;
}

/** `mcp__server__tool` and `compozy__tool` read as their tool name, spaced. */
function toolTitle(id: string) {
  const name = id.split("__").at(-1) ?? id;
  return name.replace(/_/g, " ");
}

export function checkInDurationLabel(ms: number) {
  if (!ms || ms < 0) return undefined;
  return ms < 1000
    ? `${ms} ms`
    : `${(ms / 1000).toLocaleString(getLocale(), { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} s`;
}

export function toolCallRows(
  calls: readonly CheckInToolCall[],
  locale: Locale = getLocale()
): ToolCallRowView[] {
  return calls.map(call => {
    const allowed = call.decision !== "denied";
    const outcome = call.outcome || (allowed ? "ok" : "denied");
    const failed = callFailed(call);
    return {
      key: String(call.seq),
      title: toolTitle(call.tool_id),
      server: call.mcp_server || undefined,
      access: call.access === "write" ? "Change" : "Read",
      allowed,
      decision: allowed
        ? m.agent_editors_allowed({}, { locale })
        : blockedReason(call.deny_reason, locale),
      outcome,
      failed,
      errorCode: call.error_code?.trim() || (failed && outcome !== "error" ? outcome : undefined),
      matchedReadIds: Array.isArray(call.matched_read_ids) ? call.matched_read_ids : [],
      effect:
        call.effect === "maybe" ? m.agent_editors_may_have_changed({}, { locale }) : undefined,
      duration: checkInDurationLabel(call.duration_ms),
    };
  });
}

/** `tools_status` an occurrence ran with, in words; tools that ran normally say nothing. */
export function toolsStatusLabel(status: string | null | undefined, locale: Locale = getLocale()) {
  if (status === "disabled") return m.agent_editors_tools_off({}, { locale });
  if (status === "unavailable") return m.agent_editors_tools_unavailable({}, { locale });
  return null;
}
