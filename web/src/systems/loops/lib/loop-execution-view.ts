import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopExecution } from "../types";
import { type LoopStateChip, loopRosterStateChip } from "./loop-run-state-copy";

/**
 * Display status of one Loop execution attempt.
 *
 * `superseded` is derived when another execution points to this one via
 * `previous_execution_id` (or if the wire explicitly carries `"superseded"`).
 */
export type LoopExecutionDisplayStatus =
  | "queued"
  | "running"
  | "completed"
  | "failed"
  | "canceled"
  | "superseded"
  | "needs_attention";

/** Maps each execution id to the replacement attempt that superseded it. */
export function buildSupersededByMap(
  executions: readonly Pick<LoopExecution, "id" | "attempt" | "previous_execution_id">[]
): Map<string, { id: string; attempt: number }> {
  const replacedBy = new Map<string, { id: string; attempt: number }>();
  for (const execution of executions) {
    const previousId = execution.previous_execution_id?.trim();
    if (!previousId) continue;
    replacedBy.set(previousId, { id: execution.id, attempt: execution.attempt });
  }
  return replacedBy;
}

export function executionDisplayStatus(
  status: string,
  isSuperseded: boolean
): LoopExecutionDisplayStatus {
  if (isSuperseded || status === "superseded") return "superseded";
  switch (status) {
    case "queued":
      return "queued";
    case "claimed":
    case "starting":
    case "running":
      return "running";
    case "completed":
      return "completed";
    case "failed":
      return "failed";
    case "canceled":
      return "canceled";
    case "needs_attention":
      return "needs_attention";
    default:
      return "running";
  }
}

/**
 * Status copy (`_uiux.md` S5):
 * - `completed` -> `"finished"` (distinct from node verdict `"succeeded"`)
 * - `superseded` -> `"replaced"`
 */
export function executionStatusChip(
  status: LoopExecutionDisplayStatus,
  locale = getLocale()
): LoopStateChip {
  if (status === "completed") {
    return {
      ...loopRosterStateChip("succeeded", locale),
      state: "succeeded",
      label: m.loops_finished_2({}, { locale }),
    };
  }
  if (status === "superseded") {
    return {
      ...loopRosterStateChip("canceled", locale),
      state: "canceled",
      label: m.loops_replaced({}, { locale }),
    };
  }
  if (status === "needs_attention") {
    return {
      ...loopRosterStateChip("quarantined", locale),
      state: "quarantined",
      label: m.loops_needs_a_decision({}, { locale }),
    };
  }
  return loopRosterStateChip(status, locale);
}

const failureWordsForLocale = (locale = getLocale()): Record<string, string> => ({
  agent_error: m.loops_the_agent_hit_an_error({}, { locale }),
  tool_error: m.loops_tool_error({}, { locale }),
  timeout: m.loops_timed_out({}, { locale }),
  attempt_timeout: m.loops_timed_out({}, { locale }),
  canceled: "canceled",
  model_refusal: m.loops_the_model_refused({}, { locale }),
  invalid_output: m.loops_invalid_output({}, { locale }),
  budget_exceeded: m.loops_budget_exceeded({}, { locale }),
  transport: m.loops_connection_failed({}, { locale }),
});

export function executionFailureWords(
  failureKind: string | null | undefined,
  locale = getLocale()
): string | null {
  const trimmed = failureKind?.trim();
  if (!trimmed) return null;
  return failureWordsForLocale(locale)[trimmed] ?? trimmed.replaceAll("_", " ");
}

export function formatExecutionBytes(bytes: number, locale = getLocale()): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 bytes";
  if (bytes < 1024) return `${bytes} ${bytes === 1 ? "byte" : "bytes"}`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })} MB`;
}

export function executionResultFileName(stepName: string, attempt: number, isJson = false): string {
  const slug =
    stepName
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "") || "step";
  return `${slug}-attempt-${attempt}.${isJson ? "json" : "txt"}`;
}

/** Detects clean JSON for syntax highlighting on complete short results. */
export function executionResultLanguage(text: string, complete: boolean): "json" | "text" {
  if (!complete) return "text";
  const trimmed = text.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) return "text";
  try {
    JSON.parse(trimmed);
    return "json";
  } catch {
    return "text";
  }
}

export function executionResultAbsentNote(
  status: LoopExecutionDisplayStatus,
  locale = getLocale()
): string {
  if (status === "running")
    return m.loops_the_result_appears_here_when_this_attempt_finishes({}, { locale });
  if (status === "queued") return m.loops_this_attempt_hasnt_started_yet({}, { locale });
  if (status === "completed") return m.loops_this_attempt_finished_without_a_result({}, { locale });
  return m.loops_this_attempt_left_no_result({}, { locale });
}
