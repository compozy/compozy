/** Builds the scene from a plan: the seats, the places and the ways of the lines between them. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";

import {
  AGENT_LEADER_SIZE,
  AGENT_SIZE,
  CHILD_SIZE,
  GROUP_SIZE,
  LEADER_SIZE,
} from "../characters/poses";
import { shapeOf } from "../characters/figure-shape";
import type { FleetSnapshot, PlacePlan, Seat, WorldPlan } from "../contract";
import {
  computerById,
  needsYou,
  originOf,
  rootOf,
  sessionById,
  tally,
  wearsCrown,
} from "../lib/selectors";
import { placeLinks, seatPoint } from "../layout/links";
import { groupKindOf } from "../layout/ids";
import { restMark } from "../layout/rest";
import type { Point } from "../layout/curve";
import { checkWords } from "./always-on";
import type { Rect } from "./camera";
import { groupCount, groupName, teamLeaderOf } from "./describe";
import { teamOf } from "../lib/rooms";
import { mergeRoutes } from "./link-routes";
import { routeLinks } from "./route-links";
import type { Scene, SceneSeat } from "./scene";
import { artRiseOf, stageOptions, type StagedPlaceStyle } from "./stage-options";

const CROWD = 3;
/** The middle of a body, from its ground point. A line between places aims at it. */
const BODY: Point = { x: 0, y: -50 };

function sizeOf(seat: Seat, agent: boolean): number {
  if (seat.kind === "leader") return agent ? AGENT_LEADER_SIZE : LEADER_SIZE;
  if (agent && seat.kind === "child") return AGENT_SIZE;
  return seat.kind === "group" ? GROUP_SIZE : CHILD_SIZE;
}

function floorOf(plan: PlacePlan, { metrics }: StagedPlaceStyle): Rect {
  const corners = [
    metrics.project({ u: 0, v: 0, level: 0 }),
    metrics.project({ u: plan.width, v: 0, level: 0 }),
    metrics.project({ u: plan.width, v: plan.depth, level: 0 }),
    metrics.project({ u: 0, v: plan.depth, level: 0 }),
  ];
  const [xs, ys] = [corners.map(point => point.x), corners.map(point => point.y)];
  const [x, y] = [Math.min(...xs), Math.min(...ys)];
  return {
    x: plan.origin.x + x,
    y: plan.origin.y + y,
    width: Math.max(...xs) - x,
    height: Math.max(...ys) - y,
  };
}

export function buildScene(
  world: WorldPlan,
  snapshot: FleetSnapshot,
  style: StagedPlaceStyle,
  locale: Locale
): Scene {
  const options = stageOptions(style);
  const { nameDrop } = options;
  const seatOf = new Map<string, SceneSeat>();
  const byId = new Map<string, SceneSeat>();
  const places = world.places.map(plan => {
    const online = computerById(snapshot, plan.computerId)?.link === "online";
    const rest = restMark(plan, snapshot, style.metrics);
    const joined = new Set(rest?.seatIds);
    const led = new Set(
      plan.seats.flatMap(({ id, parentSeatId }) =>
        groupKindOf(id) === "team" && parentSeatId ? [parentSeatId] : []
      )
    );
    const seats = plan.seats.flatMap(seat => {
      const session = sessionById(snapshot, seat.sessionIds[0] ?? "");
      if (!session) return [];
      const ground = seatPoint(plan, seat, style.metrics);
      const role = seat.kind === "leader" ? "leader" : "child";
      const feet = { x: ground.x, y: ground.y - options.lift[role] };
      const agent = Boolean(session.alwaysOn && session.look && session.body);
      const crowd =
        seat.kind === "group"
          ? seat.sessionIds.slice(0, CROWD).flatMap(id => sessionById(snapshot, id) ?? [])
          : [];
      const isTeam = groupKindOf(seat.id) === "team";
      // A crew has no leader beside it, so it has the name and the counts itself.
      const isCrew = isTeam && seat.parentSeatId === null;
      const leader = isCrew ? teamLeaderOf(snapshot, seat, session) : null;
      const members = isCrew
        ? seat.sessionIds.flatMap(id => sessionById(snapshot, id) ?? [])
        : led.has(seat.id)
          ? teamOf(snapshot, session.id)
          : null;
      const item: SceneSeat = {
        id: seat.id,
        seat,
        computerId: plan.computerId,
        session,
        crowd,
        rootId: rootOf(snapshot, session.id)?.id ?? session.id,
        crown: seat.kind === "leader" && wearsCrown(snapshot, session),
        online,
        agent,
        shape: shapeOf(session, online),
        joined: joined.has(seat.id),
        name:
          seat.kind === "group"
            ? (leader?.title ?? groupName(seat, locale, groupCount(snapshot, seat)))
            : session.title,
        counts: members && tally(members),
        quiet: isTeam && !isCrew,
        note:
          seat.kind !== "group" && originOf(snapshot, session).kind === "unknown"
            ? m.fleet_stage_started_elsewhere({}, { locale })
            : null,
        check: seat.home && online ? checkWords(session, locale) : null,
        ground,
        feet,
        size: sizeOf(seat, agent),
        nameTop: ground.y + ((seat.home ? nameDrop.home : undefined) ?? nameDrop[role]),
        depth: seat.at.u + seat.at.v,
      };
      byId.set(seat.id, item);
      for (const id of seat.sessionIds) seatOf.set(id, item);
      return [item];
    });
    seats.sort((a, b) => a.depth - b.depth || a.ground.x - b.ground.x);
    return {
      plan,
      bounds: plan.bounds,
      floor: floorOf(plan, style),
      artRise: artRiseOf(style, plan),
      seats,
      rest,
    };
  });
  const { metrics } = style;
  const lines = placeLinks(world, snapshot, metrics, { from: BODY, to: BODY });
  const links = routeLinks({ snapshot, links: mergeRoutes(lines), places, byId, world, metrics });
  const asking = needsYou(snapshot).flatMap(({ id }) => seatOf.get(id) ?? []);
  const widest = Math.max(0, ...places.map(({ floor }) => floor.width));
  return { world, places, links, widest, seatOf, byId, asking };
}
