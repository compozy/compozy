/** Which seat the keys go to. Arrows stay in one family; Tab goes to the next family. */
import type { Scene, SceneSeat } from "./scene";

export type Direction = "up" | "down" | "left" | "right";

const DIRECTION_OF: Readonly<Record<string, Direction>> = {
  ArrowUp: "up",
  ArrowDown: "down",
  ArrowLeft: "left",
  ArrowRight: "right",
};

/** A step to the side counts this much more than a step ahead. */
const SIDE_COST = 2.2;

export function directionOf(key: string): Direction | null {
  return DIRECTION_OF[key] ?? null;
}

/** The families of the map in reading order, each with its first seat first. */
export function familyStops(scene: Scene): readonly (readonly SceneSeat[])[] {
  return scene.places.flatMap(place =>
    place.plan.families.flatMap(family => {
      const seats = family.seatIds.flatMap(id => scene.byId.get(id) ?? []);
      const lead = seats.find(seat => seat.id === family.leaderSeatId);
      return seats.length === 0
        ? []
        : [lead ? [lead, ...seats.filter(seat => seat !== lead)] : seats];
    })
  );
}

export function neighborOf(scene: Scene, from: SceneSeat, direction: Direction): SceneSeat | null {
  const family = familyStops(scene).find(stop => stop.includes(from)) ?? [];
  const horizontal = direction === "left" || direction === "right";
  const sign = direction === "right" || direction === "down" ? 1 : -1;
  let best: SceneSeat | null = null;
  let bestCost = Infinity;
  for (const seat of family) {
    if (seat === from) continue;
    const dx = seat.ground.x - from.ground.x;
    const dy = seat.ground.y - from.ground.y;
    const ahead = (horizontal ? dx : dy) * sign;
    if (ahead <= 1) continue;
    const cost = ahead + Math.abs(horizontal ? dy : dx) * SIDE_COST;
    if (cost < bestCost) {
      best = seat;
      bestCost = cost;
    }
  }
  return best;
}

export function familyAfter(scene: Scene, from: SceneSeat, step: 1 | -1): SceneSeat | null {
  const stops = familyStops(scene);
  const index = stops.findIndex(stop => stop.includes(from));
  return stops[index + step]?.[0] ?? null;
}
