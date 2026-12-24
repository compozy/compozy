/** The session trace of each member. A seeded generator fills its work, so it never changes. */
import type { SessionTrace, SessionTraceCall, SessionTraceTurn } from "../../lib/session-trace";
import type { TeamRun, TeamSpan } from "../../lib/team-run/types";
import { MINUTE, TEAM_NOW } from "./members";
import { topicOf, type ToolTopic } from "./tool-topics";

type CallKind = "think" | "read" | "search" | "edit" | "run" | "fetch" | "report";

const TOOL: Record<Exclude<CallKind, "think">, string> = {
  read: "Read",
  search: "Grep",
  edit: "Edit",
  run: "Bash",
  fetch: "WebFetch",
  report: "ext__swarm__done",
};

const BUILD_PATTERN: readonly CallKind[] = [
  "think",
  "read",
  "search",
  "read",
  "think",
  "edit",
  "edit",
  "run",
  "think",
  "edit",
  "run",
  "read",
  "edit",
  "run",
];

const RESEARCH_PATTERN: readonly CallKind[] = [
  "think",
  "search",
  "read",
  "fetch",
  "read",
  "think",
  "run",
  "read",
  "search",
  "think",
  "edit",
];

/** Relative length of a call. Thinking is a space between two calls. */
const WEIGHT: Record<CallKind, number> = {
  think: 5,
  read: 1.6,
  search: 1.2,
  edit: 2.6,
  run: 6,
  fetch: 2.4,
  report: 0.8,
};

const FAILURES: readonly string[] = [
  "2 of 24 tests failed: the frame after a resize is 1 px too small.",
  "The command stopped: the port is in use.",
  "1 of 61 tests failed: the old frame draws after the new one.",
];

function seeded(text: string): () => number {
  let state = 2166136261;
  for (const char of text) state = Math.imul(state ^ char.charCodeAt(0), 16777619);
  return () => {
    state = Math.imul(state ^ (state >>> 15), 2246822507);
    state = Math.imul(state ^ (state >>> 13), 3266489909);
    return ((state ^= state >>> 16) >>> 0) / 4294967296;
  };
}

function pick(list: readonly string[], random: () => number): string {
  return list[Math.floor(random() * list.length)] ?? "";
}

function targetOf(kind: CallKind, topic: ToolTopic, random: () => number): string | undefined {
  switch (kind) {
    case "read":
      return pick(topic.read, random);
    case "search":
      return pick(topic.search, random);
    case "edit":
      return pick(topic.edit, random);
    case "run":
      return pick(topic.run, random);
    case "fetch":
      return pick(topic.web ?? ["the public docs"], random);
    default:
      return undefined;
  }
}

const iso = (at: number) => new Date(at).toISOString();

function callsOf(span: TeamSpan, groupId: string, sequence: number): SessionTraceCall[] {
  const random = seeded(span.id);
  const length = Math.max(MINUTE / 2, (span.to ?? TEAM_NOW) - span.from);
  const size = Math.max(4, Math.min(14, Math.round(4 + length / (6 * MINUTE))));
  const pattern = groupId === "research" ? RESEARCH_PATTERN : BUILD_PATTERN;
  const topic = topicOf(span.member, groupId);
  const kinds = Array.from({ length: size }, (_, index) => pattern[index % pattern.length]!);
  // A closed turn ends with its report. An open one has a tool call that runs.
  kinds[size - 1] = span.to === null ? "run" : "report";
  const weights = kinds.map(kind => WEIGHT[kind] * (0.6 + random() * 0.9));
  const sum = weights.reduce((total, weight) => total + weight, 0);
  const failAt = size > 7 && random() < 0.3 ? kinds.indexOf("run", 4) : -1;
  let at = span.from;
  return kinds.flatMap((kind, index) => {
    const from = at;
    at += (weights[index]! / sum) * length;
    if (kind === "think") return [];
    const running = index === size - 1 && span.to === null;
    const failed = index === failAt && !running;
    return [
      {
        id: `${span.id}.${index}`,
        sequence: sequence + index,
        changed_sequence: sequence + index,
        tool: TOOL[kind],
        kind: kind === "report" ? "other" : kind,
        target: targetOf(kind, topic, random),
        status: running ? "running" : failed ? "failed" : "done",
        started_at: iso(from),
        ended_at: running ? undefined : iso(at),
        error: failed ? pick(FAILURES, random) : undefined,
      },
    ];
  });
}

/** The turns of one member, from its work in the run. A failed member ends with an error. */
export function memberTrace(run: TeamRun, name: string): SessionTrace {
  const member = run.members.find(item => item.name === name);
  const timeline = run.team?.run ?? run.overview?.run;
  const spans = (timeline?.spans ?? []).filter(
    span => span.member === name && span.kind === "work"
  );
  const last = spans.at(-1);
  const turns = spans.map((span, index): SessionTraceTurn => {
    const sequence = 1 + index * 100;
    const failed = span === last && member?.state === "failed";
    return {
      turn_id: span.id,
      sequence,
      changed_sequence: sequence,
      started_at: iso(span.from),
      ended_at: span.to === null ? undefined : iso(span.to),
      end_reason: span.to === null ? undefined : failed ? "error" : "completed",
      calls: callsOf(span, member?.groupId ?? "lead", sequence),
    };
  });
  return { turns };
}
