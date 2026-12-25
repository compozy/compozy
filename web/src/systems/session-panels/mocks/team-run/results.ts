/** Finished runs. The outcome, the links and the left items are optional reports of the lead. */
import type { TeamResult, TeamRun } from "../../lib/team-run/types";
import { buildTeamRun, teamAction, type FixtureRun } from "./build-run";
import { teamImages } from "./images";
import { MINUTE, patchMembers, TEAM_MEMBERS, TEAM_NOW, type FixtureMember } from "./members";

const LENGTH = 684;
const AGO = 22;
const START = TEAM_NOW - (LENGTH + AGO) * MINUTE;

/** Work periods of each member in the full run, in minutes. */
const PERIODS: Readonly<Record<string, readonly (readonly [number, number])[]>> = {
  "ref-synara-agent": [[9, 31]],
  "ref-synara-panel": [[9, 36]],
  "ref-t3-native": [[10, 42]],
  "ref-t3-stream": [[10, 39]],
  "s1-stream": [
    [58, 131],
    [138, 246],
    [331, 372],
  ],
  "s2-native": [
    [60, 112],
    [121, 186],
    [204, 318],
  ],
  "s3-contracts": [
    [58, 121],
    [402, 428],
  ],
  "s4-media-journal": [
    [61, 98],
    [109, 262],
  ],
  "s5-window": [
    [96, 149],
    [247, 356],
  ],
  "s6-home": [
    [102, 156],
    [357, 431],
  ],
  "review-fable": [
    [46, 57],
    [118, 130],
    [171, 199],
    [320, 366],
  ],
  "review-astra": [
    [357, 402],
    [433, 471],
  ],
  "final-astra": [
    [472, 541],
    [596, 622],
  ],
  "final-opus": [[474, 529]],
  "qa-lab": [
    [436, 470],
    [542, 648],
  ],
};

const HEADLINES: Readonly<Record<string, string>> = {
  "s1-stream": "Text is as sharp as in a normal browser, also after a resize.",
  "s2-native": "A native page now lives inside the window and stays under menus.",
  "s4-media-journal": "Every image and download has a history with its page.",
  "s5-window": "You can move and resize the window. The page stays as it was.",
  "s6-home": "A start page, and the same tabs after a restart.",
  "review-fable": "Approved the plan and the live view after two rounds.",
  "review-astra": "Approved the native page and the window after one fix.",
  "final-astra": "Read the full change and approved it.",
  "final-opus": "Looked at 31 screens and approved them.",
  "qa-lab": "Used the browser for 1 h 40 min and found 2 small problems. Both are fixed.",
};

const FINISHED_MEMBERS: readonly FixtureMember[] = TEAM_MEMBERS.map(member => {
  const periods = PERIODS[member.name] ?? [];
  return {
    ...member,
    state: "finished",
    headline: HEADLINES[member.name] ?? member.headline,
    since: periods.at(-1)?.[1] ?? LENGTH,
    waitingFor: undefined,
    work: periods.map(([from, to]) => [from, to, member.task] as const),
    // The provider of this member reports no usage.
    tokens: member.name === "qa-lab" ? undefined : Math.round((member.tokens ?? 15_000_000) * 3.1),
  };
});

const TOKENS = 1_714_000_000;

function tokensOf(members: readonly FixtureMember[]): number {
  return members.reduce((sum, member) => sum + (member.tokens ?? 0), 0);
}

const LEAD: Partial<FixtureMember> = {
  tokens: TOKENS - tokensOf(FINISHED_MEMBERS),
  state: "finished",
  headline: undefined,
  since: LENGTH,
  work: (
    [
      [0, 9],
      [43, 59],
      [88, 96],
      [131, 138],
      [188, 205],
      [318, 332],
      [430, 437],
      [540, 546],
      [648, 684],
    ] as const
  ).map(([from, to]) => [from, to, "Leading the work"] as const),
};

export const TEAM_SUMMARY = `The built-in browser is complete in two merges on \`main\`.

- **#2366**: sharp pages, the native page, tabs, the start page, the history and the settings.
- **#2372**: the defects that were open at the first merge.

**Review.** \`final-astra\` approved every change. No review item is open.

**Checks.** 59 checks passed on the last change.

**Still open for you.** The check on a Retina screen and on two monitors, before the release.`;

const DELIVERED: TeamResult = {
  outcome: "delivered",
  sentence:
    "The built-in browser now shows sharp pages, opens fast, and keeps your place when you move its window.",
  links: [
    { label: "Open pull request #2366", url: "https://example.com/pull/2366" },
    { label: "#2372", url: "https://example.com/pull/2372" },
  ],
  proof: "59 checks passed",
  left: [
    {
      id: "left-1",
      title: "Look at a page on a Retina screen and on two monitors",
      detail: "The members have no real monitors, so they could not check this.",
      handled: false,
      action: teamAction("left-1", "Mark as handled"),
    },
    {
      id: "left-2",
      title: "Sign in to your own accounts once before you publish",
      detail: "The members used test accounts only.",
      handled: false,
      action: teamAction("left-2", "Mark as handled"),
    },
  ],
  images: teamImages(START),
  summary: { text: TEAM_SUMMARY, truncated: false },
  kept: [],
};

const FINISHED: FixtureRun = {
  state: "finished",
  length: LENGTH,
  ago: AGO,
  members: FINISHED_MEMBERS,
  lead: LEAD,
  tokens: TOKENS,
  limit: null,
  images: teamImages(START),
};

function finishedRun(result: TeamResult, input: Partial<FixtureRun> = {}): TeamRun {
  return buildTeamRun({ ...FINISHED, images: result.images, ...input, result: () => result });
}

export const DELIVERED_RUN = finishedRun(DELIVERED);

export const DELIVERED_CLEAN_RUN = finishedRun({ ...DELIVERED, left: [], images: [] });

const CLOSED: Partial<FixtureMember> = {
  state: "closed",
  headline: "Closed by the lead before it was ready.",
};

export const PARTLY_RUN = finishedRun(
  {
    ...DELIVERED,
    outcome: "partly",
    sentence:
      "Pages are sharp and the window moves freely. The start page and the download history are not ready.",
    links: [{ label: "Open pull request #2366", url: "https://example.com/pull/2366" }],
    left: [
      {
        id: "left-1",
        title: "Decide if you merge without the start page",
        detail: "The two unfinished parts are not in the pull request, so the merge is safe.",
        handled: false,
        action: teamAction("left-1", "Mark as handled"),
      },
    ],
    images: DELIVERED.images.slice(0, 2),
    kept: [
      {
        member: "s6-home",
        path: "~/.compozy/worktrees/browser-start-page",
        reason: "Holds work that is not merged",
      },
      {
        member: "s4-media-journal",
        path: "~/.compozy/worktrees/browser-history",
        reason: "Holds work that is not merged",
      },
    ],
  },
  {
    members: patchMembers(FINISHED_MEMBERS, { "s6-home": CLOSED, "s4-media-journal": CLOSED }),
  }
);

const CANCEL_MINUTE = 171;
const CANCEL_LEAD_TOKENS = 11_000_000;

/** The roster at the moment of the stop. */
const CANCELLED_MEMBERS: readonly FixtureMember[] = TEAM_MEMBERS.map(member => {
  const finished = member.state === "finished";
  return {
    ...member,
    state: finished ? "finished" : "closed",
    headline: finished ? member.headline : "Stopped when the swarm was cancelled.",
    since: finished ? member.since : CANCEL_MINUTE,
    tokens: finished ? member.tokens : Math.round((member.tokens ?? 0) * 0.75),
    waitingFor: undefined,
    work: member.work.flatMap(([from, to, label, kind]) =>
      from < CANCEL_MINUTE && kind === undefined
        ? [[from, Math.min(to ?? CANCEL_MINUTE, CANCEL_MINUTE), label] as const]
        : []
    ),
  };
});

export const CANCELLED_RUN = finishedRun(
  {
    outcome: "cancelled",
    sentence: "You stopped this swarm. Nothing was merged.",
    links: [],
    left: [],
    images: [],
    summary: {
      text: "The operator cancelled the swarm. The research reports stay in the conversation. Six working copies hold unfinished work.",
      truncated: false,
    },
    kept: CANCELLED_MEMBERS.flatMap(({ name, groupId }) =>
      groupId === "build"
        ? [
            {
              member: name,
              path: `~/.compozy/worktrees/browser-${name}`,
              reason: "Holds work that is not merged",
            },
          ]
        : []
    ),
  },
  {
    length: CANCEL_MINUTE,
    members: CANCELLED_MEMBERS,
    lead: {
      ...LEAD,
      since: CANCEL_MINUTE,
      tokens: CANCEL_LEAD_TOKENS,
      work: LEAD.work?.slice(0, 4),
    },
    tokens: CANCEL_LEAD_TOKENS + tokensOf(CANCELLED_MEMBERS),
    limit: 500_000_000,
  }
);

/** An older run, or a lead that sent only text. */
export const NO_REPORT_RUN = finishedRun({
  links: [],
  left: [],
  images: [],
  summary: { text: TEAM_SUMMARY, truncated: false },
  kept: [],
});
