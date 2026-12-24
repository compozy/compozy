/** The Activity section of a fixture run: its messages, its pairs and its token reports. */
import { LEAD_GROUP_ID } from "../../lib/team-run/identity";
import type { TeamMessage } from "../../lib/team-run/conversation-types";
import type {
  TeamActivity,
  TeamMark,
  TeamPair,
  TeamRun,
  TeamSpan,
  TeamTokenRow,
} from "../../lib/team-run/types";
import { teamMessages } from "./messages";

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

function toMark(message: TeamMessage, at: number): TeamMark {
  const { number, from, to, kind, headline, replyTo } = message;
  return { id: `message:${number}`, member: from, to, at, kind, number, headline, replyTo };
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
  const messages = teamMessages(run);
  const marks = messages.flatMap(message => {
    const { at, from } = message;
    return at !== undefined && at <= source.to && names.has(from) ? [toMark(message, at)] : [];
  });
  return {
    ...run,
    conversation: {
      feedId: "feed",
      entries: messages,
      first: messages[0]?.number ?? 0,
      last: messages.at(-1)?.number ?? 0,
      total: messages.length,
      hasEarlier: false,
    },
    activity: {
      timeline: { ...source, spans: withTokens(run, source.spans, source.to), marks },
      pairs: marks.length > 0 ? pairsOf(names) : [],
      tokens: tokenRows(run),
    },
  };
}
