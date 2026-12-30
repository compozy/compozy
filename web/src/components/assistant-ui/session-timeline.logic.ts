import { CLARIFY_EVENT_TYPE, isAgentEventPayload } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import {
  isInterruptedState,
  type SessionTimelinePart,
  type SessionTimelineReasoningPart,
  type SessionTimelineToolPart,
  type SessionTimelineDataPart,
} from "@/systems/session/lib/session-timeline-parts";
export {
  isInterruptedState,
  type SessionTimelinePart,
  type SessionTimelineTextPart,
  type SessionTimelineReasoningPart,
  type SessionTimelineToolPart,
  type SessionTimelineDataPart,
  type SessionTimelineWorkingPart,
} from "@/systems/session/lib/session-timeline-parts";
// Pure transcript projection. Reasoning and tools share a same-turn work
// segment; text, visible events, and deliberate terminal interactions bound it.
// Persisted parts are never changed by presentation grouping.

import type { SessionTurnOutcomes } from "@/systems/session/lib/session-turn-outcomes";
import type { SteerProvenanceIndex } from "@/systems/session/lib/steer-provenance";
import { MCP_RELOADED_EVENT_TYPE } from "@/systems/session/lib/session-mcp-reload-event";
import {
  isRuntimeActivityEvent,
  isSessionErrorEvent,
  isSilentTranscriptMarker,
  isTranscriptMarkerEvent,
} from "@/systems/session/lib/runtime-activity-notice";

import { foldSettledTurns } from "./session-timeline-fold";
import type { SessionWorkGroupAnchor } from "./session-timeline-group-identity";
import { markerClusterKey } from "./session-timeline-markers";
import {
  attachApprovals,
  effectiveOperatorPermissionBoundaries,
  isGroupReceipt,
  operatorPermissionBoundaryPositions,
  partitionAllowedPermissions,
} from "./session-timeline-permissions";
import {
  attachComponents,
  componentRow,
  partitionComponentParts,
  toolComponentOf,
} from "./session-timeline-components";
import { workRowsFromCluster } from "./session-timeline-work";
import {
  isSubagentPart,
  partitionSubagentParts,
  subagentRowFromParts,
} from "./session-timeline-subagents";
import {
  isSessionMessageDataPart,
  isSessionMessagePart,
  attributeSessionMessageParts,
  partitionSessionMessageParts,
  sentMessageRow,
} from "./session-timeline-session-messages";

export { markerClusterKey } from "./session-timeline-markers";

export { sessionRowEqual } from "./session-row-equality";
export {
  classifyToolSummaryCategory,
  isAbsorbedToolFailure,
  isSummarizableToolPart,
  MIN_COLLAPSIBLE_TOOL_GROUP_SIZE,
  summarizeToolGroup,
  summaryFailureSuffix,
  type SessionToolGroupSummary,
  type SessionToolGroupSummaryPart,
  type SessionToolSummaryCategory,
} from "./session-timeline-summary";
export { liveToolRowId } from "./session-timeline-work";

export {
  reasoningRowFromCluster,
  type SessionTurnFoldCause,
  type SessionRow,
  type SessionTextRow,
  type SessionReasoningRow,
  type SessionDataRow,
  type SessionWorkingRow,
  type SessionWorkApprovals,
  type SessionWorkEntry,
  type SessionWorkRow,
  type SessionLiveToolRow,
  type SessionSubagentRow,
  type SessionTurnFoldRow,
  type ChangedFileEntry,
  type SessionChangedFilesRow,
  type SessionSentMessageRow,
  type SessionComponentRow,
  type SessionWorkComponents,
} from "./session-timeline-rows";
import type {
  SessionRow,
  SessionDataRow,
  SessionTextRow,
  SessionWorkEntry,
} from "./session-timeline-rows";
export interface DeriveSessionRowsOptions {
  activeTurnId?: string;
  /** Turns the operator stopped (Stop / Interrupt / cancel): open, "You stopped after". */
  interruptedTurnIds?: ReadonlySet<string>;
  /** Turns a fallback steer interrupted and replaced: fold normally, cause in words. */
  supersededTurnIds?: ReadonlySet<string>;
  /** Turns that ended in a turn-level failure: open, danger label. */
  failedTurnIds?: ReadonlySet<string>;
  expandedWorkGroupIds?: ReadonlySet<string>;
  workGroupAnchors?: ReadonlyMap<string, SessionWorkGroupAnchor>;
  expandedTurnIds?: ReadonlySet<string>;
  expandedChangedFilesIds?: ReadonlySet<string>;
  foldSettledTurns?: boolean;
  /** The end time and cause may arrive in a later message than the interrupted call. */
  turnOutcomes?: SessionTurnOutcomes;
  /** Roster ids reported settled: only their cards fold; unconfirmed ones read as running (UT-W04). */
  settledSubagentIds?: ReadonlySet<string>;
  /** Resolved steer provenance so inherited-origin markers split by sender class before row ID assignment. */
  steerProvenance?: SteerProvenanceIndex;
}
export type { SessionWorkGroupAnchor } from "./session-timeline-group-identity";

// A streaming/live part state. The runtime emits `streaming` on the wire
// (`internal/transcript/ui_messages.go`) while assistant-ui's own status object
// reads `running`; both mark a live turn. Shared by the turn-fold active check
// and the streaming-indicator injection (task 30) so the two never disagree.
export function isStreamingState(state: string | undefined): boolean {
  return state === "running" || state === "streaming";
}

function deriveSessionRowsCore(
  parts: readonly SessionTimelinePart[],
  options: DeriveSessionRowsOptions,
  locale: Locale
) {
  // Child-owned work leaves first, so a send made inside a provider-native subagent stays in its card;
  // the card's own rows derive the "Sent to" row from the nested parts.
  const owned = partitionSubagentParts(
    attributeSessionMessageParts(markInterruptedCalls(parts, options))
  );
  const sent = partitionSessionMessageParts(owned.flow);
  const allowed = partitionAllowedPermissions(sent.flow);
  const cards = partitionComponentParts(allowed.flow);
  const effectiveOperator = effectiveOperatorPermissionBoundaries(
    allowed,
    cards.flow,
    part =>
      part.kind === "data" &&
      (isProgressTick(part, locale) ||
        (isSessionMessageDataPart(part) && !isSessionMessagePart(part)))
  );
  const separated = new Set([...owned.boundaries, ...sent.boundaries, ...allowed.boundaries]);
  const rows = attachComponents(
    attachApprovals(
      deriveBaseRows(
        cards.flow,
        {
          nested: owned.nested,
          boundaries: separated,
          operatorBoundaries: effectiveOperator.parts,
          sentTools: sent.tools,
        },
        options,
        locale
      ),
      allowed
    ),
    cards.components
  );
  return { rows, effectiveOperator };
}

export interface SessionRowsForIndex {
  rows: readonly SessionRow[];
  operatorBoundaryBeforeRowIds: ReadonlySet<string>;
  trailingOperatorBoundary: boolean;
}

/**
 * Single row derivation for `agentMessageIndex`: returns the unfolded rows together with the
 * original positions of operator-approved permissions that moved onto tool work rows.
 */
export function deriveSessionRowsForIndex(
  parts: readonly SessionTimelinePart[],
  locale: Locale = getLocale(),
  steerProvenance?: SteerProvenanceIndex
): SessionRowsForIndex {
  const { rows, effectiveOperator } = deriveSessionRowsCore(
    parts,
    steerProvenance ? { steerProvenance } : {},
    locale
  );
  const positions = operatorPermissionBoundaryPositions(rows, effectiveOperator);
  return {
    rows,
    operatorBoundaryBeforeRowIds: positions.beforeRowIds,
    trailingOperatorBoundary: positions.trailing,
  };
}

export function deriveSessionRows(
  parts: readonly SessionTimelinePart[],
  options: DeriveSessionRowsOptions = {},
  locale: Locale = getLocale()
): SessionRow[] {
  const { rows } = deriveSessionRowsCore(parts, options, locale);
  return options.foldSettledTurns
    ? foldSettledTurns(rows, options, turnRecordedTimes(parts), locale)
    : rows;
}

// Every instant the daemon recorded for a turn: the calls, the rows, and the
// status events that never become rows (usage, tool_call ticks) all bound the
// turn's span — a fold reads "Worked for" over the turn's own recorded times,
// never over the rows that happened to survive derivation.
function turnRecordedTimes(
  parts: readonly SessionTimelinePart[]
): ReadonlyMap<string, readonly number[]> {
  const times = new Map<string, number[]>();
  const record = (turnId: string, value: number) => {
    const list = times.get(turnId);
    if (list) list.push(value);
    else times.set(turnId, [value]);
  };
  for (const part of parts) {
    if (!part.turnId || !part.timestamp) continue;
    const value = Date.parse(part.timestamp);
    if (Number.isFinite(value)) record(part.turnId, value);
  }
  return times;
}

/**
 * Normalize explicit cancellation states and pending calls in stopped turns.
 * A turn-level stop does not interrupt a call in the current active turn.
 */
function markInterruptedCalls(
  parts: readonly SessionTimelinePart[],
  options: DeriveSessionRowsOptions
): readonly SessionTimelinePart[] {
  const stopped = new Set<string>([
    ...(options.interruptedTurnIds ?? []),
    ...(options.supersededTurnIds ?? []),
  ]);
  let changed = false;
  const marked = parts.map(part => {
    if (part.kind !== "tool" || part.status === "interrupted") return part;
    const turnStopped =
      part.status === "running" &&
      part.turnId !== undefined &&
      stopped.has(part.turnId) &&
      part.turnId !== options.activeTurnId;
    if (!isInterruptedState(part.state) && !turnStopped) return part;
    changed = true;
    return { ...part, status: "interrupted" as const };
  });
  return changed ? marked : parts;
}

/** Group same-turn work until a visible narrative or interaction boundary. */
interface PartitionedParts {
  nested: ReadonlyMap<string, readonly SessionTimelinePart[]>;
  boundaries: ReadonlySet<SessionTimelinePart>;
  operatorBoundaries: ReadonlySet<SessionTimelinePart>;
  sentTools: ReadonlyMap<string, SessionTimelineToolPart>;
}

function deriveBaseRows(
  parts: readonly SessionTimelinePart[],
  { nested, boundaries, operatorBoundaries, sentTools }: PartitionedParts,
  options: DeriveSessionRowsOptions,
  locale: Locale
): SessionRow[] {
  const rows: SessionRow[] = [];
  const usedWorkGroupIds = new Set<string>();
  const activeTail = activeTurnTail(parts, options.activeTurnId, locale);
  let workCluster: SessionWorkEntry[] = [];
  let markerCluster: SessionTimelineDataPart[] = [];
  let markerKey: string | null = null;
  // Joined prose collects its deltas and builds its text once: a reply split into thousands of
  // deltas stays linear.
  const prose = new Map<SessionTextRow, string[]>();

  const flushWorkCluster = () => {
    if (workCluster.length === 0) return;
    const atActiveTail = workCluster.at(-1) === activeTail;
    rows.push(...workRowsFromCluster(workCluster, options, atActiveTail, usedWorkGroupIds, locale));
    workCluster = [];
  };

  const flushMarkerCluster = () => {
    if (markerCluster.length === 0) return;
    rows.push(dataRowFromCluster(markerCluster));
    markerCluster = [];
    markerKey = null;
  };

  // A card-owned call left the flow: it separates prose like its tool row would.
  let separated = false;
  let operatorSeparated = false;
  for (const part of parts) {
    if (boundaries.has(part)) separated = true;
    if (operatorBoundaries.has(part)) operatorSeparated = true;
    if (part.kind === "data" && isProgressTick(part, locale)) continue;
    const joinsProse = !separated;
    const joinsMarkers = !operatorSeparated;
    separated = false;
    operatorSeparated = false;
    if (part.kind === "tool" || part.kind === "reasoning" || isGroupReceipt(part)) {
      flushMarkerCluster();
      const previous = workCluster.at(-1);
      if (previous && previous.turnId !== part.turnId) {
        flushWorkCluster();
      }
      workCluster.push(part);
      continue;
    }

    if (part.kind === "data" && isSubagentPart(part)) {
      flushWorkCluster();
      flushMarkerCluster();
      const previous = rows.at(-1);
      const adjacent = previous?.kind === "subagents" && previous.turnId === part.turnId;
      const members = adjacent ? [...previous.parts, part] : [part];
      const row = subagentRowFromParts(members, nested, options);
      if (adjacent) rows[rows.length - 1] = row;
      else rows.push(row);
      continue;
    }

    if (part.kind === "data" && isSessionMessageDataPart(part)) {
      // A part the card cannot name draws nothing: its call keeps the tool row, never a raw
      // data row (#742).
      if (isSessionMessagePart(part)) {
        flushWorkCluster();
        flushMarkerCluster();
        rows.push(sentMessageRow(part, sentTools));
      } else {
        // It draws nothing, so removed-part separations carry to the next drawn part.
        if (!joinsProse) separated = true;
        if (!joinsMarkers) operatorSeparated = true;
      }
      continue;
    }

    if (part.kind === "data" && toolComponentOf(part)) {
      // No tool call in this flow carries the card: it stands as its own row (S2).
      flushWorkCluster();
      flushMarkerCluster();
      rows.push(componentRow(part));
      continue;
    }

    if (part.kind === "data") {
      const key = markerClusterKey(part, options.steerProvenance);
      if (key !== null) {
        flushWorkCluster();
        const previous = markerCluster.at(-1);
        if (previous && (!joinsMarkers || previous.turnId !== part.turnId || markerKey !== key)) {
          flushMarkerCluster();
        }
        markerCluster.push(part);
        markerKey = key;
        continue;
      }
    }

    flushWorkCluster();
    flushMarkerCluster();
    // The daemon closes a text part at every interleaved event, a subagent's included. Prose
    // splits only where a row was drawn, so deltas around parts that draw nothing stay one block.
    const previous = rows.at(-1);
    if (
      joinsProse &&
      part.kind === "text" &&
      previous?.kind === "text" &&
      previous.turnId === part.turnId &&
      previous.part.parentToolCallId === part.parentToolCallId
    ) {
      previous.parts.push(part);
      const pieces = prose.get(previous) ?? [previous.part.text];
      pieces.push(part.text);
      prose.set(previous, pieces);
    } else {
      rows.push(rowFromPart(part));
    }
  }
  flushWorkCluster();
  flushMarkerCluster();
  for (const [row, pieces] of prose) {
    row.part = { ...row.part, text: pieces.join(""), state: row.parts.at(-1)?.state };
  }
  return rows;
}

// Status events are not narrative (ADR-006): progress ticks, usage, tool-call
// receipts, hook dispatches, system notes, operational prompt markers and the
// like render nothing, so they never append a row — and never split a tool run
// into single rows or a reply into separate prose blocks. What stays
// is what the reader sees: markers, errors, decision asks and runtime warnings.
// Goal metadata attributes every event in a Goal turn; it does not make an
// otherwise hidden receipt visible. The message owns the Goal prompt header.
function isProgressTick(part: SessionTimelineDataPart, locale: Locale): boolean {
  if (part.name !== "data-compozy-event") return false;
  const data = part.data;
  if (!isAgentEventPayload(data)) return false;
  if (data.type === "runtime_progress") return true;
  if (data.type === CLARIFY_EVENT_TYPE) return false;
  if (data.type === MCP_RELOADED_EVENT_TYPE) return false;
  if (isTranscriptMarkerEvent(data)) return isSilentTranscriptMarker(data, locale);
  if (isSessionErrorEvent(data)) return false;
  if (isRuntimeActivityEvent(data)) return false;
  return true;
}

function rowFromPart(
  part: Exclude<SessionTimelinePart, SessionTimelineToolPart | SessionTimelineReasoningPart>
): SessionRow {
  switch (part.kind) {
    case "text":
      return {
        kind: "text",
        id: `text:${part.id}`,
        turnId: part.turnId,
        timestamp: part.timestamp,
        part,
        parts: [part],
      };
    case "data":
      return dataRowFromCluster([part]);
    case "working":
      return {
        kind: "working",
        id: `working:${part.id}`,
        turnId: part.turnId,
        timestamp: part.timestamp,
        startedAt: part.startedAt,
      };
  }
}

export function dataRowFromCluster(parts: SessionTimelineDataPart[]): SessionDataRow {
  const first = parts[0]!;
  return {
    kind: "data",
    id: `data:${first.id}`,
    turnId: first.turnId,
    timestamp: first.timestamp,
    part: first,
    parts: [...parts],
    count: parts.length,
  };
}

/** The last visible part identifies the active cluster even when a receipt ends it. */
function activeTurnTail(
  parts: readonly SessionTimelinePart[],
  activeTurnId: string | undefined,
  locale: Locale
): SessionTimelinePart | undefined {
  if (!activeTurnId) return undefined;
  for (let index = parts.length - 1; index >= 0; index -= 1) {
    const part = parts[index]!;
    if (part.kind === "working" || (part.kind === "data" && isProgressTick(part, locale))) continue;
    return part.turnId === activeTurnId ? part : undefined;
  }
  return undefined;
}
