/**
 * Assembled SwarmSnapshot presets for every screen and state across all lanes.
 * All numbers agree with `members.ts`, `assignments.ts`, `messages.ts`, `captures.ts`, and `selectors.ts`.
 */
import type { SwarmSnapshot } from "../model";
import { MANY_ATTENTION_PULSE_EVENTS, NORMAL_PULSE_EVENTS } from "./activity";
import {
  MANY_ATTENTION_ITEMS,
  NORMAL_ASSIGNMENTS,
  NORMAL_GROUPS,
  QUESTION_CUTOVER_ITEM,
  VOLUME_ASSIGNMENTS,
  VOLUME_GROUPS,
  VOLUME_RETRY_CAP_ITEM,
} from "./assignments";
import {
  ALL_STATES_MEMBERS,
  CALM_MEMBERS,
  FINISHED_MEMBERS,
  LEAD_MEMBER,
  NORMAL_MEMBERS,
  PARTIAL_USAGE_MEMBERS,
  VOLUME_MEMBERS,
  WAITING_CHAIN_MEMBERS,
} from "./members";
import { EARLIER_SWARMS } from "./sessions";
import { isoAgo } from "./time";

export {
  MANY_ATTENTION_ITEMS,
  NORMAL_ASSIGNMENTS,
  NORMAL_GROUPS,
  QUESTION_CUTOVER_ITEM,
  VOLUME_ASSIGNMENTS,
  VOLUME_GROUPS,
} from "./assignments";

export const NORMAL_SWARM: SwarmSnapshot = {
  id: "sw_7k2m9",
  title: "Billing table migration",
  objective: "Move invoices and payments to the new ledger tables with no downtime.",
  hasPlan: true,
  state: "open",
  startedAt: isoAgo(48),
  lastActivityAt: isoAgo(0, 25),
  elapsedLabel: "48m",
  lead: LEAD_MEMBER,
  members: NORMAL_MEMBERS,
  groups: NORMAL_GROUPS,
  assignments: NORMAL_ASSIGNMENTS,
  attention: [QUESTION_CUTOVER_ITEM],
  pulseEvents: NORMAL_PULSE_EVENTS,
  limits: { liveMembers: 12, spendTokens: 1_000_000, helpersEnabled: true },
  usage: { totalTokens: 571_700, complete: true, missingMembers: [] },
  wakes: { outstanding: 0, held: 0, refused: 0, lost: 0 },
  earlierSwarms: EARLIER_SWARMS,
  unreadMessages: 3,
  totalMessages: 42,
};

export const CALM_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  members: CALM_MEMBERS,
  assignments: NORMAL_ASSIGNMENTS.map(a =>
    a.id === "asgn-6"
      ? { ...a, state: "open", statusLine: "Applying rolling cutover window to staging config" }
      : a
  ),
  attention: [],
  pulseEvents: NORMAL_PULSE_EVENTS.filter(ev => ev.kind !== "needs"),
};

const FINISHED_ASSIGNMENT_RESULTS: Readonly<Record<string, string>> = {
  "asgn-2": "Validated foreign keys and composite index on staging",
  "asgn-3": "Backfilled all 20 chunks (1.48M rows, 0 digest drift)",
  "asgn-4": "Dual-read endpoints verified under 20ms p95 budget",
  "asgn-6": "Cutover completed with outbox webhook flush",
  "asgn-7": "All Invoices and Payment history captures passed",
};

export const NEEDS_YOU_MANY_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "paused",
  pauseCause: "limit_reached",
  members: ALL_STATES_MEMBERS.map(member =>
    member.state === "working" || member.state === "starting"
      ? {
          ...member,
          state: "standing_by",
          rateLimited: undefined,
          statusLine: "Standing by after spend limit pause",
        }
      : member
  ),
  assignments: NORMAL_ASSIGNMENTS.map(a => {
    if (a.id === "asgn-3") {
      return {
        ...a,
        state: "needs_you",
        statusLine: "Waiting for approval to run scripts/backfill-verify.sh",
      };
    }
    if (a.id === "asgn-4") {
      return {
        ...a,
        state: "failed",
        waitingOn: undefined,
        statusLine: "No progress reported for 12m",
      };
    }
    if (a.id === "asgn-7") {
      return { ...a, state: "failed", statusLine: "Browser runner exited with code 137" };
    }
    return a;
  }),
  attention: MANY_ATTENTION_ITEMS,
  pulseEvents: MANY_ATTENTION_PULSE_EVENTS,
  limits: { liveMembers: 7, spendTokens: 1_000_000, helpersEnabled: true },
  usage: { totalTokens: 1_000_000, complete: true, missingMembers: [] },
  wakes: { outstanding: 1, held: 0, refused: 2, lost: 0, lastReason: "wake loop limit reached" },
};

export const ANSWER_SENDING_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  attention: [
    {
      ...QUESTION_CUTOVER_ITEM,
      status: "sending",
      answerText: "Queue webhooks in the outbox and flush after cutover",
    },
  ],
};

export const ANSWER_FAILED_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  attention: [
    {
      ...QUESTION_CUTOVER_ITEM,
      status: "failed",
      answerText: "Queue webhooks in the outbox and flush after cutover",
      errorCause: "Could not deliver answer to rollout: session is reconnecting. Retry when ready.",
    },
  ],
};

export const WAITING_CHAIN_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  members: WAITING_CHAIN_MEMBERS,
  assignments: NORMAL_ASSIGNMENTS.map(a =>
    a.id === "asgn-6"
      ? { ...a, state: "waiting", waitingOn: "api", statusLine: "Waiting on api pagination cursor" }
      : a.id === "asgn-7"
        ? { ...a, state: "waiting", waitingOn: "rollout", statusLine: "Waiting on rollout flag" }
        : a
  ),
  attention: [],
};

export const STARTING_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  startedAt: isoAgo(0, 35),
  lastActivityAt: isoAgo(0, 12),
  elapsedLabel: "35s",
  hasPlan: false,
  title: "Move invoices and payments to the new ledger tables with no…",
  members: [],
  groups: [],
  assignments: [],
  attention: [],
  pulseEvents: [
    {
      id: "pe-start-1",
      at: isoAgo(0, 35),
      kind: "note",
      title: "Swarm started by lead",
      memberName: "lead",
    },
  ],
  usage: { totalTokens: 12_400, complete: true, missingMembers: [] },
  earlierSwarms: [],
  unreadMessages: 0,
  totalMessages: 0,
};

export const FINISHED_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "finished",
  finishedAt: isoAgo(2),
  lastActivityAt: isoAgo(2),
  elapsedLabel: "46m",
  finalSummary:
    "Moved invoices and payments to ledger_entries with zero downtime. All 9 assignments landed on feat/billing-ledger and 7 members retired cleanly.",
  lead: { ...LEAD_MEMBER, state: "standing_by", statusLine: "Swarm finished" },
  members: FINISHED_MEMBERS,
  assignments: NORMAL_ASSIGNMENTS.map(a => ({
    ...a,
    state: "finished",
    waitingOn: undefined,
    statusLine: FINISHED_ASSIGNMENT_RESULTS[a.id] ?? a.statusLine,
  })),
  attention: [],
  usage: { totalTokens: 694_200, complete: true, missingMembers: [] },
  unreadMessages: 0,
};

export const PAUSED_OPERATOR_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "paused",
  pauseCause: "operator",
  wakes: { outstanding: 0, held: 2, refused: 0, lost: 0 },
};

export const PAUSED_LEAD_STOPPED_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "paused",
  pauseCause: "lead_stopped",
  lead: { ...LEAD_MEMBER, state: "retired", statusLine: "Lead session stopped" },
  wakes: { outstanding: 0, held: 1, refused: 0, lost: 0 },
};

export const PAUSED_LIMIT_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "paused",
  pauseCause: "limit_reached",
  members: CALM_MEMBERS.map(m => ({
    ...m,
    state: "standing_by",
    statusLine: "Standing by while paused",
  })),
  assignments: NORMAL_ASSIGNMENTS.map(a =>
    a.id === "asgn-6" ? { ...a, state: "open", statusLine: "Paused at spend limit" } : a
  ),
  usage: { totalTokens: 1_000_000, complete: true, missingMembers: [] },
  attention: [MANY_ATTENTION_ITEMS[4]!],
};

export const STALLED_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  state: "stalled",
  members: NORMAL_MEMBERS.map(m => ({ ...m, state: "standing_by", statusLine: "Standing by" })),
  assignments: NORMAL_ASSIGNMENTS.map(a =>
    a.id === "asgn-6" ? { ...a, state: "open", statusLine: "Standing by" } : a
  ),
  attention: [MANY_ATTENTION_ITEMS[3]!],
};

export const PARTIAL_USAGE_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  members: PARTIAL_USAGE_MEMBERS,
  usage: { totalTokens: 432_000, complete: false, missingMembers: ["api", "backfill"] },
};

export const VOLUME_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  elapsedLabel: "3h 14m",
  startedAt: isoAgo(194),
  lastActivityAt: isoAgo(0, 40),
  members: VOLUME_MEMBERS,
  groups: VOLUME_GROUPS,
  assignments: VOLUME_ASSIGNMENTS,
  attention: [VOLUME_RETRY_CAP_ITEM],
  usage: { totalTokens: 874_000, complete: true, missingMembers: [] },
  limits: { liveMembers: 12, spendTokens: 1_000_000, helpersEnabled: true },
  wakes: { outstanding: 0, held: 0, refused: 2, lost: 0, lastReason: "wake loop limit reached" },
  unreadMessages: 8,
  totalMessages: 298,
};
