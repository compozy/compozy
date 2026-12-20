// Same-turn work projection. Mixed activity retains chronological order in one
// disclosure; tool-only activity keeps the existing live/settled presentation.

import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_chat";
import { isDeliberateTerminalTool } from "@/systems/session/lib/session-terminal-tools";

import {
  dataRowFromCluster,
  isStreamingState,
  reasoningRowFromCluster,
} from "./session-timeline.logic";
import { workGroupId } from "./session-timeline-group-identity";
import { summarizeToolGroup } from "./session-timeline-summary";
import type {
  DeriveSessionRowsOptions,
  SessionLiveToolRow,
  SessionRow,
  SessionTimelineToolPart,
  SessionWorkRow,
  SessionWorkEntry,
} from "./session-timeline.logic";

// Completing the second call replaces two lines with one summary. While the
// turn is still open, keep the live line's space so the entire pinned history
// doesn't bounce by a line and a gap on every subsequent start and finish.
// Only the newest segment can grow this way. Mixed work has its own busy label.
export function betweenGroupedCalls(rows: readonly SessionRow[]): boolean {
  const marker = rows.at(-1);
  const group = rows.at(-2);
  return (
    marker?.kind === "working" &&
    group?.kind === "work" &&
    group.turnId === marker.turnId &&
    group.active &&
    group.summary !== null &&
    group.summary.parts.length > 0 &&
    rows.at(-3)?.kind !== "live-tool"
  );
}

/** A narrative segment retains its identity while its calls settle. */
export function liveToolRowId(turnId: string | undefined, anchorToolCallId: string): string {
  return `live:${turnId ?? "none"}:${anchorToolCallId}`;
}

/** A single live row can move past completed calls, but never past a receipt. */
function splitAroundLiveRow(entries: SessionWorkEntry[]) {
  const before: SessionWorkEntry[] = [];
  const running: SessionTimelineToolPart[] = [];
  const after: SessionWorkEntry[] = [];
  for (const entry of entries) {
    if (entry.kind === "reasoning") return null;
    if (entry.kind === "tool" && entry.status === "running") {
      // A receipt between parallel calls needs the ordered work disclosure.
      if (after.length) return null;
      running.push(entry);
    } else if (after.length || (running.length && entry.kind === "data")) {
      after.push(entry);
    } else {
      before.push(entry);
    }
  }
  return { before, running, after };
}

/** Keep mixed activity ordered while leaving deliberate terminal interactions visible. */
export function workRowsFromCluster(
  entries: SessionWorkEntry[],
  options: DeriveSessionRowsOptions,
  atActiveTail: boolean,
  usedGroupIds: Set<string>,
  locale: Locale = getLocale()
): SessionRow[] {
  const rows: SessionRow[] = [];
  // A supervised terminal splits the display, but the surrounding calls still
  // belong to one live cluster until the turn or its streaming activity ends.
  const live =
    atActiveTail ||
    entries.some(entry =>
      entry.kind === "tool"
        ? entry.status === "running"
        : entry.kind === "reasoning" && isStreamingState(entry.state)
    );
  let segment: SessionWorkEntry[] = [];
  const flush = () => {
    if (segment.length === 0) return;
    const tools = segment.filter(entry => entry.kind === "tool");
    const reasoning = segment.filter(entry => entry.kind === "reasoning");
    const split = splitAroundLiveRow(segment);
    if (tools.length === 0) {
      // No tool list can carry the receipt. Preserve its position between thoughts.
      let thoughts: typeof reasoning = [];
      for (const entry of segment) {
        if (entry.kind === "reasoning") thoughts.push(entry);
        if (entry.kind === "data") {
          if (thoughts.length) rows.push(reasoningRowFromCluster(thoughts));
          thoughts = [];
          rows.push(dataRowFromCluster([entry]));
        }
      }
      if (thoughts.length) rows.push(reasoningRowFromCluster(thoughts));
    } else if (split) {
      rows.push(...settledWorkRows(split.before, options, usedGroupIds, live));
      if (split.running.length) rows.push(liveToolRow(tools[0]!, split.running, options));
      if (split.after.length)
        rows.push(...settledWorkRows(split.after, options, usedGroupIds, live));
    } else {
      const groupId = workGroupId(segment, { ...options, usedGroupIds });
      usedGroupIds.add(groupId);
      const running = tools.filter(tool => tool.status === "running").length;
      const stopped = tools.filter(tool => tool.status === "interrupted").length;
      const thinking = reasoning.some(part => isStreamingState(part.state));
      const locale = options.locale ?? getLocale();
      const label = [
        (tools.length === 1 ? m.web_chat_tools_one : m.web_chat_tools_many)(
          { count: tools.length.toLocaleString(locale) },
          { locale }
        ),
        ...(reasoning.length
          ? [
              (reasoning.length === 1 ? m.web_chat_thoughts_one : m.web_chat_thoughts_many)(
                { count: reasoning.length.toLocaleString(locale) },
                { locale }
              ),
            ]
          : []),
        ...(running ? [m.web_chat_running_running({ running }, { locale })] : []),
        ...(thinking ? [m.web_chat_thinking({}, { locale })] : []),
        ...(stopped ? [m.web_chat_stopped_stopped({ stopped }, { locale })] : []),
      ].join(" · ");
      rows.push(
        settledWorkRow(
          segment,
          {
            label,
            parts: [],
            entryCount: tools.length,
            failedCount: tools.filter(tool => tool.isError).length,
          },
          groupId,
          options,
          live
        )
      );
    }
    segment = [];
  };
  for (const entry of entries) {
    if (entry.kind === "tool" && isDeliberateTerminalTool(entry.toolName)) {
      flush();
      const groupId = workGroupId([entry], { ...options, usedGroupIds });
      usedGroupIds.add(groupId);
      rows.push(settledWorkRow([entry], null, groupId, options, entry.status === "running"));
    } else {
      segment.push(entry);
    }
  }
  flush();
  return rows;
}

/** Only running calls enter the parallel list, anchored to the first real call. */
function liveToolRow(
  first: SessionTimelineToolPart,
  running: SessionTimelineToolPart[],
  options: DeriveSessionRowsOptions
): SessionLiveToolRow {
  const id = liveToolRowId(first.turnId, first.toolCallId);
  return {
    kind: "live-tool",
    id,
    turnId: first.turnId,
    timestamp: running[0]?.timestamp,
    entries: running,
    expanded: running.length > 1 && (options.expandedWorkGroupIds?.has(id) ?? false),
  };
}

/** Interrupted calls stay visible. Receipts share the disclosure but never count as calls. */
function settledWorkRows(
  entries: SessionWorkEntry[],
  options: DeriveSessionRowsOptions,
  usedGroupIds: Set<string>,
  active: boolean
): SessionRow[] {
  const rows: SessionRow[] = [];
  let chunk: SessionWorkEntry[] = [];
  const flush = () => {
    if (chunk.length === 0) return;
    const tools = chunk.filter(entry => entry.kind === "tool");
    if (tools.length === 0) {
      for (const entry of chunk) {
        if (entry.kind === "data") rows.push(dataRowFromCluster([entry]));
      }
    } else {
      const groupId = workGroupId(tools, { ...options, usedGroupIds });
      usedGroupIds.add(groupId);
      rows.push(
        settledWorkRow(chunk, summarizeToolGroup(tools, options.locale), groupId, options, active)
      );
    }
    chunk = [];
  };
  let interrupted = false;
  for (const entry of entries) {
    const stopped = entry.kind === "tool" && entry.status === "interrupted";
    if (stopped !== interrupted) flush();
    interrupted = stopped;
    chunk.push(entry);
  }
  flush();
  return rows;
}

/** Keep original entries and the retained group identity behind an optional summary. */
function settledWorkRow(
  entries: SessionWorkEntry[],
  summary: SessionWorkRow["summary"],
  groupId: string,
  options: DeriveSessionRowsOptions,
  active = false
): SessionWorkRow {
  const first = entries[0]!;
  return {
    kind: "work",
    id: groupId,
    groupId,
    turnId: first.turnId,
    timestamp: first.timestamp,
    entries: [...entries],
    summary,
    expanded: summary ? (options.expandedWorkGroupIds?.has(groupId) ?? false) : false,
    active,
  };
}
