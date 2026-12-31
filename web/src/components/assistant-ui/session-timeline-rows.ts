// The rows the transcript projection derives (`deriveSessionRows`). Kept apart
// from the derivation so each row kind's shape reads in one place.

import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineReasoningPart,
  SessionTimelineTextPart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";

import type { SessionToolGroupSummary } from "./session-timeline-summary";

/** Why a turn ended the way it did; the fold layer derives it from stop markers and failures. */
export type SessionTurnFoldCause =
  | "settled"
  | "stopped"
  | "session_stopped"
  | "steer_fallback"
  | "failed";

export type SessionRow =
  | SessionTextRow
  | SessionReasoningRow
  | SessionDataRow
  | SessionWorkingRow
  | SessionWorkRow
  | SessionLiveToolRow
  | SessionTurnFoldRow
  | SessionChangedFilesRow
  | SessionSubagentRow
  | SessionSentMessageRow
  | SessionComponentRow;

interface SessionBaseRow {
  id: string;
  turnId?: string;
  timestamp?: string;
}

export interface SessionTextRow extends SessionBaseRow {
  kind: "text";
  part: SessionTimelineTextPart;
  parts: SessionTimelineTextPart[];
}

export interface SessionReasoningRow extends SessionBaseRow {
  kind: "reasoning";
  /** The consecutive reasoning parts folded into this row, in order. */
  parts: SessionTimelineReasoningPart[];
  /** Grouped reasoning text (parts joined by a blank line), rendered as markdown. */
  text: string;
  /** How many reasoning updates this row groups (>= 1). */
  updateCount: number;
  /** True while any grouped part is still streaming; drives the live shimmer. */
  streaming: boolean;
}

export interface SessionDataRow extends SessionBaseRow {
  pairedPermission?: boolean;
  kind: "data";
  /** First clustered part — the render anchor for every data payload. */
  part: SessionTimelineDataPart;
  /** Consecutive same-kind marker parts folded into this row, in order (>= 1). */
  parts: SessionTimelineDataPart[];
  /** How many same-kind events this row clusters; drives the "×N" marker count. */
  count: number;
}

export interface SessionWorkingRow extends SessionBaseRow {
  kind: "working";
  startedAt?: number;
}

/** An allowed receipt with no provider call id match is a peer of the calls in the group. */
export type SessionGroupReceipt = SessionTimelineDataPart & { name: "data-compozy-permission" };

export type SessionWorkEntry =
  | SessionTimelineToolPart
  | SessionTimelineReasoningPart
  | SessionGroupReceipt;

/** Allowed permission parts by the tool call they approved, in arrival order. */
export type SessionWorkApprovals = ReadonlyMap<string, readonly SessionTimelineDataPart[]>;

/** Tool-origin component parts by the tool call they render, in arrival order. */
export type SessionWorkComponents = ReadonlyMap<string, readonly SessionTimelineDataPart[]>;

/** Ordered activity with an optional compact disclosure; terminal calls stay inline. */
export interface SessionWorkRow extends SessionBaseRow {
  kind: "work";
  groupId: string;
  /** Original reasoning, tool and receipt parts in chronological order. */
  entries: SessionWorkEntry[];
  /** Receipts of this row's calls; persisted parts stay as they are. */
  approvals?: SessionWorkApprovals;
  audit?: readonly SessionTimelineDataPart[];
  /** Cards of this row's calls, drawn under each tool row. A summary row never carries them. */
  components?: SessionWorkComponents;
  /** Non-null when the run rests as a collapsed semantic summary line. */
  summary: SessionToolGroupSummary | null;
  expanded: boolean;
  /** True for the completed-tools group of the live turn (ADR-006 rule 1). */
  active: boolean;
}

/**
 * The one live tool row of the active turn (ADR-006): the calls still running
 * right now. One call reads "Running {tool} — {preview}"; several read
 * "Running N tools…" and expand to the in-flight list. A subagent is never a
 * live tool row: its card replaces the call.
 */
export interface SessionLiveToolRow extends SessionBaseRow {
  kind: "live-tool";
  /** Running calls, in order; length is the honest parallel count. */
  entries: SessionTimelineToolPart[];
  /** Parallel rows expand to list the in-flight calls. */
  expanded: boolean;
}

/** A subagent card or same-turn group (S1, S2); state lives in the roster, native inner parts nest (S8). */
export interface SessionSubagentRow extends SessionBaseRow {
  kind: "subagents";
  parts: SessionTimelineDataPart[];
  /** Subagent ids in delegation order. */
  subagentIds: string[];
  /** A member is live in the roster: the row never folds (UT-W04). */
  live: boolean;
  /** Group disclosure state (`subagent-group:<first id>`). */
  expanded: boolean;
  nested: ReadonlyMap<string, readonly SessionTimelinePart[]>;
}

export interface SessionTurnFoldRow extends SessionBaseRow {
  kind: "turn-fold";
  label: string;
  durationMs: number;
  /** Why the turn ended the way it did; drives the label, the tone, and whether it can collapse. */
  cause: SessionTurnFoldCause;
  /** Summary sentence of the tool work behind the fold; `null` when the fold hides no tools. */
  counts: string | null;
  /** True when the fold never collapses: the operator keeps their place (stopped/failed). */
  open: boolean;
  rows: SessionRow[];
}

/** One file modified by a settled turn, with derived line-diff stats. */
export interface ChangedFileEntry {
  path: string;
  additions: number;
  deletions: number;
}

// Per-turn audit summary of the files an assistant turn modified (Edit/Write).
// Rendered once at the tail of a settled editing turn as a collapsed
// "Edited N files +a −d" line that expands to the per-file list — display-only
// (CompozyOS exposes no checkpoint/Undo semantics).
export interface SessionChangedFilesRow extends SessionBaseRow {
  kind: "changed-files";
  /** Distinct modified files in first-touch order; same path edited twice is one entry. */
  files: ChangedFileEntry[];
  additions: number;
  deletions: number;
  expanded: boolean;
}

/**
 * A `compozy__session_prompt` call drawn as the "Sent to" card (S3), never as a
 * tool row: the daemon's `data-compozy-session-message` part names the target,
 * and the call it owns (when loaded) carries the message text and any error.
 */
export interface SessionSentMessageRow extends SessionBaseRow {
  kind: "session-message";
  part: SessionTimelineDataPart;
  toolPart: SessionTimelineToolPart | null;
}

/**
 * A component card that stands as its own row (`_uiux.md` S2): its part names no
 * tool call in the flow, or its call sits behind a summary line or a turn fold (D1).
 */
export interface SessionComponentRow extends SessionBaseRow {
  kind: "component";
  part: SessionTimelineDataPart;
  /** The call's tool id when the card stands below a collapsed line; the card names it. */
  toolName?: string;
}

/**
 * Folds consecutive reasoning parts (same turn, uninterrupted by other kinds)
 * into one row: the grouped text is the parts joined by a blank line so nothing
 * is lost, `updateCount` counts the grouped updates, and `streaming` stays
 * true while any part is still live.
 */
export function reasoningRowFromCluster(
  parts: SessionTimelineReasoningPart[]
): SessionReasoningRow {
  const first = parts[0];
  const textParts: string[] = [];
  for (const part of parts) {
    if (part.text.length > 0) textParts.push(part.text);
  }
  return {
    kind: "reasoning",
    id: `reasoning:${first?.id ?? "empty"}`,
    turnId: first?.turnId,
    timestamp: first?.timestamp,
    parts: [...parts],
    text: textParts.join("\n\n"),
    updateCount: parts.length,
    streaming: parts.some(part => part.state === "running" || part.state === "streaming"),
  };
}
