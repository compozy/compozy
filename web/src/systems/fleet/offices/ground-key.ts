/**
 * Tells if two plans of one computer draw the same office. Each change of a session makes a new
 * plan, but the office changes only with its size, its seats and its teams.
 */
import type { FamilyPlan, PlacePlan, Seat } from "../contract";

function isSameSeat(a: Seat, b: Seat): boolean {
  return (
    a.id === b.id &&
    a.kind === b.kind &&
    a.home === b.home &&
    a.parentSeatId === b.parentSeatId &&
    a.at.u === b.at.u &&
    a.at.v === b.at.v &&
    a.at.level === b.at.level
  );
}

function isSameFamily(a: FamilyPlan, b: FamilyPlan): boolean {
  return (
    a.id === b.id &&
    a.leaderSeatId === b.leaderSeatId &&
    a.seatIds.length === b.seatIds.length &&
    a.area.u === b.area.u &&
    a.area.v === b.area.v &&
    a.area.width === b.area.width &&
    a.area.depth === b.area.depth
  );
}

export function isSameGround(a: PlacePlan, b: PlacePlan): boolean {
  if (a === b) return true;
  return (
    a.computerId === b.computerId &&
    a.width === b.width &&
    a.depth === b.depth &&
    a.seats.length === b.seats.length &&
    a.families.length === b.families.length &&
    a.seats.every((seat, index) => isSameSeat(seat, b.seats[index]!)) &&
    a.families.every((family, index) => isSameFamily(family, b.families[index]!))
  );
}
