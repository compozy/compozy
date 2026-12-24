/** One made-up run for the stories of the trace and talk charts: a coordinator and eleven helpers. */
import { UserRound } from "../../../../icons";
import { AgentAvatar } from "../../agent-avatar";
import type { TalkKind, TalkMessage, TalkNode, TalkNodeState } from "../talk-types";
import type { TraceCall, TraceCallKind, TraceRow, TraceTurn } from "../trace-types";

const MINUTE = 60_000;
const SECOND = 1_000;

/** Minutes after the start of the run, in the zone of the reader. */
export const at = (minute: number) => new Date(2026, 11, 9, 13, 16).getTime() + minute * MINUTE;
export const RUN_START = at(0);
export const RUN_NOW = at(191);

const COLOR = {
  lead: "var(--color-brand)",
  research: "var(--color-group-1)",
  build: "var(--color-group-2)",
  review: "var(--color-group-3)",
  final: "var(--color-group-4)",
};

export function renderMark(id: string, size: number) {
  if (id === "you") return <UserRound aria-hidden="true" className="size-3.5" />;
  return (
    <span aria-hidden="true" className="contents">
      <AgentAvatar
        appearance={{ avatar: "generated", seed: id }}
        label={id}
        quietIdle
        size={Math.max(16, size)}
      />
    </span>
  );
}

const STEPS: readonly { kind: TraceCallKind; label: string; tool: string; length: number }[] = [
  { kind: "read", label: "Read live-view.contract.ts", tool: "Read", length: 24 },
  { kind: "search", label: 'Searched "device density"', tool: "Grep", length: 12 },
  { kind: "read", label: "Read frame-buffer.ts", tool: "Read", length: 31 },
  { kind: "edit", label: "Changed live-view.tsx", tool: "Edit", length: 95 },
  { kind: "run", label: "Ran the focused checks", tool: "Bash", length: 210 },
  { kind: "web", label: "Opened the canvas docs", tool: "WebFetch", length: 42 },
  { kind: "message", label: "Wrote to reviewer", tool: "post", length: 8 },
];

/** Calls with model time between them. The last call can stay open. */
function callsOf(
  id: string,
  from: number,
  count: number,
  options: { open?: boolean; failed?: readonly number[] } = {}
): TraceCall[] {
  let cursor = from;
  return Array.from({ length: count }, (_, index) => {
    const step = STEPS[index % STEPS.length]!;
    const start = cursor + (40 + ((index * 53) % 170)) * SECOND;
    const open = options.open === true && index === count - 1;
    const failed = options.failed?.includes(index) ?? false;
    cursor = start + (step.length + ((index * 29) % 40)) * SECOND;
    return {
      id: `${id}-c${index}`,
      kind: step.kind,
      label: step.label,
      tool: step.tool,
      state: open ? "running" : failed ? "failed" : "done",
      start,
      end: open ? null : cursor,
      error: failed ? "The command ended with code 1: 2 checks failed." : undefined,
    };
  });
}

function workTurn(
  id: string,
  label: string,
  from: number,
  to: number | null,
  count: number,
  failed: readonly number[] = []
): TraceTurn {
  return {
    id,
    kind: "work",
    label,
    state: to === null ? "running" : "done",
    start: at(from),
    end: to === null ? null : at(to),
    calls: callsOf(id, at(from), count, { open: to === null, failed }),
  };
}

export const RUNNING_TURN = workTurn("s1-2", "Fixing the blur after a resize", 135, null, 14, [4]);

export const ROWS: readonly TraceRow[] = [
  {
    id: "lead",
    name: "lead",
    detail: "Splits the work",
    mark: renderMark("lead", 18),
    color: COLOR.lead,
    state: "running",
    startsClosed: true,
    turns: [
      workTurn("lead-1", "Planned the work", 0, 9, 4),
      workTurn("lead-2", "Started the build", 42, 58, 5),
      workTurn("lead-3", "Checked the live view", 128, null, 6),
    ],
  },
  {
    id: "reader-one",
    name: "reader-one",
    detail: "How others show a page",
    mark: renderMark("reader-one", 18),
    color: COLOR.research,
    state: "done",
    turns: [workTurn("r1-1", "Read the first reference", 9, 31, 8)],
  },
  {
    id: "reader-two",
    name: "reader-two",
    detail: "How others stream frames",
    mark: renderMark("reader-two", 18),
    color: COLOR.research,
    state: "done",
    turns: [workTurn("r2-1", "Read the second reference", 10, 41, 9, [4])],
  },
  {
    id: "stream",
    name: "stream",
    detail: "Sharp live view of a page",
    mark: renderMark("stream", 18),
    color: COLOR.build,
    state: "running",
    turns: [workTurn("s1-1", "First version of the live view", 57, 130, 13), RUNNING_TURN],
  },
  {
    id: "native",
    name: "native",
    detail: "The page in its own window",
    mark: renderMark("native", 18),
    color: COLOR.build,
    state: "running",
    turns: [
      workTurn("s2-1", "Opened the page in a window", 60, 118, 9, [4]),
      {
        id: "s2-2",
        kind: "ask",
        label: "Asked which window to keep",
        state: "running",
        start: at(140),
        end: null,
        calls: [],
      },
    ],
  },
  {
    id: "journal",
    name: "journal",
    detail: "History of a page",
    mark: renderMark("journal", 18),
    color: COLOR.build,
    state: "stopped",
    turns: [
      {
        id: "s4-1",
        kind: "wait",
        label: "Waited for stream",
        state: "done",
        start: at(64),
        end: at(92),
        calls: [],
      },
      {
        id: "s4-2",
        kind: "work",
        label: "Saved the media list",
        state: "stopped",
        start: at(92),
        end: at(124),
        calls: [
          ...callsOf("s4-2", at(92), 3),
          {
            id: "s4-2-b",
            kind: "run",
            label: "Started the preview server",
            tool: "Bash",
            state: "background",
            start: at(108),
            end: at(108.2),
          },
          {
            id: "s4-2-u",
            kind: "read",
            label: "Read journal.ts",
            tool: "Read",
            state: "unknown",
            start: at(114),
            end: null,
          },
          {
            id: "s4-2-s",
            kind: "run",
            label: "Ran the media checks",
            tool: "Bash",
            state: "stopped",
            start: at(118),
            end: at(124),
          },
        ],
      },
    ],
  },
  {
    id: "old-reader",
    name: "old-reader",
    detail: "Session deleted",
    mark: renderMark("old-reader", 18),
    color: COLOR.research,
    state: "done",
    turns: [
      {
        id: "o-1",
        kind: "work",
        label: "Compared the menus",
        state: "done",
        start: at(12),
        end: at(28),
        calls: [],
        details: "unavailable",
        detailsNote: "Details are not available. The session was deleted.",
      },
    ],
  },
];

function talkNode(
  id: string,
  color: string,
  state: TalkNodeState,
  stateText: string,
  extra: Partial<TalkNode> = {}
): TalkNode {
  return { id, name: id, color, state, stateText, ...extra };
}

export const NODES: readonly TalkNode[] = [
  talkNode("lead", COLOR.lead, "working", "Working", { center: true, detail: "Splits the work" }),
  talkNode("reader-one", COLOR.research, "done", "Finished", { detail: "How others show a page" }),
  talkNode("reader-two", COLOR.research, "done", "Finished"),
  talkNode("stream", COLOR.build, "working", "Working", {
    detail: "Sharp live view of a page",
    doing: "Fixing the blur after a resize",
  }),
  talkNode("native", COLOR.build, "attention", "Needs you", {
    detail: "The page in its own window",
  }),
  talkNode("contracts", COLOR.build, "done", "Finished"),
  talkNode("journal", COLOR.build, "failed", "Stopped"),
  talkNode("window", COLOR.build, "waiting", "Waits for stream"),
  talkNode("home", COLOR.build, "working", "Working"),
  talkNode("reviewer", COLOR.review, "working", "Working", { detail: "Reads every change" }),
  talkNode("second-reviewer", COLOR.review, "idle", "Not started"),
  talkNode("final-check", COLOR.final, "idle", "Not started"),
];

const TALK: readonly (readonly [string, readonly string[], TalkKind, string])[] = [
  [
    "lead",
    ["reader-one", "reader-two"],
    "handoff",
    "Read the two references and list what they do",
  ],
  ["reader-one", ["lead"], "result", "The first reference draws the page in the app"],
  ["reader-two", ["lead"], "result", "The second reference sends only changed frames"],
  ["lead", ["stream", "native", "contracts"], "handoff", "Three parts start now, contracts first"],
  ["contracts", ["stream", "native"], "decision", "Frames carry the device density"],
  ["stream", ["reviewer"], "result", "The live view is ready for a review"],
  ["reviewer", ["stream"], "problem", "Text is soft after a resize"],
  ["stream", ["reviewer"], "question", "Do I scale in the page or in the frame?"],
  ["reviewer", ["stream"], "note", "Scale in the page"],
  ["lead", ["window", "home", "journal"], "handoff", "The window, the start page and the history"],
  ["window", ["contracts"], "question", "Can one page have two windows?"],
  ["contracts", ["window"], "note", "No, one window for each page"],
  ["journal", ["lead"], "problem", "The media list has no place to stay"],
  ["native", ["you"], "question", "Which window do I keep when both are open?"],
  ["you", ["native"], "note", "Keep the newest one"],
  ["home", ["lead"], "note", "The start page shows the last eight pages"],
  ["reviewer", ["home", "lead"], "result", "The start page is good"],
  ["stream", ["lead"], "result", "The blur is gone at every size"],
];

export const PEOPLE = [
  ...NODES,
  { id: "you", name: "you", color: "var(--color-attn)", self: true },
];

/** The talk repeats, so the pairs have different weights. */
export const MESSAGES: readonly TalkMessage[] = Array.from({ length: 48 }, (_, index) => {
  const [from, to, kind, headline] = TALK[(index * 7) % TALK.length]!;
  return { seq: index + 1, at: at(4 + index * 3.9), from, to, kind, headline };
});

/** 26 nodes and 128 pairs: the largest map. */
export const LARGE_NODES: readonly TalkNode[] = Array.from({ length: 26 }, (_, index) => {
  const color = `var(--color-group-${(index % 8) + 1})`;
  if (index === 0) return NODES[0]!;
  const state = index % 5 === 0 ? "working" : index % 7 === 0 ? "attention" : "done";
  const text = { working: "Working", attention: "Needs you", done: "Finished" }[state];
  return talkNode(`helper-${index}`, color, state, text);
});

export const LARGE_MESSAGES: readonly TalkMessage[] = LARGE_NODES.flatMap((node, first) =>
  LARGE_NODES.slice(first + 1).map((other, second) => ({ node, other, order: first * 31 + second }))
)
  .filter(({ order }) => order % 5 < 2 || order < 25)
  .slice(0, 128)
  .map(({ node, other }, index) => ({
    seq: index + 1,
    at: at(index),
    from: node.id,
    to: [other.id],
    kind: "note" as const,
    headline: "Shares a finding",
  }));
