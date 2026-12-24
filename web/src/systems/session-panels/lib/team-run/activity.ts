/** Mapper of the `activity` tab and of its pages: panel blocks in, view model out. */
import type {
  PanelBlock,
  PanelEdge,
  PanelMark,
  PanelNode,
  PanelRow,
  PanelSpan,
  PanelTab,
} from "../../types";
import type { TeamActivityPage } from "./activity-types";
import type { TeamMessageKind } from "./conversation-types";
import type {
  TeamActivity,
  TeamLane,
  TeamMark,
  TeamPair,
  TeamSpan,
  TeamSpanKind,
  TeamTokenRow,
  WorkState,
} from "./types";
import { WORK_STATE_ORDER } from "./work-state";

const MESSAGE_KIND: Readonly<Record<string, TeamMessageKind>> = {
  question: "question",
  decision: "decision",
  handoff: "handoff",
  brief: "handoff",
  blocked: "problem",
  error: "problem",
  problem: "problem",
  done: "result",
  result: "result",
  system: "system",
};

/** A kind that this Web does not know reads as a note. */
export function toMessageKind(kind: string | undefined): TeamMessageKind {
  return MESSAGE_KIND[kind ?? ""] ?? "note";
}

const SPAN_KIND: Readonly<Record<string, TeamSpanKind>> = {
  wait: "wait",
  waiting: "wait",
  needs_you: "needs_you",
};

/** A lane has a status only when its member left. */
function toLane(lane: PanelNode): TeamLane {
  return {
    id: lane.id,
    title: lane.title || lane.id,
    groupId: lane.group,
    sessionId: lane.session_id,
    left: Boolean(lane.status),
    reported: lane.status === "finished" || undefined,
  };
}

function toSpan(span: PanelSpan): TeamSpan | null {
  if (!span.id || !span.lane || span.from === undefined) return null;
  return {
    id: span.id,
    member: span.lane,
    from: span.from,
    to: span.to ?? null,
    kind: SPAN_KIND[span.status ?? ""] ?? "work",
    failed: span.status === "failed" || undefined,
    label: span.label,
    model: span.model || undefined,
    tokens: span.tokens ?? undefined,
  };
}

function toMark(mark: PanelMark): TeamMark | null {
  const number = Number(mark.ref);
  if (!Number.isInteger(number)) return null;
  return {
    id: mark.id ?? `message:${mark.ref}`,
    member: mark.lane,
    to: mark.to ?? [],
    at: mark.at,
    kind: toMessageKind(mark.kind),
    number,
    headline: mark.headline ?? mark.label ?? "",
    replyTo: mark.reply_to || undefined,
    part: mark.part || undefined,
  };
}

function mapAll<Wire, View>(
  items: readonly Wire[] | undefined,
  map: (item: Wire) => View | null
): readonly View[] {
  return (items ?? []).flatMap(item => map(item) ?? []);
}

/** The two directions of a pair arrive as two edges. */
export function toTeamPairs(edges: readonly PanelEdge[] | undefined): readonly TeamPair[] {
  const pairs = new Map<string, TeamPair>();
  for (const { from, to, weight, part } of edges ?? []) {
    const forward = from < to;
    const [a, b] = forward ? [from, to] : [to, from];
    const key = `${a}|${b}`;
    const pair = pairs.get(key) ?? { a, b, ab: 0, ba: 0, part };
    pairs.set(key, forward ? { ...pair, ab: pair.ab + weight } : { ...pair, ba: pair.ba + weight });
  }
  return [...pairs.values()];
}

function toWorkState(status: string | undefined): WorkState {
  return WORK_STATE_ORDER.find(state => state === status) ?? "ready";
}

function toTokenRow(row: PanelRow): TeamTokenRow {
  return {
    member: row.title,
    groupId: row.group,
    model: row.model || undefined,
    state: toWorkState(row.status),
    tokens: row.tokens ?? undefined,
    unassigned: row.code === "unassigned" || undefined,
  };
}

function blockOf(blocks: readonly PanelBlock[] | undefined, role: string): PanelBlock | undefined {
  return blocks?.find(block => block.role === role);
}

/** The Activity section of the run. `undefined` while the tab is deferred or has no entries block. */
export function toTeamActivity(tab: PanelTab): TeamActivity | undefined {
  const entries = blockOf(tab.blocks, "entries");
  if (tab.deferred || !entries) return undefined;
  const pairs = blockOf(tab.blocks, "pairs");
  const tokens = blockOf(tab.blocks, "tokens");
  return {
    timeline: {
      from: entries.range?.from ?? 0,
      to: entries.range?.to ?? 0,
      lanes: (entries.lanes ?? []).map(toLane),
      spans: mapAll(entries.spans, toSpan),
      marks: mapAll(entries.marks, toMark),
    },
    part: entries.part,
    next: entries.next,
    pairs: toTeamPairs(pairs?.edges),
    pairsPart: pairs?.part,
    pairsNext: pairs?.next,
    tokens: (tokens?.groups ?? []).flatMap(group => (group.rows ?? []).map(toTokenRow)),
    tokensCut: tokens?.truncated || undefined,
  };
}

/** One answer of the part `activity`. */
export function toActivityPage(blocks: readonly PanelBlock[] | undefined): TeamActivityPage {
  const entries = blocks?.find(block => block.type === "timeline");
  return {
    from: entries?.range?.from,
    lanes: (entries?.lanes ?? []).map(toLane),
    spans: mapAll(entries?.spans, toSpan),
    marks: mapAll(entries?.marks, toMark),
  };
}
