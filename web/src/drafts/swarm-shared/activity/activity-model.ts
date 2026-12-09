/**
 * Pure domain models for S10 Activity lanes: view mode types, lane ordering, span clipping at
 * playhead, mention curves, and screen-reader lane summaries (ported from Worqio `clock-lanes`).
 */
import type {
  SwarmLaneMark,
  SwarmLaneSpan,
  SwarmMember,
  SwarmMessage,
  SwarmSnapshot,
} from "../model";
import { axisBreaks, axisScale, formatSpanDuration, type AxisScale } from "./activity-axis";

export type ActivityViewMode = "lanes" | "graph" | "table";
export type ReplaySpeed = 1 | 2 | 4;

/** Pixel height of one lane row in the Activity lane chart (32 px fits all 8 lanes with no scroll). */
export const LANE_ROW_HEIGHT = 32;

/** Pixel width of the "Needs you" flag pinned to the right end of a lane block. */
export const NEEDS_YOU_FLAG_WIDTH_PX = 82;

export interface VisibleLaneSpan {
  id: string;
  laneId: string;
  memberName: string;
  fromMs: number;
  toMs: number;
  fromIso: string;
  toIso: string;
  tone: SwarmLaneSpan["tone"];
  label: string;
  /** True when the span reaches the active playhead and is still in progress. */
  isActiveAtPlayhead: boolean;
  messageSeqs: readonly number[];
}

export interface LaneRowModel {
  id: string;
  member: SwarmMember;
  spans: readonly VisibleLaneSpan[];
  marks: readonly SwarmLaneMark[];
  currentTone: SwarmLaneSpan["tone"] | "idle";
  srSummary: string;
}

export interface MentionCurveModel {
  id: string;
  fromLaneId: string;
  toLaneId: string;
  fromIndex: number;
  toIndex: number;
  atMs: number;
  refSeq?: number;
  label: string;
}

export interface LaneLegendItem {
  id: string;
  tone: SwarmLaneSpan["tone"] | "mention";
  label: string;
}

export const LANE_LEGEND_ITEMS: readonly LaneLegendItem[] = [
  { id: "working", tone: "working", label: "Working" },
  { id: "standing_by", tone: "standing_by", label: "Standing by" },
  { id: "waiting", tone: "waiting", label: "Waiting" },
  { id: "needs_you", tone: "needs_you", label: "Needs you" },
  { id: "failed", tone: "failed", label: "Failed" },
  { id: "mention", tone: "mention", label: "Mention" },
];

export const SPAN_TONE_WORD: Record<SwarmLaneSpan["tone"], string> = {
  working: "Working",
  standing_by: "Standing by",
  waiting: "Waiting",
  needs_you: "Needs you",
  failed: "Failed",
};

/** Orders live participants with the lead first, then helpers nested right after their parent. */
export function orderedLiveParticipants(swarm: SwarmSnapshot): SwarmMember[] {
  const live = swarm.members.filter(member => !member.retired);
  const helpersByParent = new Map<string, SwarmMember[]>();
  const topLevel: SwarmMember[] = [];

  for (const member of live) {
    if (member.role === "helper" && member.helperOf) {
      const bucket = helpersByParent.get(member.helperOf) ?? [];
      bucket.push(member);
      helpersByParent.set(member.helperOf, bucket);
    } else {
      topLevel.push(member);
    }
  }

  const ordered: SwarmMember[] = [swarm.lead];
  const seen = new Set<string>([swarm.lead.name]);
  for (const member of topLevel) {
    if (!seen.has(member.name)) {
      ordered.push(member);
      seen.add(member.name);
    }
    const helpers = helpersByParent.get(member.name) ?? [];
    for (const helper of helpers) {
      if (!seen.has(helper.name)) {
        ordered.push(helper);
        seen.add(helper.name);
      }
    }
  }
  for (const member of live) {
    if (!seen.has(member.name)) {
      ordered.push(member);
      seen.add(member.name);
    }
  }
  return ordered;
}

function spanLabelFallback(span: SwarmLaneSpan, member: SwarmMember): string {
  if (span.label) return span.label;
  if (span.tone === "standing_by") return "Standing by";
  if (span.tone === "waiting") {
    return member.waitingOn ? `Waiting on ${member.waitingOn}` : "Waiting";
  }
  if (span.tone === "needs_you") return "Needs your answer";
  if (span.tone === "failed") return "Turn failed";
  return member.assignmentTitle;
}

function buildLaneSrSummary(
  member: SwarmMember,
  spans: readonly VisibleLaneSpan[],
  marks: readonly SwarmLaneMark[]
): string {
  if (spans.length === 0) return `${member.name}: no activity yet at this point in the run.`;
  let workingMs = 0;
  let standbyMs = 0;
  let needsYou = false;
  let failed = false;
  for (const span of spans) {
    const dur = Math.max(0, span.toMs - span.fromMs);
    if (span.tone === "working") workingMs += dur;
    else if (span.tone === "standing_by") standbyMs += dur;
    else if (span.tone === "needs_you") needsYou = true;
    else if (span.tone === "failed") failed = true;
  }
  const parts: string[] = [member.name];
  if (workingMs > 0) parts.push(`worked ${formatSpanDuration(workingMs)}`);
  if (standbyMs > 0) parts.push(`stood by ${formatSpanDuration(standbyMs)}`);
  if (needsYou) parts.push("needs your answer");
  if (failed) parts.push("had a failed turn");
  const mentionCount = marks.filter(m => m.kind === "mention").length;
  if (mentionCount > 0) {
    parts.push(`${mentionCount} ${mentionCount === 1 ? "mention" : "mentions"}`);
  }
  return `${parts.join(", ")}.`;
}

function normalizeMarkLabel(label: string): string {
  return label.replace(/\bBlocked on\b/g, "Waiting on");
}

/** Builds the axis scale (with collapsed idle stretches), clipped lane rows, and mention curves. */
export function buildLaneChartModel({
  swarm,
  fromIso,
  toIso,
  spans,
  marks,
  messages,
  playheadMs,
}: {
  swarm: SwarmSnapshot;
  fromIso: string;
  toIso: string;
  spans: readonly SwarmLaneSpan[];
  marks: readonly SwarmLaneMark[];
  messages: readonly SwarmMessage[];
  playheadMs: number;
}): {
  scale: AxisScale;
  fromMs: number;
  toMs: number;
  rows: LaneRowModel[];
  curves: MentionCurveModel[];
  allMarks: SwarmLaneMark[];
  visibleMarks: SwarmLaneMark[];
  workingCount: number;
  needsYouCount: number;
  failedCount: number;
} {
  const fromMs = Date.parse(fromIso);
  const toMs = Date.parse(toIso);
  const participants = orderedLiveParticipants(swarm);
  const laneIndexByName = new Map(participants.map((m, idx) => [m.name, idx]));

  const activeIntervals: { start: number; end: number }[] = [];
  for (const span of spans) {
    if (span.tone !== "standing_by") {
      activeIntervals.push({ start: Date.parse(span.from), end: Date.parse(span.to) });
    }
  }

  const breaks = axisBreaks(activeIntervals, [fromMs, toMs], playheadMs);
  const scale = axisScale([fromMs, toMs], breaks);

  const allMarks = marks
    .map(mark => ({ ...mark, label: normalizeMarkLabel(mark.label) }))
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  const visibleMarks = allMarks.filter(mark => Date.parse(mark.at) <= playheadMs);

  const messagesByAuthor = new Map<string, { seq: number; timeMs: number }[]>();
  for (const msg of messages) {
    const timeMs = Date.parse(msg.time);
    if (timeMs > playheadMs) continue;
    const list = messagesByAuthor.get(msg.author.name) ?? [];
    list.push({ seq: msg.seq, timeMs });
    messagesByAuthor.set(msg.author.name, list);
  }

  let workingCount = 0;
  let needsYouCount = 0;
  let failedCount = 0;

  const rows: LaneRowModel[] = participants.map(member => {
    const memberMsgs = messagesByAuthor.get(member.name) ?? [];
    const clipped: VisibleLaneSpan[] = [];

    for (const span of spans) {
      if (span.laneId !== member.name) continue;
      const startMs = Date.parse(span.from);
      const rawEndMs = Date.parse(span.to);
      if (startMs > playheadMs) continue;
      const endMs = Math.min(rawEndMs, playheadMs);
      const isAtPlayhead = rawEndMs >= playheadMs && startMs <= playheadMs;
      if (endMs <= startMs) continue;

      const seqs: number[] = [];
      for (const msg of memberMsgs) {
        if (msg.timeMs >= startMs - 60_000 && msg.timeMs <= endMs + 60_000) {
          seqs.push(msg.seq);
          if (seqs.length >= 4) break;
        }
      }

      clipped.push({
        id: span.id,
        laneId: span.laneId,
        memberName: member.name,
        fromMs: startMs,
        toMs: endMs,
        fromIso: span.from,
        toIso: new Date(endMs).toISOString(),
        tone: span.tone,
        label: spanLabelFallback(span, member),
        isActiveAtPlayhead: isAtPlayhead && (span.tone === "working" || span.tone === "needs_you"),
        messageSeqs: seqs,
      });
    }

    clipped.sort((a, b) => a.fromMs - b.fromMs);
    const latest = clipped.at(-1);
    const currentTone: LaneRowModel["currentTone"] = latest ? latest.tone : "idle";
    if (currentTone === "working") workingCount += 1;
    else if (currentTone === "needs_you") needsYouCount += 1;
    else if (currentTone === "failed") failedCount += 1;

    const laneMarks = visibleMarks.filter(mark => mark.laneId === member.name);
    return {
      id: member.name,
      member,
      spans: clipped,
      marks: laneMarks,
      currentTone,
      srSummary: buildLaneSrSummary(member, clipped, laneMarks),
    };
  });

  const curves: MentionCurveModel[] = [];
  for (const mark of visibleMarks) {
    if (mark.kind !== "mention" || !mark.targetLaneId) continue;
    const fromIndex = laneIndexByName.get(mark.laneId);
    const toIndex = laneIndexByName.get(mark.targetLaneId);
    if (fromIndex === undefined || toIndex === undefined || fromIndex === toIndex) continue;
    curves.push({
      id: mark.id,
      fromLaneId: mark.laneId,
      toLaneId: mark.targetLaneId,
      fromIndex,
      toIndex,
      atMs: Date.parse(mark.at),
      refSeq: mark.refSeq,
      label: mark.label,
    });
  }

  return {
    scale,
    fromMs,
    toMs,
    rows,
    curves,
    allMarks,
    visibleMarks,
    workingCount,
    needsYouCount,
    failedCount,
  };
}
