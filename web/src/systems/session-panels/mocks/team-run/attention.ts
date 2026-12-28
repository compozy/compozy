/** Items of the program that wait for the operator. */
import type { TeamAttention } from "../../lib/team-run/types";
import { teamAction } from "./build-run";
import { MINUTE, TEAM_NOW } from "./members";

const CLOSE = teamAction("finish", "Finish the swarm");

export const STOPPED_MEMBER: TeamAttention = {
  id: "stopped-s4-media-journal",
  code: "member_stopped",
  title: "s4-media-journal stopped",
  member: "s4-media-journal",
  sessionId: "sess-s4-media-journal",
  since: TEAM_NOW - 11 * MINUTE,
  cause: {
    code: "rate_limited",
    until: TEAM_NOW + 30 * MINUTE,
    detail: "429: hourly request limit reached",
  },
  actions: [
    teamAction("retry-s4", "Try again"),
    teamAction("dismiss-s4", "Dismiss", {
      tool: "ext__swarm__dismiss_need",
      input: { key: "stopped-s4-media-journal", occurrence: "s4-first-stop" },
    }),
  ],
};

export const STOPPED_REVIEW: TeamAttention = {
  ...STOPPED_MEMBER,
  id: "stopped-review-fable",
  title: "review-fable stopped",
  member: "review-fable",
  sessionId: "sess-review-fable",
  cause: { code: "crashed", detail: "The process ended with code 1" },
  actions: [teamAction("retry-review", "Try again")],
};

export const LIMIT_REACHED: TeamAttention = {
  id: "limit",
  code: "limit",
  title: "The swarm used all of its 250M tokens",
  detail:
    "Work stopped at a safe point. Raise the limit to continue, or finish with what is ready.",
  since: TEAM_NOW - 6 * MINUTE,
  actions: [CLOSE],
};

export const NOBODY_WORKS: TeamAttention = {
  id: "quiet",
  code: "quiet",
  title: "Nobody has worked for 38 minutes",
  detail: "The lead has not given out new work. Ask it to continue, or finish the swarm.",
  since: TEAM_NOW - 38 * MINUTE,
  actions: [CLOSE, teamAction("nudge", "Ask the lead to continue", { tone: "primary" })],
};

export const LEAD_ARCHIVED: TeamAttention = {
  id: "lead-archived",
  code: "lead_archived",
  title: "The lead session is archived",
  detail: "All tasks are finished, but only the lead can close the swarm.",
  sessionId: "sess-lead",
  since: TEAM_NOW - 52 * MINUTE,
  actions: [teamAction("close", "Close the swarm", { tone: "primary" })],
};

export const DEADLOCK: TeamAttention = {
  id: "deadlock",
  code: "wait_cycle",
  title: "s1-stream and s5-window wait for each other",
  detail: "Neither can continue alone. Tell one of them to go first.",
  since: TEAM_NOW - 17 * MINUTE,
  actions: [
    teamAction("first-s5", "Let s5-window go first"),
    teamAction("first-s1", "Let s1-stream go first", { tone: "primary" }),
  ],
};
