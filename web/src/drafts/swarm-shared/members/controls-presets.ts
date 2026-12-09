/**
 * Consistent SwarmSnapshot presets for `swarm-06-controls` (S6 header states & S12 dialogs).
 * Derived from `swarm-shared/fixtures/*` with strict count and state agreement across
 * rail summary, rail footer, head toggle, window tab, header legend, tab badges, and body.
 * Assignments and members preserve their own last step instead of repeating pause causes.
 */
import { LEAD_MEMBER, NORMAL_MEMBERS } from "../fixtures/members";
import {
  CALM_SWARM,
  MANY_ATTENTION_ITEMS,
  NORMAL_ASSIGNMENTS,
  NORMAL_SWARM,
  PAUSED_LEAD_STOPPED_SWARM,
  PAUSED_LIMIT_SWARM,
  PAUSED_OPERATOR_SWARM,
  STALLED_SWARM,
  STARTING_SWARM,
} from "../fixtures/swarm";
import type { EarlierSwarmRef, SwarmAssignment, SwarmMember, SwarmSnapshot } from "../model";

function pauseAssignments(
  assignments: readonly SwarmAssignment[],
  keepNeedsYou: boolean
): SwarmAssignment[] {
  return assignments.map(item => {
    if (item.state === "finished") return item;
    if (item.state === "needs_you" && keepNeedsYou) return item;
    if (item.state === "waiting") return item;
    if (item.state === "needs_you") {
      return {
        ...item,
        state: "waiting",
        statusLine: "Applying rolling cutover window to staging config",
      };
    }
    return { ...item, state: "waiting" };
  });
}

function pauseMembers(
  members: readonly SwarmMember[],
  keepNeedsYou: boolean
): SwarmMember[] {
  return members.map(member => {
    if (member.retired) return member;
    if (keepNeedsYou && (member.state === "needs_answer" || member.state === "needs_approval")) {
      return member;
    }
    if (member.state === "waiting_on") return member;
    return { ...member, state: "standing_by" };
  });
}

/** Paused by operator: pause cause once in header; assignments keep their own last step. */
export const PAUSED_OPERATOR_CONTROLS_SWARM: SwarmSnapshot = {
  ...PAUSED_OPERATOR_SWARM,
  lead: { ...LEAD_MEMBER, state: "standing_by" },
  members: pauseMembers(NORMAL_MEMBERS, true),
  assignments: pauseAssignments(NORMAL_ASSIGNMENTS, true),
};

/**
 * Paused at spend limit: carries 1 open `limit_reached` attention item (rendered via the flat
 * Raise-limit action row in `ControlsScreen`), so head toggle, window tab, and dock all show 1.
 */
export const PAUSED_LIMIT_CONTROLS_SWARM: SwarmSnapshot = {
  ...PAUSED_LIMIT_SWARM,
  lead: { ...LEAD_MEMBER, state: "standing_by" },
  members: pauseMembers(NORMAL_MEMBERS, false),
  assignments: pauseAssignments(NORMAL_ASSIGNMENTS, false),
  attention: [MANY_ATTENTION_ITEMS[4]!],
  pulseEvents: NORMAL_SWARM.pulseEvents.filter(ev => ev.kind !== "needs"),
  unreadMessages: 0,
};

/** Paused because lead stopped: pause cause once in header; assignments keep their own last step. */
export const PAUSED_LEAD_STOPPED_CONTROLS_SWARM: SwarmSnapshot = {
  ...PAUSED_LEAD_STOPPED_SWARM,
  members: pauseMembers(NORMAL_MEMBERS, true),
  assignments: pauseAssignments(NORMAL_ASSIGNMENTS, true),
};

/**
 * Stalled: carries 1 open `stall` attention item (rendered via the flat Stalled action row
 * in `ControlsScreen`), 0 working members, 0 working assignments, so head toggle, window tab,
 * dock, and parent rail row all mark 1 item needing attention.
 */
export const STALLED_CONTROLS_SWARM: SwarmSnapshot = {
  ...STALLED_SWARM,
  lead: { ...LEAD_MEMBER, state: "standing_by" },
  members: pauseMembers(NORMAL_MEMBERS, false),
  assignments: pauseAssignments(NORMAL_ASSIGNMENTS, false),
  attention: [MANY_ATTENTION_ITEMS[3]!],
  pulseEvents: NORMAL_SWARM.pulseEvents.filter(ev => ev.kind !== "needs"),
  unreadMessages: 0,
};

/**
 * No plan yet: title derived from the objective without awkward mid-word slicing,
 * while displaying the full objective line in the header and empty assignments below.
 */
export const NO_PLAN_CONTROLS_SWARM: SwarmSnapshot = {
  ...STARTING_SWARM,
  hasPlan: true,
  title: "Move invoices and payments",
};

/** Usage near limit (86% -> amber dot from 80%, calm queue, 4 working agree everywhere). */
export const NEAR_LIMIT_SWARM: SwarmSnapshot = {
  ...CALM_SWARM,
  usage: { totalTokens: 860_000, complete: true, missingMembers: [] },
  limits: { liveMembers: 12, spendTokens: 1_000_000, helpersEnabled: true },
};

/** Long title & objective that truncate with full text on hover and focus. */
export const LONG_TITLE_SWARM: SwarmSnapshot = {
  ...NORMAL_SWARM,
  earlierSwarms: [],
  title:
    "Billing table migration and multi-region dual-write ledger reconciliation across invoice archives",
  objective:
    "Move every historical invoice, credit note, and payment settlement row to the partitioned ledger_entries tables with zero checkout downtime, verified checksums, and full rollback coverage.",
};

/** Read-only finished snapshot opened when picking an earlier swarm from the title selector. */
export function buildEarlierSwarmSnapshot(earlier: EarlierSwarmRef): SwarmSnapshot {
  const retiredCopies: SwarmMember[] = NORMAL_MEMBERS.slice(0, 4).map((member, index) => ({
    ...member,
    id: `${earlier.id}-${member.id}`,
    state: "retired",
    retired: true,
    retiredAt: earlier.finishedAt,
    retiredReason: "Assignment landed on lead branch",
    statusLine: "Retired after landing changes",
    elapsedLabel: `${18 + index * 7}m`,
  }));

  return {
    ...NORMAL_SWARM,
    id: earlier.id,
    title: earlier.title,
    objective: `Completed run for ${earlier.title.toLowerCase()} with all ${earlier.assignmentsTotal} assignments landed.`,
    hasPlan: true,
    state: "finished",
    finishedAt: earlier.finishedAt,
    lastActivityAt: earlier.finishedAt,
    elapsedLabel: "54m",
    finalSummary: `Finished ${earlier.title} with ${earlier.assignmentsFinished} of ${earlier.assignmentsTotal} assignments landed cleanly and all members retired.`,
    lead: {
      ...LEAD_MEMBER,
      state: "standing_by",
      assignmentTitle: earlier.title,
      statusLine: "Swarm finished",
    },
    members: retiredCopies,
    assignments: NORMAL_SWARM.assignments.slice(0, earlier.assignmentsTotal).map(asgn => ({
      ...asgn,
      state: "finished",
    })),
    attention: [],
    pulseEvents: [],
    usage: { totalTokens: 482_000, complete: true, missingMembers: [] },
    wakes: { outstanding: 0, held: 0, refused: 0, lost: 0 },
    unreadMessages: 0,
  };
}
