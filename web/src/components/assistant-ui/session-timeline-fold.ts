// Turn-fold derivation (ADR-006 rule 2): collapses each settled turn's
// intra-turn work behind a single "Worked for {duration} · {counts}" disclosure,
// keeping the terminal assistant answer visible below. The live turn always
// stays inline. A turn the operator stopped stays open under "You stopped after
// {duration}"; a turn a fallback steer interrupted folds normally but names its
// cause; a turn that failed stays open under "Failed after {duration}" — the one
// danger the fold ever earns (ADR-009). Rich rows (decision asks, permissions,
// errors) never fold. This is a pure view over the `SessionRow` list produced by
// the base derivation.

import { CLARIFY_EVENT_TYPE, isAgentEventPayload } from "@compozy/client-core";
import {
  isFileMutationUnverifiedEvent,
  isRestartEvent,
  isSessionErrorEvent,
  isVisibleQuotaMarker,
  MCP_RELOADED_EVENT_TYPE,
} from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { formatDuration } from "@compozy/ui";

import { isDeliberateTerminalTool } from "@/systems/session/lib/session-terminal-tools";
import { aggregateChangedFiles } from "./session-timeline-changed-files";
import { componentRowsFor, withoutComponents } from "./session-timeline-components";
import { isSessionSteerReceiptEvent } from "./session-timeline-markers";
import { summarizeToolGroup } from "./session-timeline-summary";
import {
  type DeriveSessionRowsOptions,
  isStreamingState,
  isInterruptedState,
  type SessionChangedFilesRow,
  type SessionRow,
  type SessionTimelineToolPart,
  type SessionTurnFoldCause,
  type SessionTurnFoldRow,
} from "./session-timeline.logic";

export function foldSettledTurns(
  rows: readonly SessionRow[],
  options: DeriveSessionRowsOptions,
  recordedTimes: ReadonlyMap<string, readonly number[]> = new Map(),
  locale: Locale
): SessionRow[] {
  const folded: SessionRow[] = [];
  // A live child can sit beyond a row from another turn. Its spawning turn's
  // file summary still waits for it, without preventing the parent's work fold.
  const liveSubagentTurns = new Set<string>();
  for (const row of rows) {
    if (row.kind === "subagents" && row.live && row.turnId) liveSubagentTurns.add(row.turnId);
  }
  for (let index = 0; index < rows.length;) {
    const row = rows[index];
    const turnId = row?.turnId;
    if (!row || !turnId) {
      if (row) folded.push(row);
      index += 1;
      continue;
    }
    const group: SessionRow[] = [];
    while (index < rows.length && rows[index]?.turnId === turnId) {
      group.push(rows[index]!);
      index += 1;
    }
    folded.push(...foldTurnGroup(turnId, group, options, recordedTimes.get(turnId) ?? [], locale));
    const changedFiles = liveSubagentTurns.has(turnId)
      ? null
      : changedFilesRowForTurn(turnId, group, options);
    if (changedFiles) folded.push(changedFiles);
  }
  return folded;
}

// The settled-turn "Changed files (N)" roll-up: aggregated from the turn's
// Edit/Write tool parts and appended once at the very tail of the turn (below the
// terminal answer / fold), so an editing turn closes with an auditable file
// summary even while its work is folded away. Live turns never get it (display-
// only settled).
function changedFilesRowForTurn(
  turnId: string,
  group: readonly SessionRow[],
  options: DeriveSessionRowsOptions
): SessionChangedFilesRow | null {
  if (turnGroupIsActive(group, turnId, options.activeTurnId)) {
    return null;
  }
  const summary = aggregateChangedFiles(collectTurnToolParts(group));
  if (!summary) return null;
  const id = `changed-files:${turnId}`;
  return {
    kind: "changed-files",
    id,
    turnId,
    files: summary.files,
    additions: summary.additions,
    deletions: summary.deletions,
    expanded: options.expandedChangedFilesIds?.has(id) ?? false,
  };
}

/** Count and summarize actual tool calls without treating reasoning as tool activity. */
function collectTurnToolParts(group: readonly SessionRow[]): SessionTimelineToolPart[] {
  const tools: SessionTimelineToolPart[] = [];
  for (const row of group) {
    if (row.kind === "work" || row.kind === "live-tool") {
      for (const entry of row.entries) if (entry.kind === "tool") tools.push(entry);
    }
  }
  return tools;
}

function foldTurnGroup(
  turnId: string,
  group: SessionRow[],
  options: DeriveSessionRowsOptions,
  recordedTimes: readonly number[],
  locale: Locale
): SessionRow[] {
  if (group.length === 0) {
    return group;
  }
  // The live turn always stays inline so streaming output is never hidden.
  if (turnGroupIsActive(group, turnId, options.activeTurnId)) {
    return group;
  }

  const cause = turnFoldCause(group, turnId, options);
  // A lone settled row carries no intra-turn work to fold away; a lone row of a
  // stopped, superseded or failed turn still earns its label.
  if (cause === "settled" && group.length < 2) {
    return group;
  }
  const terminal = group.at(-1)!;
  const hasTerminalText = terminal.kind === "text";
  // A completed turn folds only when it has a terminal assistant answer to anchor
  // below the disclosure; a turn that is pure tool work stays a grouped work
  // cluster (task 26). A stopped, superseded or failed turn folds even without
  // a terminal answer so its label always stands in for the missing summary.
  if (cause === "settled" && !hasTerminalText) {
    return group;
  }
  const rowsBeforeTerminal = hasTerminalText ? group.slice(0, -1) : [...group];
  const rowsInsideFold: SessionRow[] = [];
  for (const row of rowsBeforeTerminal) {
    if (!isPersistentTurnRow(row, options)) rowsInsideFold.push(row);
  }
  if (rowsInsideFold.length === 0) {
    return group;
  }

  const endedAtMs = options.turnOutcomes?.get(turnId)?.endedAtMs;
  const duration = turnDurationMs(
    group,
    endedAtMs == null ? recordedTimes : [...recordedTimes, endedAtMs]
  );
  const summary = summarizeToolGroup(collectTurnToolParts(rowsInsideFold), locale);
  const outcomeSuffixes = summary
    ? [
        ...(summary.declinedCount
          ? [
              m.web_chat_declined_count(
                { count: summary.declinedCount.toLocaleString(locale) },
                { locale }
              ),
            ]
          : []),
        ...(summary.timedOutCount
          ? [
              m.web_chat_timed_out_count(
                { count: summary.timedOutCount.toLocaleString(locale) },
                { locale }
              ),
            ]
          : []),
        ...(summary.canceledCount
          ? [
              m.web_chat_canceled_count(
                { count: summary.canceledCount.toLocaleString(locale) },
                { locale }
              ),
            ]
          : []),
      ]
    : [];
  const counts = summary
    ? [summary.label, ...outcomeSuffixes].filter(Boolean).join(" · ") || null
    : null;
  const foldRow: SessionTurnFoldRow = {
    kind: "turn-fold",
    id: `turn-fold:${turnId}`,
    turnId,
    label: foldLabel(cause, duration, counts, locale),
    durationMs: duration ?? 0,
    cause,
    counts,
    open: cause === "stopped" || cause === "session_stopped" || cause === "failed",
    // The fold's own sentence already carries the counts: inside it the settled
    // tool-only calls read as their ToolCallRows. Mixed work retains its ordered disclosure
    // (task_07 VC-05 open body).
    // Cards of folded calls stand below the fold line (D1), so the fold body never repeats them.
    rows: rowsInsideFold.map(row => {
      if (row.kind !== "work") return row;
      const bare = withoutComponents(row);
      return bare.summary && !bare.entries.some(entry => entry.kind === "reasoning")
        ? { ...bare, summary: null, expanded: false }
        : bare;
    }),
  };
  const visibleRows: SessionRow[] = [];
  let foldInserted = false;
  for (const row of rowsBeforeTerminal) {
    if (isPersistentTurnRow(row, options)) {
      visibleRows.push(row);
      continue;
    }
    if (!foldInserted) {
      visibleRows.push(foldRow);
      foldInserted = true;
    }
    if (row.kind === "work") visibleRows.push(...componentRowsFor(row));
  }
  if (hasTerminalText) visibleRows.push(terminal);
  return visibleRows;
}

/**
 * Text, decision asks, permissions, errors, terminal evidence and live
 * subagent cards remain operator-visible after a turn settles (rich rows never
 * fold, ADR-006).
 * Deliberate terminal tool rows are their own surface, not transient work.
 */
function isPersistentTurnRow(row: SessionRow, options: DeriveSessionRowsOptions): boolean {
  if (row.kind === "text") return true;
  // A subagent still working outlives its turn: its card stays in view (UT-W04).
  if (row.kind === "subagents") return row.live;
  // A message to another session is said, not worked: its "Sent to" card stays (S3).
  if (row.kind === "session-message") return true;
  // A component card shows a tool result to the operator: a fold never hides it (D1).
  if (row.kind === "component") return true;
  if (row.kind === "work") {
    return (
      row.summary === null &&
      row.entries.length > 0 &&
      row.entries.every(entry => entry.kind === "tool" && isDeliberateTerminalTool(entry.toolName))
    );
  }
  if (row.kind !== "data") return false;
  if (row.part.name === "data-compozy-permission") return true;
  // An observed compaction is a state of the session, not intra-turn work.
  if (row.part.name === "data-compozy-compaction") return true;
  // A report is addressed to the operator; a settled turn never folds it away.
  if (row.part.name === "data-compozy-report") return true;
  if (row.part.name !== "data-compozy-event") return false;
  return row.parts.some(part => {
    const data = part.data;
    if (!isAgentEventPayload(data)) return false;
    if (data.type === CLARIFY_EVENT_TYPE || isSessionErrorEvent(data)) return true;
    // A reload changes what the session can use from here on, like a compaction.
    if (data.type === MCP_RELOADED_EVENT_TYPE) return true;
    // The restart explains the end of the turn, and its notice can hold Continue.
    if (isRestartEvent(data)) return true;
    // A session steer receipt is an inbound agent message (and may anchor a transcript mark):
    // like a sent message, keep it outside a collapsed work fold.
    if (isSessionSteerReceiptEvent(data, options.steerProvenance)) return true;
    // How long the session waited for quota explains the gap in the conversation.
    if (isVisibleQuotaMarker(data.marker)) return true;
    // The verifier contradicts a completion claim: keep that unresolved failure
    // visible beside the answer even when ordinary work is folded away.
    return isFileMutationUnverifiedEvent(data);
  });
}

// Label vocabulary (artboard §05/§06/§08): the settled sentence carries the
// frozen duration and the work counts; the operator's stop swaps the verb for
// "You stopped"; a fallback steer names its cause; a failure earns danger.
function foldLabel(
  cause: SessionTurnFoldCause,
  durationMs: number | null,
  counts: string | null,
  locale: Locale
): string {
  const duration = durationMs != null ? formatDuration(Math.max(1_000, durationMs)) : null;
  switch (cause) {
    case "stopped":
      return duration
        ? m.web_chat_you_stopped_after_duration({ duration }, { locale })
        : m.web_chat_you_stopped_this_response({}, { locale });
    case "session_stopped":
      return duration
        ? m.web_chat_stopped_after_duration({ duration }, { locale })
        : m.web_chat_session_stopped({}, { locale });
    case "failed":
      return duration
        ? m.web_chat_failed_after_duration({ duration }, { locale })
        : m.web_chat_failed({}, { locale });
    case "steer_fallback":
      return [
        duration
          ? m.web_chat_interrupted_after_duration({ duration }, { locale })
          : m.web_chat_interrupted({}, { locale }),
        m.web_chat_replaced_by_your_steer({}, { locale }),
        ...(counts ? [counts] : []),
      ].join(" · ");
    case "settled":
      return [
        duration
          ? m.web_chat_worked_for_duration({ duration }, { locale })
          : m.web_chat_worked({}, { locale }),
        ...(counts ? [counts] : []),
      ].join(" · ");
  }
}

function turnFoldCause(
  group: readonly SessionRow[],
  turnId: string,
  options: DeriveSessionRowsOptions
): SessionTurnFoldCause {
  if (options.failedTurnIds?.has(turnId)) return "failed";
  if (options.supersededTurnIds?.has(turnId)) return "steer_fallback";
  if (turnGroupIsInterrupted(group, turnId, options.interruptedTurnIds)) {
    const stop = options.turnOutcomes?.get(turnId)?.stopCause;
    if (stop === "failure") return "failed";
    // The quota notice and its marker explain this stop, so the fold adds no stop sentence.
    if (stop === "quota_wait") return "settled";
    return stop === "other" ? "session_stopped" : "stopped";
  }
  return "settled";
}

function turnGroupIsActive(
  group: readonly SessionRow[],
  turnId: string,
  activeTurnId: string | undefined
): boolean {
  if (activeTurnId !== undefined && activeTurnId !== "" && turnId === activeTurnId) {
    return true;
  }
  return group.some(row => {
    if (row.kind === "work") return row.active;
    if (row.kind === "live-tool") return true;
    if (row.kind === "working") return true;
    if (row.kind === "reasoning") return row.streaming;
    if (row.kind === "text") return isStreamingState(row.part.state);
    if (row.kind === "data") return row.parts.some(part => isStreamingState(part.state));
    return false;
  });
}

/** Recognize recorded turn stops and cancellation states inside mixed work. */
function turnGroupIsInterrupted(
  group: readonly SessionRow[],
  turnId: string,
  interruptedTurnIds: ReadonlySet<string> | undefined
): boolean {
  if (interruptedTurnIds?.has(turnId)) {
    return true;
  }
  return group.some(row => {
    if (row.kind === "work") {
      return row.entries.some(
        tool =>
          (tool.kind === "tool" && tool.status === "interrupted") || isInterruptedState(tool.state)
      );
    }
    if (row.kind === "reasoning") {
      return row.parts.some(part => isInterruptedState(part.state));
    }
    if (row.kind === "text") return isInterruptedState(row.part.state);
    if (row.kind === "data") return row.parts.some(part => isInterruptedState(part.state));
    return false;
  });
}

// The turn's span: every instant the daemon recorded for it (rows here plus the
// status events and later receipts the caller collected), first to last.
function turnDurationMs(
  group: readonly SessionRow[],
  recordedTimes: readonly number[]
): number | null {
  const values: number[] = recordedTimes.filter(value => Number.isFinite(value));
  for (const row of group) {
    for (const value of rowTimestamps(row)) {
      if (Number.isFinite(value)) values.push(value);
    }
  }
  if (values.length < 2) {
    return null;
  }
  return Math.max(0, Math.max(...values) - Math.min(...values));
}

function rowTimestamps(row: SessionRow): number[] {
  if (row.kind === "work" || row.kind === "live-tool") {
    return row.entries.map(tool => timestampMs(tool.timestamp));
  }
  if (row.kind === "turn-fold") {
    return row.rows.flatMap(rowTimestamps);
  }
  return [timestampMs(row.timestamp)];
}

function timestampMs(timestamp: string | undefined): number {
  if (!timestamp) return Number.NaN;
  const value = Date.parse(timestamp);
  return Number.isFinite(value) ? value : Number.NaN;
}
