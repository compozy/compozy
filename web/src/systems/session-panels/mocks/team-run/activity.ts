/** The Activity section of a fixture run: its messages, its pairs and its token reports. */
import { LEAD_GROUP_ID } from "../../lib/team-run/identity";
import type {
  TeamActivity,
  TeamMark,
  TeamMessageKind,
  TeamPair,
  TeamRun,
  TeamSpan,
  TeamTokenRow,
} from "../../lib/team-run/types";
import { MINUTE } from "./members";

/** `[number, minute, author, readers, kind, headline, replyTo]`. */
type FixtureMark = readonly [
  number,
  number,
  string,
  readonly string[],
  TeamMessageKind,
  string,
  number?,
];

const MARKS: readonly FixtureMark[] = [
  [
    12,
    36,
    "ref-synara-panel",
    ["lead"],
    "result",
    "Synara never jumps because the page keeps its size while the panel moves.",
  ],
  [
    19,
    57,
    "review-fable",
    ["lead"],
    "decision",
    "The plan is approved with two changes: write the shared messages first, and split the window work.",
  ],
  [
    24,
    59,
    "lead",
    ["s1-stream", "s2-native", "s3-contracts", "s4-media-journal"],
    "handoff",
    "The build starts. s3-contracts writes the shared messages, and the others begin their first version.",
  ],
  [
    61,
    98,
    "s4-media-journal",
    ["lead"],
    "note",
    "Images from a page are saved. Downloads are next.",
  ],
  [
    88,
    121,
    "s3-contracts",
    ["s1-stream", "s2-native"],
    "handoff",
    "The shared message list is ready: 14 messages that both sides use.",
  ],
  [
    102,
    130,
    "review-fable",
    ["s1-stream", "lead"],
    "problem",
    "Text stays soft for seconds after a resize. The live view goes back for a fix.",
  ],
  [
    107,
    138,
    "lead",
    ["s1-stream"],
    "decision",
    "Fix the soft text first. The other two points can follow in the same change.",
    102,
  ],
  [
    113,
    149,
    "s5-window",
    ["s1-stream"],
    "question",
    "Which size message is final? I wait for it before I continue the window.",
  ],
  [
    118,
    156,
    "s6-home",
    ["lead"],
    "note",
    "The start page is ready. Saved tabs start after s5-window.",
  ],
  [
    126,
    176,
    "s1-stream",
    ["review-fable", "lead"],
    "handoff",
    "The blur after a resize is fixed, and the live view is ready for a second check.",
    102,
  ],
  [
    131,
    183,
    "review-fable",
    ["lead", "s1-stream"],
    "decision",
    "The three fixes are good. A slow network needs one more choice: show progress, or lower the sharpness.",
    126,
  ],
  [
    134,
    186,
    "s2-native",
    ["you"],
    "question",
    "Should a page stay signed in when you move it to another window?",
  ],
  [
    136,
    189,
    "s4-media-journal",
    ["lead"],
    "note",
    "The first download is saved with its page. The list of downloads is next.",
  ],
];

const FINAL_MARKS: readonly FixtureMark[] = [
  [
    391,
    648,
    "qa-lab",
    ["lead"],
    "result",
    "I used the browser for 1 h 40 min on three sites. Both small problems I found are fixed.",
  ],
  [
    405,
    662,
    "final-astra",
    ["lead"],
    "decision",
    "I approve the full change. Nothing is left for a later round.",
  ],
  [
    412,
    684,
    "lead",
    ["you"],
    "result",
    "Delivered in two pull requests. Two checks are left for you.",
  ],
];

/** `[a, b, a to b, b to a]`, for the full run. */
const TALK: readonly (readonly [string, string, number, number])[] = [
  ["lead", "ref-synara-agent", 1, 2],
  ["lead", "ref-synara-panel", 1, 2],
  ["lead", "ref-t3-native", 2, 2],
  ["lead", "ref-t3-stream", 1, 2],
  ["lead", "s1-stream", 5, 4],
  ["lead", "s2-native", 4, 3],
  ["lead", "s3-contracts", 2, 3],
  ["lead", "s4-media-journal", 1, 3],
  ["lead", "s5-window", 2, 2],
  ["lead", "s6-home", 1, 2],
  ["lead", "review-fable", 2, 4],
  ["s1-stream", "s3-contracts", 1, 3],
  ["s2-native", "s3-contracts", 1, 2],
  ["s1-stream", "s5-window", 2, 3],
  ["review-fable", "s1-stream", 4, 2],
  ["s5-window", "s6-home", 1, 1],
  ["lead", "phone-tabs", 1, 1],
  ["lead", "phone-gestures", 1, 1],
  ["lead", "phone-keyboard", 1, 1],
  ["guide-start", "lead", 1, 1],
  ["guide-sign-in", "lead", 1, 1],
  ["phone-offline", "phone-tabs", 2, 1],
  ["guide-sign-in", "guide-start", 1, 1],
];

function toMark(start: number, mark: FixtureMark): TeamMark {
  const [number, minute, member, to, kind, headline, replyTo] = mark;
  return {
    id: `message:${number}`,
    member,
    to,
    at: start + minute * MINUTE,
    kind,
    number,
    headline,
    replyTo,
    part: `text:sw_browser:message:${number}`,
  };
}

/** Shares the tokens of each participant over its turns, by their length. */
function withTokens(run: TeamRun, spans: readonly TeamSpan[], edge: number): readonly TeamSpan[] {
  const worked = new Map<string, number>();
  const lengthOf = (span: TeamSpan) => (span.to ?? edge) - span.from;
  for (const span of spans) {
    if (span.kind === "work") {
      worked.set(span.member, (worked.get(span.member) ?? 0) + lengthOf(span));
    }
  }
  const total = new Map(run.members.map(member => [member.name, member.tokens]));
  return spans.map(span => {
    const tokens = total.get(span.member);
    if (span.kind !== "work" || tokens === undefined) return span;
    const share = lengthOf(span) / (worked.get(span.member) || 1);
    return { ...span, tokens: Math.round(tokens * share) };
  });
}

function pairsOf(names: ReadonlySet<string>): readonly TeamPair[] {
  return TALK.flatMap(([left, right, forward, back]) => {
    if (!names.has(left) || !names.has(right)) return [];
    return left < right
      ? [{ a: left, b: right, ab: forward, ba: back }]
      : [{ a: right, b: left, ab: back, ba: forward }];
  }).sort((x, y) => y.ab + y.ba - (x.ab + x.ba));
}

function tokenRows(run: TeamRun): readonly TeamTokenRow[] {
  return run.members.flatMap(member =>
    member.state === "ready"
      ? []
      : [
          {
            member: member.name,
            groupId: member.role === "lead" ? LEAD_GROUP_ID : member.groupId,
            model: member.tokens === undefined ? undefined : member.model,
            state: member.state,
            tokens: member.tokens,
          },
        ]
  );
}

/** The run with its Activity section. The timeline is the one of Overview, with its messages. */
export function withActivity(run: TeamRun): TeamRun & { activity: TeamActivity } {
  const source = run.overview?.run;
  if (!source) throw new Error("The fixture run has no timeline");
  const names = new Set(run.members.map(member => member.name));
  const minutes = (source.to - source.from) / MINUTE;
  const fixtures = [...MARKS, ...(run.state === "finished" ? FINAL_MARKS : [])];
  const marks = fixtures.flatMap(mark =>
    mark[1] <= minutes && names.has(mark[2]) ? [toMark(source.from, mark)] : []
  );
  return {
    ...run,
    activity: {
      timeline: { ...source, spans: withTokens(run, source.spans, source.to), marks },
      pairs: marks.length > 0 ? pairsOf(names) : [],
      tokens: tokenRows(run),
    },
  };
}
