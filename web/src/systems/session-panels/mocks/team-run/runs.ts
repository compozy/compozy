/** One run for each situation that Overview, Conversation and Team must explain. */
import type { TeamGroup, WorkState } from "../../lib/team-run/types";
import {
  DEADLOCK,
  LEAD_ARCHIVED,
  LIMIT_REACHED,
  NOBODY_WORKS,
  STOPPED_MEMBER,
  STOPPED_REVIEW,
} from "./attention";
import { buildTeamRun, type FixtureRun } from "./build-run";
import { earlyTeamImages } from "./images";
import {
  MINUTE,
  patchMembers,
  TEAM_LEAD,
  TEAM_MEMBERS,
  TEAM_NOW,
  type FixtureMember,
  type FixtureWork,
} from "./members";

const LENGTH = 194;

const WORKING: FixtureRun = {
  length: LENGTH,
  members: TEAM_MEMBERS,
  tokens: 241_000_000,
  limit: 500_000_000,
  unread: true,
  images: earlyTeamImages(TEAM_NOW - LENGTH * MINUTE),
};

/** `s2-native` asks a question. The session has the question, so it is not an item of the program. */
export const WORKING_RUN = buildTeamRun(WORKING);

const CALM: FixtureRun = {
  ...WORKING,
  members: patchMembers(TEAM_MEMBERS, {
    "s2-native": {
      state: "working",
      headline: "Moving a signed-in page between two windows",
      since: 121,
      work: [
        [60, 112, "First native page"],
        [121, null, "Moving a page between windows"],
      ],
    },
  }),
};

export const CALM_RUN = buildTeamRun(CALM);

/** Facts that arrived only in part: one member has no token report, and two notifications failed. */
export const PARTIAL_RUN = buildTeamRun({
  ...CALM,
  members: patchMembers(CALM.members, { "s5-window": { tokens: undefined } }),
  tokens: 224_300_000,
  partial: true,
  delivery: {
    text: "2 notifications had a problem",
    detail: "1 not delivered · 1 not confirmed. The messages stay in Conversation.",
  },
});

export const STOPPED_RUN = buildTeamRun({
  ...CALM,
  members: patchMembers(CALM.members, {
    "s4-media-journal": {
      state: "failed",
      headline: undefined,
      cause: { code: "rate_limited", until: TEAM_NOW + 30 * MINUTE },
      since: 183,
      work: [
        [61, 98, "Saving images"],
        [109, 183, "Building the history page"],
        [183, null, "Stopped: hourly limit", "failed"],
      ],
    },
  }),
  attention: [STOPPED_MEMBER],
});

export const MANY_RUN = buildTeamRun({
  ...WORKING,
  members: patchMembers(TEAM_MEMBERS, {
    "s4-media-journal": {
      state: "needs_you",
      headline: "Asked to fill a test disk",
      since: 189,
      work: [
        [61, 98, "Saving images"],
        [109, 189, "Building the history page"],
        [189, null, "Waiting for your approval", "needs_you"],
      ],
    },
    "review-fable": {
      state: "failed",
      headline: undefined,
      cause: { code: "crashed" },
      since: 183,
      work: [
        [46, 57, "Checking the plan"],
        [118, 130, "First check of the live view"],
        [171, 183, "Second check of the live view"],
        [183, null, "Stopped: the session closed", "failed"],
      ],
    },
  }),
  attention: [STOPPED_REVIEW],
});

export const DEADLOCK_RUN = buildTeamRun({
  ...CALM,
  members: patchMembers(CALM.members, {
    "s1-stream": {
      state: "waiting",
      headline: "Needs the window size from s5-window",
      since: 177,
      waitingFor: "s5-window",
      work: [
        [58, 131, "First version of the live view"],
        [138, 177, "Fixing the blur after a resize"],
        [177, null, "Waiting for s5-window", "wait"],
      ],
    },
  }),
  attention: [DEADLOCK],
});

function endOpenWork(work: readonly FixtureWork[], minute: number): readonly FixtureWork[] {
  return work.map(([from, to, label, kind]) => [from, to ?? minute, label, kind] as const);
}

/** Ends the open work at `minute`. The run stands still from there on. */
function standStill(members: readonly FixtureMember[], minute: number): readonly FixtureMember[] {
  return members.map(member =>
    member.state === "working"
      ? {
          ...member,
          state: "idle",
          since: minute,
          headline: `Stopped after: ${member.headline ?? member.task}`,
          work: endOpenWork(member.work, minute),
        }
      : member
  );
}

const QUIET_LEAD: Partial<FixtureMember> = {
  state: "idle",
  headline: undefined,
  since: 138,
  work: TEAM_LEAD.work.slice(0, 4),
};

export const PAUSED_RUN = buildTeamRun({
  ...CALM,
  state: "paused",
  pauseCause: "manual",
  members: standStill(CALM.members, 182),
  lead: QUIET_LEAD,
});

export const LIMIT_RUN = buildTeamRun({
  ...CALM,
  state: "paused",
  pauseCause: "limit",
  members: standStill(CALM.members, 188),
  lead: QUIET_LEAD,
  attention: [LIMIT_REACHED],
  tokens: 250_000_000,
  limit: 250_000_000,
});

export const QUIET_RUN = buildTeamRun({
  ...CALM,
  state: "quiet",
  members: standStill(CALM.members, 156),
  lead: QUIET_LEAD,
  attention: [NOBODY_WORKS],
});

function finishAll(members: readonly FixtureMember[], minute: number): readonly FixtureMember[] {
  return members.map((member, index) => {
    if (member.state === "finished") return member;
    const work = endOpenWork(
      member.work.filter(([, , , kind]) => kind === undefined),
      minute - 18 + (index % 4) * 4
    );
    return {
      ...member,
      state: "finished",
      since: minute,
      waitingFor: undefined,
      headline: "Finished and checked by the reviewers.",
      work: work.length > 0 ? work : [[96 + index, minute, member.task] as const],
    };
  });
}

export const LEAD_ARCHIVED_RUN = buildTeamRun({
  ...CALM,
  state: "paused",
  pauseCause: "lead_archived",
  members: finishAll(TEAM_MEMBERS, 142),
  lead: QUIET_LEAD,
  attention: [LEAD_ARCHIVED],
  unread: false,
});

export const STARTING_RUN = buildTeamRun({
  ...CALM,
  state: "starting",
  length: 2,
  groups: [],
  members: [],
  lead: { since: 0, work: [[0, null, "Splitting the objective"]], headline: undefined },
  tokens: 310_000,
  unread: false,
  images: [],
});

const VOLUME_GROUPS: readonly TeamGroup[] = [
  { id: "research", title: "Research", kind: "research" },
  { id: "build", title: "Build", kind: "build" },
  { id: "phone", title: "Phone", kind: "mobile" },
  { id: "docs", title: "Guides", kind: "docs" },
  { id: "review", title: "Review", kind: "review" },
  { id: "check", title: "Final check", kind: "check" },
];

const VOLUME_EXTRA: readonly (readonly [string, string, string, WorkState])[] = [
  ["phone-tabs", "phone", "Tabs on the phone", "working"],
  ["phone-gestures", "phone", "Back and forward with a swipe", "working"],
  ["phone-keyboard", "phone", "Typing in a page on the phone", "working"],
  ["phone-offline", "phone", "Message when the connection drops", "waiting"],
  ["phone-notify", "phone", "Download notices", "ready"],
  ["guide-start", "docs", "Guide: open your first page", "working"],
  ["guide-sign-in", "docs", "Guide: sign in and stay signed in", "working"],
  ["guide-share-with-agent", "docs", "Guide: share a page with an agent", "ready"],
  ["guide-pt-br", "docs", "Guides in Portuguese", "ready"],
  ["qa-phone", "check", "Use the phone browser like a person", "ready"],
  ["qa-second-screen", "check", "Use two screens at once", "ready"],
];

function volumeWork(state: WorkState, from: number, task: string): readonly FixtureWork[] {
  if (state === "working") return [[from, null, task]];
  if (state !== "waiting") return [];
  return [
    [from, 170, task],
    [170, null, "Waiting for phone-tabs", "wait"],
  ];
}

const VOLUME_HEADLINE: Partial<Record<WorkState, string>> = {
  waiting: "Needs the page from phone-tabs",
  ready: "Starts when the build is ready",
};

/** 26 members in six groups. */
export const VOLUME_RUN = buildTeamRun({
  ...WORKING,
  title: "Better browser inside the app and on the phone, with new guides in two languages",
  groups: VOLUME_GROUPS,
  members: [
    ...TEAM_MEMBERS,
    ...VOLUME_EXTRA.map(([name, groupId, task, state], index): FixtureMember => {
      const from = 92 + index * 7;
      return {
        name,
        groupId,
        task,
        state,
        headline: VOLUME_HEADLINE[state] ?? `Working on: ${task.toLowerCase()}`,
        since: state === "waiting" ? 170 : from,
        waitingFor: state === "waiting" ? "phone-tabs" : undefined,
        work: volumeWork(state, from, task),
        provider: index % 2 === 0 ? "claude" : "codex",
        model: index % 2 === 0 ? "Opus 5.6 High" : "GPT-6.3 Astra High",
        tokens: state === "ready" ? undefined : 6_000_000 + index * 900_000,
      };
    }),
  ],
  tokens: 318_000_000,
  memberLimit: 24,
});
