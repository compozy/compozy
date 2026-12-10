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
export function executionStatusChip(status: LoopExecutionDisplayStatus): LoopStateChip {
  if (status === "completed") {
    return { ...loopRosterStateChip("succeeded"), state: "succeeded", label: "finished" };
  }
  if (status === "superseded") {
    return { ...loopRosterStateChip("canceled"), state: "canceled", label: "replaced" };
  }
  if (status === "needs_attention") {
    return {
      ...loopRosterStateChip("quarantined"),
      state: "quarantined",
      label: "needs a decision",
    };
  }
  return loopRosterStateChip(status);
}

const FAILURE_WORDS: Record<string, string> = {
  agent_error: "the agent hit an error",
  tool_error: "tool error",
  timeout: "timed out",
  attempt_timeout: "timed out",
  canceled: "canceled",
  model_refusal: "the model refused",
  invalid_output: "invalid output",
  budget_exceeded: "budget exceeded",
  transport: "connection failed",
};

export function executionFailureWords(failureKind: string | null | undefined): string | null {
  const trimmed = failureKind?.trim();
  if (!trimmed) return null;
  return FAILURE_WORDS[trimmed] ?? trimmed.replaceAll("_", " ");
}

export function formatExecutionBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 bytes";
  if (bytes < 1024) return `${bytes} ${bytes === 1 ? "byte" : "bytes"}`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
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

export function executionResultAbsentNote(status: LoopExecutionDisplayStatus): string {
  if (status === "running") return "The result appears here when this attempt finishes.";
  if (status === "queued") return "This attempt hasn't started yet.";
  if (status === "completed") return "This attempt finished without a result.";
  return "This attempt left no result.";
}
