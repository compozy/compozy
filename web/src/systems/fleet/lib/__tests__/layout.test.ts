// Suite: the layout of the fleet map
// Invariant: one leader and everyone below it take one place, also without the leader. A session that starts or ends moves no
// other place, two places never overlap, a session that needs the owner never folds into a group,
// quiet work folds into one group for each computer, and an always-on agent keeps its home. The
// room of a team shows each of its sessions.
// Owning layer: pure layout, without the stage and its drawings.
import { describe, expect, it } from "vitest";

import type { FleetSession, FleetSnapshot, PlacePlan, Seat, WorldPlan } from "../../contract";
import { planWorld } from "../../layout/world";
import { DEVBOX, MACBOOK, ready, session, STUDIO } from "../../mocks/build";
import { fleetScenario } from "../../mocks/scenarios";
import { plainStyle } from "../../mocks/plain-style";
import { homeThingsOf } from "../../offices/home-things";
import { leadsTeam, roomsAbove, roomSnapshot, sessionsIn, type MapRoom } from "../rooms";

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

const seatsOf = (world: WorldPlan) => world.places.flatMap(({ seats }) => seats);

/** The sessions of each group. */
const groupsOf = (world: WorldPlan) =>
  seatsOf(world).flatMap(({ kind, sessionIds }) =>
    kind === "group" ? [[...sessionIds].sort()] : []
  );

/** The sessions that have a seat of their own. */
const aloneIn = (world: WorldPlan) =>
  seatsOf(world)
    .flatMap(({ kind, sessionIds }) => (kind === "group" ? [] : sessionIds))
    .sort();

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

  it("Should keep the others in their places when a crowd of teams loses its leader", () => {
    const seed = (id: string, parent?: string) =>
      session({ ...startSeed(id), on: MACBOOK, parent });
    const teams = ["a", "b", "c", "d", "e"].flatMap(id => [
      seed(id, "lead"),
      seed(`${id}-below`, id),
    ]);
    const others = [seed("alone"), seed("other"), seed("other-child", "other")];
    const before = plan(ready([MACBOOK], [seed("lead"), ...teams, ...others]));
    const after = plan(ready([MACBOOK], [...teams, ...others]), before);
    const placesOf = (world: WorldPlan) => others.map(({ id }) => standing(world).get(id));
    expect(placesOf(after)).toEqual(placesOf(before));
    expect(aloneIn(after)).toEqual(["a", "alone", "b", "c", "d", "e", "other"]);
  });

  it.each(["done", "failed", "needs_you"] as const)(
    "Should keep the others in their places when one becomes %s",
    state => {
      const before = plan(day);
      const changed = day.sessions.map(item =>
        item.id === "write-tests" ? { ...item, state } : item
      );
      const after = plan(withSessions(day, changed), before);
      expect(without(after, "write-tests")).toEqual(without(before, "write-tests"));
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

    const home = (world: WorldPlan) => seatsOf(world).find(seat => seat.home);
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
    "Should give each session that needs you its own seat in %s",
    scenario => {
      const snapshot = fleetScenario(scenario);
      const alone = new Set(aloneIn(plan(snapshot)));
      const asking = snapshot.sessions.filter(({ state }) => state === "needs_you");
      expect(asking.length).toBeGreaterThan(0);
      expect(asking.filter(({ id }) => !alone.has(id))).toEqual([]);
    }
  );

  it.each([
    { asks: 0, failed: 5, alone: ["broke-0", "broke-1", "broke-2"] },
    { asks: 1, failed: 5, alone: ["asks-0", "broke-0", "broke-1"] },
    { asks: 4, failed: 2, alone: ["asks-0", "asks-1", "asks-2", "asks-3"] },
  ])(
    "Should put $asks that ask and few of $failed that failed beside the leader",
    ({ asks, failed, alone }) => {
      const below = (name: string, state: FleetSession["state"], count: number) =>
        Array.from({ length: count }, (_, index) =>
          session({ ...startSeed(`${name}-${index}`), on: MACBOOK, parent: "lead", state })
        );
      const team = [...below("asks", "needs_you", asks), ...below("broke", "failed", failed)];
      const lead = session({ ...startSeed("lead"), on: MACBOOK });
      const world = plan(ready([MACBOOK], [lead, ...team]));
      expect(aloneIn(world)).toEqual([...alone, "lead"]);
      expect(groupsOf(world)).toEqual([team.map(({ id }) => id).filter(id => !alone.includes(id))]);
    }
  );

  it("Should fold quiet work and agents at rest, and keep the place of recent work", () => {
    const finished = (id: string) => session({ ...startSeed(id), on: MACBOOK, state: "done" });
    const agent = (title: string) =>
      session({
        ...startSeed(title),
        title,
        on: MACBOOK,
        state: "idle",
        alwaysOn: { nextCheck: "15:00" },
      });
    const quiet = [
      finished("old-solo"),
      finished("old-lead"),
      session({ ...startSeed("old-child"), on: MACBOOK, parent: "old-lead", state: "idle" }),
    ];
    const open = [
      session({ ...startSeed("busy"), on: MACBOOK }),
      { ...finished("recent"), recent: true },
      // A finished leader keeps its place while a session below it works.
      finished("live-lead"),
      session({ ...startSeed("live-child"), on: MACBOOK, parent: "live-lead" }),
    ];
    const agents = [agent("Merge gate"), agent("Release watch")];
    const world = plan(ready([MACBOOK], [...quiet, ...open, ...agents]));
    expect(aloneIn(world)).toEqual(["busy", "live-lead", "recent"]);
    expect(groupsOf(world)).toEqual([
      ["live-child"],
      ["old-child", "old-lead", "old-solo"],
      ["Merge gate", "Release watch"],
    ]);
  });

  it("Should show each session of a team in its room, on every computer", () => {
    const words = { finished: "Finished work", resting: "Agents at rest", leaderless: "Team" };
    const seed = (id: string, parent?: string) =>
      session({ ...startSeed(id), on: MACBOOK, parent });
    const snapshot = ready(
      [MACBOOK, STUDIO],
      [
        seed("lead"),
        seed("child", "lead"),
        seed("part", "lead"),
        seed("part-one", "part"),
        seed("part-two", "part"),
        session({ ...startSeed("far"), on: STUDIO, parent: "lead" }),
        seed("other"),
        seed("other-child", "other"),
      ]
    );
    const planRoom = (room: MapRoom) =>
      planWorld(roomSnapshot(snapshot, room, words), { ...metrics, show: "room" }, ASPECT);
    const lead: MapRoom = { kind: "team", sessionId: "lead" };
    const part: MapRoom = { kind: "team", sessionId: "part" };

    expect(aloneIn(planRoom(lead))).toEqual(["child", "far", "lead", "part"]);
    expect(groupsOf(planRoom(lead))).toEqual([["part-one", "part-two"]]);
    expect(aloneIn(planRoom(part))).toEqual(["part", "part-one", "part-two"]);
    expect(groupsOf(planRoom(part))).toEqual([]);

    // A press opens a team only where the team stands as one place.
    const opens = (room: MapRoom | null) =>
      snapshot.sessions.filter(({ id }) => leadsTeam(snapshot, room, id)).map(({ id }) => id);
    expect(opens(null)).toEqual(["lead", "other"]);
    expect(opens(lead)).toEqual(["part"]);
    expect(opens(part)).toEqual([]);
    expect(roomsAbove(snapshot, part)).toEqual([lead]);
  });

  it("Should start a new team where the leader is on another computer", () => {
    const seed = (id: string, on: typeof MACBOOK, parent?: string) =>
      session({ ...startSeed(id), on, parent });
    const team = ready(
      [MACBOOK, STUDIO],
      [
        seed("lead", MACBOOK),
        seed("far", STUDIO, "lead"),
        seed("far-part", STUDIO, "far"),
        seed("far-below", STUDIO, "far-part"),
      ]
    );
    // The room draws `far` open and `far-part` closed, so a press on `far-part` opens its room.
    const room: MapRoom = { kind: "team", sessionId: "lead" };
    expect(leadsTeam(team, room, "far-part")).toBe(true);
    expect(leadsTeam(team, room, "far-below")).toBe(false);

    // `back` is on the computer of `lead` again, but no leader is above it there.
    const finished = (backState: FleetSession["state"]) => {
      const sessions = [
        { ...seed("lead", MACBOOK), state: "done" as const },
        { ...seed("away", STUDIO, "lead"), state: "done" as const },
        { ...seed("back", MACBOOK, "away"), state: backState },
      ];
      const snapshot = ready([MACBOOK, STUDIO], sessions);
      const quiet: MapRoom = { kind: "finished", computerId: MACBOOK.id };
      return sessionsIn(snapshot, quiet)
        .map(({ id }) => id)
        .sort();
    };
    expect(finished("done")).toEqual(["back", "lead"]);
    expect(finished("working")).toEqual(["lead"]);
  });

  it.each(["on another computer", "that the map does not have"])(
    "Should give one place to the sessions of a leader %s",
    where => {
      const far = (id: string, state: FleetSession["state"] = "working", parent = "lead") =>
        session({ ...startSeed(id), on: STUDIO, parent, state });
      const lead = session({ ...startSeed("lead"), on: MACBOOK });
      const crew = [far("one"), far("two"), far("ended", "done"), far("asks", "needs_you")];
      // A session of the crew that leads others is a team. A single session keeps its seat.
      const others = [far("part"), far("below", "working", "part"), far("single", "working", "x")];
      const snapshot = ready(
        [MACBOOK, STUDIO],
        [...(where === "on another computer" ? [lead] : []), ...crew, ...others]
      );
      const world = plan(snapshot);
      expect(groupsOf(world)).toEqual([["below"], ["ended", "one", "two"]]);
      expect(aloneIn(world).filter(id => id !== "lead")).toEqual(["asks", "part", "single"]);

      const inside = sessionsIn(snapshot, { kind: "team", sessionId: "lead" });
      expect(inside.map(({ id }) => id).filter(id => id !== "lead")).toEqual([
        "asks",
        "ended",
        "one",
        "part",
        "two",
        "below",
      ]);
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
