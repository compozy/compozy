import * as m from "@compozy/i18n/messages/panels";
// Status and tone normalizers for the visualization block kinds. Wire statuses are free strings;
// each component draws a closed set. An unknown word maps to the calmest member of that set, so
// a newer program never breaks an older host.

import type {
  ActivityLogStatus,
  BranchCommitStatus,
  CheckTrackStatus,
  CriticalPathSpanStatus,
  DagNodeStatus,
  FindingDisposition,
  FindingSeverity,
  FindingsActorStatus,
  LaneChartArcKind,
  RunTransitStatus,
  StageTrackStatus,
  StateGlyphState,
  TickMeterTone,
} from "@compozy/ui";

import type { PanelBlock } from "../types";
import { panelSignalTone } from "./panel-format";

function pick<T extends string>(value: string | undefined, allowed: readonly T[], fallback: T): T {
  const word = (value ?? "").trim().toLowerCase();
  return (allowed as readonly string[]).includes(word) ? (word as T) : fallback;
}

const NEEDS_YOU = new Set(["attention", "needs_you", "needs-you", "waiting_for_input", "blocked"]);
const FAILED = new Set(["failed", "error", "danger", "destructive", "red"]);
const RUNNING = new Set(["running", "working", "active", "in_progress", "integrating"]);
const DONE = new Set(["done", "passed", "success", "complete", "completed", "landed", "merged"]);

function word(value: string | undefined): string {
  return (value ?? "").trim().toLowerCase();
}

/** `stage_track` stage status. */
export function stageStatus(value: string | undefined): StageTrackStatus {
  const status = word(value);
  if (NEEDS_YOU.has(status)) return "attention";
  if (FAILED.has(status)) return "failed";
  if (RUNNING.has(status)) return "running";
  if (DONE.has(status)) return "done";
  return "queued";
}

/** `critical_path` span and `dag` node status. */
export function spanStatus(value: string | undefined): CriticalPathSpanStatus {
  const status = word(value);
  if (NEEDS_YOU.has(status)) return "attention";
  if (FAILED.has(status)) return "failed";
  if (RUNNING.has(status)) return "running";
  if (DONE.has(status)) return "done";
  if (status === "waiting" || status === "delegated") return "waiting";
  return "queued";
}

/** The plain word of a `dag` node or `critical_path` span status. */
export const DAG_STATUS_WORD: Record<DagNodeStatus, typeof m.panels_done> = {
  done: m.panels_done,
  running: m.panels_working,
  waiting: m.panels_waiting,
  attention: m.panels_needs_you,
  failed: m.panels_failed_2,
  queued: m.panels_up_next,
};

/** The glyph of a node status; waiting work reads as delegated. */
export function dagGlyphState(status: DagNodeStatus): StateGlyphState {
  return status === "waiting" ? "delegated" : status;
}

/** `budget_meter` segment tone; a neutral or unknown tone lets the meter pick its own. */
export function tickTone(value: string | undefined): TickMeterTone | undefined {
  const tone = word(value);
  if (tone === "strong" || tone === "mid" || tone === "soft") return tone;
  if (NEEDS_YOU.has(tone) || tone === "attn" || tone === "warning") return "attention";
  if (FAILED.has(tone)) return "destructive";
  return undefined;
}

/** `activity_log` entry status; a missing status reads as finished. */
export function activityStatus(value: string | undefined): ActivityLogStatus {
  const status = word(value);
  if (NEEDS_YOU.has(status)) return "attention";
  if (FAILED.has(status)) return "failed";
  if (RUNNING.has(status)) return "running";
  return "done";
}

/** `lanes` arc kind: a send-back returns work, everything else hands it forward. */
export function arcKind(value: string | undefined): LaneChartArcKind {
  const kind = word(value);
  return kind === "return" || kind === "send_back" || kind === "sendback" ? "return" : "handoff";
}

/** `branch_graph` commit status. */
export function commitStatus(value: string | undefined): BranchCommitStatus {
  const status = word(value);
  if (status === "conflict") return "conflict";
  if (FAILED.has(status)) return "failed";
  if (DONE.has(status)) return "landed";
  return "integrating";
}

/** `conflict_matrix` column status: only running and done draw. */
export function columnStatus(value: string | undefined): "running" | "done" | undefined {
  const status = word(value);
  if (RUNNING.has(status)) return "running";
  if (DONE.has(status)) return "done";
  return undefined;
}

export function findingSeverity(value: string | undefined): FindingSeverity {
  const severity = word(value);
  if (severity === "blocker" || severity === "must_fix" || severity === "must-fix") {
    return "blocker";
  }
  if (severity === "deferred" || severity === "later") return "deferred";
  return "nit";
}

export function findingDisposition(value: string | undefined): FindingDisposition {
  return pick(
    word(value).replace("-", "_"),
    ["open", "sent_back", "fixed", "verified"] as const,
    "open"
  );
}

export function actorStatus(value: string | undefined): FindingsActorStatus {
  const status = word(value);
  if (FAILED.has(status)) return "failed";
  if (DONE.has(status)) return "done";
  return "running";
}

export function checkStatus(value: string | undefined): CheckTrackStatus {
  const status = word(value);
  if (status === "skipped" || status === "cancelled" || status === "neutral") return "skipped";
  if (FAILED.has(status)) return "failed";
  if (RUNNING.has(status)) return "running";
  if (DONE.has(status)) return "passed";
  return "pending";
}

export function transitStatus(value: string | undefined): RunTransitStatus {
  const status = word(value);
  if (FAILED.has(status)) return "failed";
  if (DONE.has(status)) return "done";
  if (NEEDS_YOU.has(status) || status === "waiting") return "waiting";
  return "running";
}

/** The glyph of a notice card: its `status` when set, else its `tone`. */
export function panelNoticeGlyph(block: PanelBlock): StateGlyphState {
  switch (block.status) {
    case "running":
    case "working":
      return "running";
    case "done":
      return "done";
    case "failed":
      return "failed";
    case "attention":
      return "attention";
    case "idle":
    case "waiting":
      return "idle";
  }
  const signal = panelSignalTone(block.tone);
  if (signal === "attention") return "attention";
  if (signal === "danger") return "failed";
  return "running";
}
