/** The members of the approved prototype, 3 h 14 min after the run began. Times are minutes of the run. */
import { LEAD_GROUP_ID } from "../../lib/team-run/identity";
import type {
  TeamCause,
  TeamGroup,
  TeamMember,
  TeamSpan,
  TeamSpanKind,
  WorkState,
} from "../../lib/team-run/types";

/** The fixed present of each fixture, so a drawing never depends on the clock. */
export const TEAM_NOW = Date.parse("2026-12-09T16:30:00Z");
export const MINUTE = 60_000;

/** `[from, to, label, kind]`. `null` runs to the live edge. */
export type FixtureWork = readonly [number, number | null, string, TeamSpanKind?];

export interface FixtureMember {
  name: string;
  groupId?: string;
  task: string;
  state: WorkState;
  headline?: string;
  since: number;
  waitingFor?: string;
  cause?: TeamCause;
  work: readonly FixtureWork[];
  provider: string;
  model: string;
  /** Absent when the provider reports no usage. */
  tokens?: number;
}

export const TEAM_GROUPS: readonly TeamGroup[] = [
  { id: "research", title: "Research", kind: "research" },
  { id: "build", title: "Build", kind: "build" },
  { id: "review", title: "Review", kind: "review" },
  { id: "check", title: "Final check", kind: "check" },
];

const CLAUDE = { provider: "claude", model: "Opus 5.6 High" };
const CODEX = { provider: "codex", model: "GPT-6.3 Astra High" };

export const TEAM_LEAD: FixtureMember = {
  name: LEAD_GROUP_ID,
  task: "",
  state: "working",
  headline: "Reading the last reports",
  since: 188,
  work: [
    [0, 9, "Splitting the objective"],
    [43, 59, "Writing the plan"],
    [88, 96, "Adding the window work"],
    [131, 138, "Returning the live view for a fix"],
    [188, null, "Reading the last reports"],
  ],
  ...CLAUDE,
  tokens: 14_000_000,
};

export const TEAM_MEMBERS: readonly FixtureMember[] = [
  {
    name: "ref-synara-agent",
    groupId: "research",
    task: "How Synara lets an agent use the browser",
    state: "finished",
    headline: "The agent and the person share one page, and each sees what the other does.",
    since: 31,
    work: [[9, 31, "Reading how Synara shares the page"]],
    ...CLAUDE,
    tokens: 9_400_000,
  },
  {
    name: "ref-synara-panel",
    groupId: "research",
    task: "How Synara shows the page beside a chat",
    state: "finished",
    headline: "The page keeps its size when the panel moves, so nothing jumps.",
    since: 36,
    work: [[9, 36, "Measuring the Synara panel"]],
    ...CLAUDE,
    tokens: 11_200_000,
  },
  {
    name: "ref-t3-native",
    groupId: "research",
    task: "How T3 Code opens a native page",
    state: "finished",
    headline: "A native page is sharper, but it always draws on top of other windows.",
    since: 42,
    work: [[10, 42, "Testing the native page"]],
    ...CODEX,
    tokens: 14_800_000,
  },
  {
    name: "ref-t3-stream",
    groupId: "research",
    task: "How T3 Code streams the page",
    state: "finished",
    headline: "Sending only the changed parts keeps text sharp at half the traffic.",
    since: 39,
    work: [[10, 39, "Measuring the page stream"]],
    ...CODEX,
    tokens: 12_600_000,
  },
  {
    name: "s1-stream",
    groupId: "build",
    task: "Sharp live view of the page",
    state: "working",
    headline: "Comparing text sharpness on a Retina screen",
    since: 138,
    work: [
      [58, 131, "First version of the live view"],
      [138, null, "Fixing the blur after a resize"],
    ],
    ...CODEX,
    tokens: 41_300_000,
  },
  {
    name: "s2-native",
    groupId: "build",
    task: "Native page inside the desktop window",
    state: "needs_you",
    headline: "Asked if a page stays signed in when it moves to another window",
    since: 186,
    work: [
      [60, 112, "First native page"],
      [121, 186, "Moving a page between windows"],
      [186, null, "Waiting for your answer", "needs_you"],
    ],
    ...CODEX,
    tokens: 38_900_000,
  },
  {
    name: "s3-contracts",
    groupId: "build",
    task: "Shared messages between the app and the browser",
    state: "finished",
    headline: "Both sides now use one list of 14 messages. The other members build on it.",
    since: 121,
    work: [[58, 121, "Writing the shared messages"]],
    ...CLAUDE,
    tokens: 22_100_000,
  },
  {
    name: "s4-media-journal",
    groupId: "build",
    task: "Keep a history of images and downloads",
    state: "working",
    headline: "Writing the page that lists downloads",
    since: 109,
    work: [
      [61, 98, "Saving images"],
      [109, null, "Building the history page"],
    ],
    ...CLAUDE,
    tokens: 27_500_000,
  },
  {
    name: "s5-window",
    groupId: "build",
    task: "Move and resize the browser window",
    state: "waiting",
    headline: "Needs the final size message",
    since: 149,
    waitingFor: "s1-stream",
    work: [
      [96, 149, "Moving the window"],
      [149, null, "Waiting for s1-stream", "wait"],
    ],
    ...CODEX,
    tokens: 16_700_000,
  },
  {
    name: "s6-home",
    groupId: "build",
    task: "Start page and saved tabs",
    state: "waiting",
    headline: "Starts again after s5-window",
    since: 156,
    waitingFor: "s5-window",
    work: [
      [102, 156, "Drawing the start page"],
      [156, null, "Waiting for s5-window", "wait"],
    ],
    ...CLAUDE,
    tokens: 13_900_000,
  },
  {
    name: "review-fable",
    groupId: "review",
    task: "Check the plan and the live view",
    state: "working",
    headline: "Reading how the live view handles a slow network",
    since: 171,
    work: [
      [46, 57, "Checking the plan"],
      [118, 130, "First check of the live view"],
      [171, null, "Second check of the live view"],
    ],
    provider: "claude",
    model: "Fable 5.2 High",
    tokens: 18_800_000,
  },
  {
    name: "review-astra",
    groupId: "review",
    task: "Check the native page and the window",
    state: "ready",
    headline: "Starts when the build is ready",
    since: 59,
    work: [],
    ...CODEX,
  },
  {
    name: "final-astra",
    groupId: "review",
    task: "Last look at the code",
    state: "ready",
    headline: "Starts after both reviews",
    since: 59,
    work: [],
    ...CODEX,
  },
  {
    name: "final-opus",
    groupId: "review",
    task: "Last look at the screens",
    state: "ready",
    headline: "Starts after both reviews",
    since: 59,
    work: [],
    ...CLAUDE,
  },
  {
    name: "qa-lab",
    groupId: "check",
    task: "Use the browser like a person",
    state: "ready",
    headline: "Starts when the build is ready",
    since: 59,
    work: [],
    ...CLAUDE,
  },
];

export function patchMembers(
  members: readonly FixtureMember[],
  patches: Readonly<Record<string, Partial<FixtureMember>>>
): readonly FixtureMember[] {
  return members.map(member => ({ ...member, ...patches[member.name] }));
}

/** The member in the model of the views. `start` is the first moment of the run. */
export function toTeamMember(member: FixtureMember, start: number): TeamMember {
  const lead = member.name === LEAD_GROUP_ID;
  return {
    name: member.name,
    role: lead ? "lead" : "member",
    groupId: member.groupId,
    state: member.state,
    task: member.task,
    headline: member.headline,
    since: start + member.since * MINUTE,
    waitingFor: member.waitingFor,
    cause: member.cause,
    sessionId: `sess-${member.name}`,
    provider: member.provider,
    model: member.model,
    tokens: member.tokens,
    part: `member:sw_browser:${member.name}`,
    actions: [],
  };
}

export function toTeamSpans(member: FixtureMember, start: number): readonly TeamSpan[] {
  return member.work.map(([from, to, label, kind = "work"], index) => ({
    id: `${member.name}:${index}`,
    member: member.name,
    from: start + from * MINUTE,
    to: to === null ? null : start + to * MINUTE,
    kind,
    label,
    model: kind === "work" ? member.model : undefined,
  }));
}
