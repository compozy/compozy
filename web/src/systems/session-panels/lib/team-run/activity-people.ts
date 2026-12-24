/** The participants of the charts: one lane for the lead and for each member, with members that left. */
import { runChartGroupColor, type RunChartColor } from "@compozy/ui";

import { groupColor, LEAD_GROUP_ID, memberOf } from "./identity";
import type { TeamLane, TeamRun, WorkState } from "./types";

/** The names of the operator as the author or the reader of a message. */
export const OPERATOR_NAMES: readonly string[] = ["you", "operator"];

export interface ActivityPerson {
  /** The member name. */
  id: string;
  name: string;
  lead: boolean;
  groupId?: string;
  /** CSS color of the group. */
  color: string;
  /** The same color for the charts that take a color name. */
  chartColor: RunChartColor;
  provider?: string;
  model?: string;
  task?: string;
  /** Absent for a member that left. */
  state?: WorkState;
  waitingFor?: string;
  headline?: string;
  sessionId?: string;
  left: boolean;
  canOpen: boolean;
}

function chartColorOf(run: TeamRun, lead: boolean, groupId: string | undefined): RunChartColor {
  if (lead) return "brand";
  const index = run.groups.findIndex(group => group.id === groupId);
  return index < 0 ? "quiet" : runChartGroupColor(index);
}

function personOf(run: TeamRun, id: string, lane: TeamLane | undefined): ActivityPerson {
  const member = memberOf(run, id);
  const lead = member ? member.role === "lead" : id === LEAD_GROUP_ID;
  const groupId = lead ? LEAD_GROUP_ID : (member?.groupId ?? lane?.groupId);
  return {
    id,
    name: lane?.title ?? id,
    lead,
    groupId,
    color: groupColor(run, groupId),
    chartColor: chartColorOf(run, lead, groupId),
    provider: member?.provider,
    model: member?.model,
    task: member?.task,
    state: member?.state,
    waitingFor: member?.waitingFor,
    headline: member?.headline,
    sessionId: member?.sessionId ?? lane?.sessionId,
    left: member === undefined,
    canOpen: Boolean(member?.part),
  };
}

/** The lead first, then the groups in their order, then the members without a group. */
export function activityPeople(
  run: TeamRun,
  lanes: readonly TeamLane[]
): readonly ActivityPerson[] {
  const laneOf = new Map(lanes.map(lane => [lane.id, lane]));
  const ids = new Set([...run.members.map(member => member.name), ...laneOf.keys()]);
  const order = new Map(run.groups.map((group, index) => [group.id, index]));
  const rank = (person: ActivityPerson) =>
    person.lead ? -1 : (order.get(person.groupId ?? "") ?? run.groups.length);
  return [...ids].map(id => personOf(run, id, laneOf.get(id))).sort((a, b) => rank(a) - rank(b));
}

export function personById(
  people: readonly ActivityPerson[],
  id: string
): ActivityPerson | undefined {
  return people.find(person => person.id === id);
}
