/** The run summary, the waits and the split of the time, for Overview and Team. */
import type { PanelBlock, PanelSpan } from "../../types";
import type { TeamMember, TeamSpan, TeamTimeline, TeamTimeSplit, TeamWait } from "./types";
import { blockOf, spanKindOf, timeOf } from "./wire";

const OPEN_TONES: ReadonlySet<string> = new Set(["working", "running"]);

function spanOf(span: PanelSpan): TeamSpan | undefined {
  if (!span.lane || span.from === undefined) return undefined;
  return {
    id: span.id || `${span.lane}:${span.from}`,
    member: span.lane,
    from: span.from,
    // An open interval has no end, or it has the tone of a member that works now.
    to: !span.to || OPEN_TONES.has(span.tone ?? "") ? null : span.to,
    kind: spanKindOf(span.status),
    label: span.label || span.text || undefined,
    model: span.model || undefined,
    tokens: span.tokens ?? undefined,
  };
}

/** `members` tells which lanes left the swarm. */
export function wireRun(
  blocks: readonly PanelBlock[] | undefined,
  members: readonly TeamMember[]
): TeamTimeline | undefined {
  const block = blockOf(blocks, "run", "timeline");
  if (!block) return undefined;
  const known = new Set(members.map(member => member.name));
  const spans = (block.spans ?? []).flatMap(span => spanOf(span) ?? []);
  const times = spans.flatMap(span => [span.from, span.to ?? span.from]);
  const from = block.range?.from ?? (times.length > 0 ? Math.min(...times) : 0);
  const to = block.range?.to ?? (times.length > 0 ? Math.max(...times) : from);
  return {
    from,
    to: Math.max(from + 1, to),
    lanes: (block.lanes ?? []).map(lane => ({
      id: lane.id,
      title: lane.title || lane.id,
      groupId: lane.group || undefined,
      sessionId: lane.session_id || undefined,
      left: known.size > 0 && !known.has(lane.id),
    })),
    spans,
    marks: [],
  };
}

export function wireWaits(blocks: readonly PanelBlock[] | undefined): readonly TeamWait[] {
  return (blockOf(blocks, "waits", "graph")?.edges ?? []).map(edge => {
    const number = Number(edge.ref);
    return {
      from: edge.from,
      to: edge.to,
      since: timeOf(edge.since),
      number: Number.isSafeInteger(number) && number > 0 ? number : undefined,
    };
  });
}

export function wireTimeSplit(
  blocks: readonly PanelBlock[] | undefined
): TeamTimeSplit | undefined {
  const block = blockOf(blocks, "time_split", "progress");
  if (!block) return undefined;
  const value = (id: string) => block.segments?.find(segment => segment.id === id)?.value ?? 0;
  return { work: value("work"), waiting: value("waiting"), idle: value("idle") };
}
