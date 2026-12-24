/** The tool calls of the fixture turns. A seed for each turn gives the same calls each time. */
import type { TraceCall, TraceCallKind } from "@compozy/ui";

import type { LaneTrace, LaneTraces } from "../../lib/team-run/activity-trace";
import { LEAD_GROUP_ID, memberOf } from "../../lib/team-run/identity";
import type { TeamActivity, TeamRun, TeamSpan } from "../../lib/team-run/types";
import { MINUTE } from "./members";

type ToolTopic = Partial<Record<TraceCallKind, readonly string[]>>;

const LEAD: ToolTopic = {
  read: ["_plan.md", "the report of ref-t3-native", "the report of review-fable", "_spec.md"],
  search: ["open tasks", "messages without a reply"],
  edit: ["_plan.md", "_progress.md"],
  run: ["git log --oneline -20", "git worktree list"],
};

const RESEARCH: ToolTopic = {
  read: ["browser-panel.tsx", "session-bridge.ts", "view-host.swift", "frame-encoder.rs"],
  search: ["pointer events", "resize observer", "device pixel ratio", "frame queue"],
  edit: ["report.md"],
  run: ["git log -- browser", "node measure-frames.mjs"],
  web: ["developer.mozilla.org", "chromedevtools.github.io"],
};

const BUILD: ToolTopic = {
  read: ["stream.go", "live-view.tsx", "browser.contract.ts", "use-frame.ts", "_plan.md"],
  search: ["resize message", "device density", "frame queue", "old frame"],
  edit: ["stream.go", "live-view.tsx", "use-frame.ts", "live-view.test.tsx"],
  run: ["bun run test live-view", "go test ./internal/browser", "bun run lint", "git diff --stat"],
};

const REVIEW: ToolTopic = {
  read: ["stream.go", "live-view.tsx", "_plan.md", "use-frame.ts"],
  search: ["error paths", "missing cleanup", "unused message"],
  edit: ["review.md"],
  run: ["git diff main...browser/live-view", "bun run test live-view"],
};

const TOPICS: Readonly<Record<string, ToolTopic>> = {
  [LEAD_GROUP_ID]: LEAD,
  research: RESEARCH,
  review: REVIEW,
  check: { ...REVIEW, web: ["a site with a sign-in form", "a long news page"] },
};

const WORK_PATTERN: readonly TraceCallKind[] = [
  "read",
  "search",
  "read",
  "edit",
  "edit",
  "run",
  "edit",
  "run",
  "read",
  "edit",
  "run",
];

const RESEARCH_PATTERN: readonly TraceCallKind[] = [
  "search",
  "read",
  "web",
  "read",
  "run",
  "read",
  "search",
  "edit",
];

/** Relative length of a call. The commands take most of a turn. */
const WEIGHT: Readonly<Record<TraceCallKind, number>> = {
  read: 1.6,
  search: 1.2,
  edit: 2.6,
  run: 6,
  web: 2.4,
  message: 0.8,
  other: 1,
};

const TOOL: Readonly<Record<TraceCallKind, string>> = {
  read: "Read",
  search: "Grep",
  edit: "Edit",
  run: "Bash",
  web: "WebFetch",
  message: "ext__swarm__post",
  other: "Task",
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

function labelOf(kind: TraceCallKind, topic: ToolTopic, random: () => number): string {
  const targets = topic[kind] ?? [];
  const target = targets[Math.floor(random() * targets.length)] ?? "";
  switch (kind) {
    case "read":
      return `Read ${target}`;
    case "search":
      return `Searched “${target}”`;
    case "edit":
      return `Changed ${target}`;
    case "run":
      return `Ran ${target}`;
    case "web":
      return `Opened ${target}`;
    case "message":
      return "Sent a report";
    case "other":
      return "Used a tool";
  }
}

/** The calls of one turn. A closed turn ends with the message that reports it. */
function callsOf(span: TeamSpan, groupId: string | undefined, edge: number): readonly TraceCall[] {
  const random = seeded(span.id);
  const end = span.to ?? edge;
  const length = Math.max(30_000, end - span.from);
  const size = Math.max(4, Math.min(14, Math.round(4 + length / MINUTE / 6)));
  const pattern = groupId === "research" ? RESEARCH_PATTERN : WORK_PATTERN;
  const topic = TOPICS[groupId ?? ""] ?? BUILD;
  const kinds: TraceCallKind[] = Array.from(
    { length: size },
    (_, index) => pattern[index % pattern.length] ?? "read"
  );
  if (span.to !== null) kinds[size - 1] = "message";
  // The agent thinks between two calls, so a share of the time has no call.
  const pauses = kinds.map(() => 0.4 + random() * 2.4);
  const weights = kinds.map(kind => WEIGHT[kind] * (0.6 + random() * 0.9));
  const sum = [...pauses, ...weights].reduce((total, weight) => total + weight, 0);
  const failAt = size > 7 && random() < 0.3 ? kinds.indexOf("run", 4) : -1;
  let at = span.from;
  return kinds.map((kind, index) => {
    const start = at + ((pauses[index] ?? 0) / sum) * length;
    at = start + ((weights[index] ?? 0) / sum) * length;
    const running = index === size - 1 && span.to === null;
    const failed = index === failAt;
    return {
      id: `${span.id}.${index}`,
      kind,
      label: labelOf(kind, topic, random),
      tool: TOOL[kind],
      state: running ? "running" : failed ? "failed" : "done",
      start,
      end: running ? null : at,
      error: failed ? FAILURES[Math.floor(random() * FAILURES.length)] : undefined,
    };
  });
}

type RunWithActivity = TeamRun & { activity: TeamActivity };

/** The complete calls of each lane of the run. */
export function teamTraces(run: RunWithActivity): LaneTraces {
  const { spans, to } = run.activity.timeline;
  const calls = new Map<string, Map<string, readonly TraceCall[]>>();
  for (const span of spans) {
    if (span.kind !== "work") continue;
    const member = memberOf(run, span.member);
    const groupId = member?.role === "lead" ? LEAD_GROUP_ID : member?.groupId;
    const lane = calls.get(span.member) ?? new Map<string, readonly TraceCall[]>();
    lane.set(span.id, callsOf(span, groupId, to));
    calls.set(span.member, lane);
  }
  return Object.fromEntries(
    [...calls].map(([lane, byTurn]): [string, LaneTrace] => [
      lane,
      {
        status: "ready",
        calls: byTurn,
        oldestTurn: byTurn.keys().next().value,
        hasOlder: false,
        loadingOlder: false,
      },
    ])
  );
}

/** Changes the last ended command of one turn, for the states of a call that most runs do not have. */
export function patchLastRun(
  traces: LaneTraces,
  lane: string,
  turn: string,
  patch: Partial<TraceCall>
): LaneTraces {
  const trace = traces[lane];
  const calls = trace?.calls.get(turn);
  if (!trace || !calls) return traces;
  const index = calls.findLastIndex(call => call.kind === "run" && call.end !== null);
  const next = calls.map((call, at) => (at === index ? { ...call, ...patch } : call));
  return { ...traces, [lane]: { ...trace, calls: new Map(trace.calls).set(turn, next) } };
}
