/**
 * The seats of a map where one place on the floor is one piece of work, not one session.
 *
 * `teams`: a leader has one seat and the sessions below it are one crowd beside it. A session that
 * needs the owner never stands in the crowd, and the first ones that failed leave it too. The
 * sessions of a leader that is not on this computer are one crowd as well. Finished work and agents
 * at rest are one group each.
 * `room`: the inside of one team, where every session has a seat and a child that leads is a team.
 * `list`: every root has its own place, for the rooms behind the two groups.
 */
import type { FleetSession, FleetSessionState, FleetSnapshot } from "../contract";
import { crewsOn, isLiveSession } from "../lib/rooms";
import { crewGroupId, doneGroupId, ownerIdOf, restGroupId, seatId, teamGroupId } from "./ids";
import {
  groupNeed,
  homeLevelOf,
  membersOf,
  needsOf,
  poolId,
  UNDER_PARENT,
  type Member,
  type Roster,
  type RosterRules,
  type SeatNeed,
} from "./roster";

/** More sessions that failed stay in the crowd, and the counts beside the leader tell them. */
const MOST_BESIDE = 3;
/** One session at rest or finished keeps its own seat. */
const SMALLEST_GROUP = 2;

/** Who stands in front of a crowd, the most active first. */
const CROWD_ORDER: Readonly<Record<FleetSessionState, number>> = {
  needs_you: 0,
  working: 1,
  waiting: 2,
  failed: 3,
  idle: 4,
  done: 5,
  asleep: 6,
};

const isLive = ({ session, children }: Member): boolean =>
  isLiveSession(session) || children.some(isLive);

const everyoneBelow = ({ children }: Member): readonly Member[] =>
  children.flatMap(child => [child, ...everyoneBelow(child)]);

const inCrowdOrder = (members: readonly Member[]): readonly FleetSession[] =>
  members.map(({ session }) => session).sort((a, b) => CROWD_ORDER[a.state] - CROWD_ORDER[b.state]);

function crowdNeed(id: string, members: readonly Member[], ownerId: string, parent: string | null) {
  const need = groupNeed(id, [], ownerId, parent);
  return { ...need, sessionIds: inCrowdOrder(members).map(session => session.id) };
}

function aloneNeed(member: Member, ownerId: string, parentSeatId: string | null): SeatNeed {
  return {
    id: seatId(ownerIdOf(member.session)),
    kind: "child",
    sessionIds: [member.session.id],
    parentSeatId,
    level: 0,
    twoLines: member.twoLines,
    home: false,
    ownerId,
    children: [],
  };
}

/** The sessions that leave the crowd: all that ask, and the first ones that failed. */
function besideIn(members: readonly Member[]): ReadonlySet<Member> {
  const asks = members.filter(({ session }) => session.state === "needs_you");
  const failed = members.filter(({ session }) => session.state === "failed");
  return new Set([...asks, ...failed.slice(0, Math.max(0, MOST_BESIDE - asks.length))]);
}

/** Sessions that one leader started from elsewhere. One crowd, without a seat for the leader. */
function crewNeeds(leaderId: string, crew: readonly Member[], pool: string): readonly SeatNeed[] {
  const beside = besideIn(crew);
  const crowd = crew.filter(item => !beside.has(item));
  const folds = crowd.length >= SMALLEST_GROUP;
  const alone = crew.filter(item => !folds || beside.has(item));
  const id = crewGroupId(leaderId, crew[0]!.session.computerId);
  return [
    ...(folds ? [{ ...crowdNeed(id, crowd, pool, null), twoLines: true }] : []),
    ...alone.map(item => aloneNeed(item, pool, null)),
  ];
}

interface Standing {
  parentSeatId: string | null;
  level: number;
  home?: boolean;
}

/** The leader, the few sessions that need a look, and everyone else as one crowd. */
function teamNeed(member: Member, { parentSeatId, level, home = false }: Standing): SeatNeed {
  const ownerId = ownerIdOf(member.session);
  const id = seatId(ownerId);
  const below = everyoneBelow(member);
  const beside = besideIn(below);
  const crowd = below.filter(item => !beside.has(item));
  return {
    id,
    kind: "leader",
    sessionIds: [member.session.id],
    parentSeatId,
    level,
    twoLines: below.length > 0,
    team: below.length > 0,
    home,
    ownerId,
    children: [
      ...(crowd.length > 0 ? [crowdNeed(teamGroupId(ownerId), crowd, ownerId, id)] : []),
      ...[...beside].map(item => aloneNeed(item, ownerId, id)),
    ],
  };
}

const rootNeed = (member: Member, owner: string): SeatNeed =>
  member.children.length > 0
    ? teamNeed(member, { parentSeatId: null, level: 1 })
    : aloneNeed(member, owner, null);

function split(members: readonly Member[], pool: string) {
  const needs = members.map(member => rootNeed(member, pool));
  return {
    families: needs.filter(need => need.kind === "leader"),
    pool: needs.filter(need => need.kind !== "leader"),
  };
}

/** Inside a team: each child has its seat, and a child that leads live work is a team again. */
function roomNeed(member: Member, rules: RosterRules): SeatNeed {
  const { session } = member;
  const home = session.alwaysOn !== undefined;
  const level = home ? homeLevelOf(rules) : 1;
  const ownerId = ownerIdOf(session);
  const id = seatId(ownerId);
  const isTeam = (child: Member) => child.children.length > 0 && !child.settled;
  const teams = member.children.filter(isTeam);
  const others = member.children.filter(child => !isTeam(child));
  return {
    id,
    kind: "leader",
    sessionIds: [session.id],
    parentSeatId: null,
    level,
    twoLines: false,
    home,
    ownerId,
    children: [
      ...teams.map(child => teamNeed(child, { parentSeatId: id, level: level * UNDER_PARENT })),
      ...needsOf(others, ownerId, id, 0, rules),
    ],
  };
}

function teamsOf(
  everyone: readonly Member[],
  rules: RosterRules,
  pool: string,
  crews: ReadonlyMap<string, readonly FleetSession[]>
): Roster {
  const agents = everyone.filter(({ session }) => session.alwaysOn);
  const resting = agents.filter(agent => !isLive(agent));
  const restFolds = resting.length >= SMALLEST_GROUP;
  const atHome = restFolds ? agents.filter(isLive) : agents;
  const inCrew = new Set([...crews.values()].flat());
  const work = everyone.filter(({ session }) => !session.alwaysOn && !inCrew.has(session));
  const quiet = work.filter(member => !isLive(member));
  const doneFolds = quiet.length >= SMALLEST_GROUP;
  const shown = split(doneFolds ? work.filter(isLive) : work, pool);
  const level = homeLevelOf(rules);
  return {
    homes: atHome.map(agent => teamNeed(agent, { parentSeatId: null, level, home: true })),
    families: shown.families,
    pool: [
      ...shown.pool,
      ...[...crews].flatMap(([leaderId, crew]) => {
        const members = new Set(crew);
        return crewNeeds(
          leaderId,
          everyone.filter(({ session }) => members.has(session)),
          pool
        );
      }),
      ...(doneFolds ? [groupNeed(doneGroupId(pool), quiet, pool, null)] : []),
      ...(restFolds ? [groupNeed(restGroupId(pool), resting, pool, null)] : []),
    ],
  };
}

function roomOf(everyone: readonly Member[], rules: RosterRules, pool: string): Roster {
  const needs = everyone.map(member =>
    member.children.length > 0 || member.session.alwaysOn
      ? roomNeed(member, rules)
      : aloneNeed(member, pool, null)
  );
  return {
    homes: needs.filter(need => need.home),
    families: needs.filter(need => !need.home && need.kind === "leader"),
    pool: needs.filter(need => need.kind !== "leader"),
  };
}

export function teamRosterOf(
  snapshot: FleetSnapshot,
  computerId: string,
  rules: RosterRules
): Roster {
  const everyone = membersOf(snapshot, computerId);
  const pool = poolId(computerId);
  if (rules.show === "teams") {
    return teamsOf(everyone, rules, pool, crewsOn(snapshot, computerId));
  }
  if (rules.show === "room") return roomOf(everyone, rules, pool);
  const level = homeLevelOf(rules);
  const agents = everyone.filter(({ session }) => session.alwaysOn);
  return {
    homes: agents.map(agent => teamNeed(agent, { parentSeatId: null, level, home: true })),
    ...split(
      everyone.filter(({ session }) => !session.alwaysOn),
      pool
    ),
  };
}
