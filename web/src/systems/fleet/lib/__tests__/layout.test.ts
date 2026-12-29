// Suite: the layout of the fleet map
// Invariant: a session that starts or ends moves no other session, two sessions never share a
// seat, a session that needs the owner or failed never folds into a group, and an always-on agent
// keeps its home.
// Owning layer: pure layout, without the stage and its drawings.
import { describe, expect, it } from "vitest";

import type { FleetSession, FleetSnapshot, PlacePlan, Seat, WorldPlan } from "../../contract";
import { planWorld } from "../../layout/world";
import { DEVBOX, MACBOOK, ready, session, STUDIO } from "../../mocks/build";
import { fleetScenario } from "../../mocks/scenarios";
import { plainStyle } from "../../mocks/plain-style";
import { homeThingsOf } from "../../offices/home-things";

const { metrics } = plainStyle;
const ASPECT = 1.6;
/** Rounding of the grid. */
const NEAR = 0.001;

const plan = (snapshot: FleetSnapshot, previous: WorldPlan | null = null) =>
  planWorld(snapshot, metrics, ASPECT, undefined, previous);

function groundPoint({ origin }: PlacePlan, { at }: Seat) {
  const { x, y } = metrics.project({ ...at, level: 0 });
  return { x: Math.round(origin.x + x), y: Math.round(origin.y + y) };
}

/** Where each session stands in the world. A folded session stands on the seat of its group. */
function standing(world: WorldPlan) {
  return new Map(
    world.places.flatMap(place =>
      place.seats.flatMap(seat =>
        seat.sessionIds.map(id => [id, groundPoint(place, seat)] as const)
      )
    )
  );
}

const without = (world: WorldPlan, sessionId: string) =>
  new Map([...standing(world)].filter(([id]) => id !== sessionId));

const withSessions = (snapshot: FleetSnapshot, sessions: readonly FleetSession[]) => ({
  ...snapshot,
  sessions,
});

/** A point of the world as cells of the floor of a place. */
function onFloor({ origin }: PlacePlan, point: { x: number; y: number }) {
  const alongU = metrics.project({ u: 1, v: 0, level: 0 });
  const alongV = metrics.project({ u: 0, v: 1, level: 0 });
  const [x, y] = [point.x - origin.x, point.y - origin.y];
  const scale = alongU.x * alongV.y - alongV.x * alongU.y;
  return {
    u: (x * alongV.y - y * alongV.x) / scale,
    v: (y * alongU.x - x * alongU.y) / scale,
  };
}

const day = fleetScenario("day");
const startSeed = (id: string) => ({ id, title: id, activity: "Reads the code", age: 1 });

describe("fleet layout", () => {
  it.each([
    [
      "a child of a family",
      session({ ...startSeed("new-child"), on: MACBOOK, parent: "ship-checkout" }),
    ],
    ["a session alone", session({ ...startSeed("new-solo"), on: STUDIO })],
    [
      "a child of another computer",
      session({ ...startSeed("new-far"), on: DEVBOX, parent: "maestro" }),
    ],
  ])("Should keep every session in its place when %s starts and ends", (_name, started) => {
    const before = plan(day);
    const during = plan(withSessions(day, [...day.sessions, started]), before);
    expect(standing(during).has(started.id)).toBe(true);
    expect(without(during, started.id)).toEqual(standing(before));

    expect(standing(plan(day, during))).toEqual(standing(before));
  });

  it.each(day.sessions.map(({ id }) => id))(
    "Should keep the others in their places when %s ends",
    endedId => {
      const before = plan(day);
      const left = day.sessions.filter(({ id }) => id !== endedId);
      const after = plan(withSessions(day, left), before);
      expect(standing(after)).toEqual(without(before, endedId));
    }
  );

  it.each(["done", "failed", "needs_you"] as const)(
    "Should keep every session in its place when one becomes %s",
    state => {
      const before = plan(day);
      const changed = day.sessions.map(item =>
        item.id === "write-tests" ? { ...item, state } : item
      );
      expect(standing(plan(withSessions(day, changed), before))).toEqual(standing(before));
    }
  );

  it("Should keep the home of an always-on agent when it gets another session", () => {
    const agent = (id: string) =>
      session({
        ...startSeed(id),
        title: "Maestro",
        on: MACBOOK,
        alwaysOn: { agentId: "agent:maestro" },
      });
    const others = day.sessions.filter(({ alwaysOn }) => !alwaysOn);
    const before = plan(ready(day.computers, [...others, agent("first-session")]));
    const after = plan(ready(day.computers, [...others, agent("next-session")]), before);

    const home = (world: WorldPlan) =>
      world.places.flatMap(({ seats }) => seats).find(seat => seat.home);
    expect(home(after)).toEqual({ ...home(before), sessionIds: ["next-session"] });
    expect(standing(after).get("next-session")).toEqual(standing(before).get("first-session"));
    // The desk and the personal object of the agent stay with it.
    const things = (world: WorldPlan) =>
      world.places.flatMap(place =>
        place.seats.filter(seat => seat.home).map(seat => homeThingsOf(place, seat.id))
      );
    expect(things(after)).toEqual(things(before));
  });

  it("Should give 420 sessions on 10 computers a seat without overlap", () => {
    const snapshot = fleetScenario("extreme");
    expect([snapshot.computers.length, snapshot.sessions.length]).toEqual([10, 420]);
    const world = plan(snapshot);

    for (const { computerId, seats } of world.places) {
      const own = snapshot.sessions.filter(item => item.computerId === computerId);
      expect(seats.flatMap(({ sessionIds }) => sessionIds).sort()).toEqual(
        own.map(({ id }) => id).sort()
      );
    }

    const { u: pitchU, v: pitchV } = metrics.seatPitch;
    const crowded = world.places.flatMap(({ seats }) =>
      seats.flatMap((seat, index) =>
        seats
          .slice(index + 1)
          .filter(
            ({ at }) =>
              Math.abs(at.u - seat.at.u) < pitchU - NEAR &&
              Math.abs(at.v - seat.at.v) < pitchV - NEAR
          )
          .map(other => [seat.id, other.id])
      )
    );
    expect(crowded).toEqual([]);

    const trespassing = world.places.flatMap(place =>
      place.seats.flatMap(seat =>
        world.places.flatMap(other => {
          if (other === place) return [];
          const { u, v } = onFloor(other, groundPoint(place, seat));
          const isInside = u > 0 && u < other.width && v > 0 && v < other.depth;
          return isInside ? [[seat.id, other.computerId]] : [];
        })
      )
    );
    expect(trespassing).toEqual([]);
  });

  it.each(["extreme", "big-family", "many-need-you"] as const)(
    "Should give each session that needs you or failed its own seat in %s",
    scenario => {
      const snapshot = fleetScenario(scenario);
      const alone = new Set(
        plan(snapshot).places.flatMap(({ seats }) =>
          seats.flatMap(({ kind, sessionIds }) => (kind === "group" ? [] : sessionIds))
        )
      );
      const urgent = snapshot.sessions.filter(
        ({ state }) => state === "needs_you" || state === "failed"
      );
      expect(urgent.length).toBeGreaterThan(0);
      expect(urgent.filter(({ id }) => !alone.has(id))).toEqual([]);
    }
  );

  it("Should take a session out of its group when it needs you", () => {
    const done = (id: string) =>
      session({ ...startSeed(id), on: MACBOOK, parent: "lead", state: "done" });
    const children = ["one", "two", "three"].map(done);
    const lead = session({ ...startSeed("lead"), on: MACBOOK });
    const before = plan(ready([MACBOOK], [lead, ...children]));
    const seatFor = (world: WorldPlan, id: string) =>
      world.places[0]?.seats.find(({ sessionIds }) => sessionIds.includes(id));
    expect(seatFor(before, "two")?.kind).toBe("group");

    const asking = children.map(item =>
      item.id === "two" ? { ...item, state: "needs_you" as const } : item
    );
    const after = plan(ready([MACBOOK], [lead, ...asking]), before);
    expect(seatFor(after, "two")).toMatchObject({ kind: "child", sessionIds: ["two"] });
    expect(seatFor(after, "one")?.kind).toBe("group");
  });
});
