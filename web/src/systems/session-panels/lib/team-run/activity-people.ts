/** The participants of the charts: one lane for the lead and for each member, with members that left. */
import type { RunChartColor } from "@compozy/ui";

import { groupChartColor, groupColor, LEAD_GROUP_ID } from "./identity";
import type { TeamLane, TeamMember, TeamRun, WorkState } from "./types";

/** The operator as the author or the reader of a message. No member can have this name. */
export const OPERATOR = "operator";

export function isOperator(name: string): boolean {
  return name === OPERATOR;
}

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
  /** The words of the program for an unknown state. */
  stateText?: string;
  waitingFor?: string;
  headline?: string;
  sessionId?: string;
  left: boolean;
  canOpen: boolean;
}

function personOf(
  run: TeamRun,
  id: string,
  member: TeamMember | undefined,
  lane: TeamLane | undefined
): ActivityPerson {
  const lead = member ? member.role === "lead" : id === LEAD_GROUP_ID;
  const groupId = lead ? LEAD_GROUP_ID : (member?.groupId ?? lane?.groupId);
  return {
    id,
    name: lane?.title ?? id,
    lead,
    groupId,
    color: groupColor(run, groupId),
    chartColor: groupChartColor(run, groupId),
    provider: member?.provider,
    model: member?.model,
    task: member?.task,
    state: member?.state,
    stateText: member?.stateText,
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
  const memberByName = new Map(run.members.map(member => [member.name, member]));
  const ids = new Set([...memberByName.keys(), ...laneOf.keys()]);
  const order = new Map(run.groups.map((group, index) => [group.id, index]));
  const rank = (person: ActivityPerson) =>
    person.lead ? -1 : (order.get(person.groupId ?? "") ?? run.groups.length);
  return [...ids]
    .map(id => personOf(run, id, memberByName.get(id), laneOf.get(id)))
    .sort((a, b) => rank(a) - rank(b));
}

export function personById(
  people: readonly ActivityPerson[],
  id: string
): ActivityPerson | undefined {
  return people.find(person => person.id === id);
}
