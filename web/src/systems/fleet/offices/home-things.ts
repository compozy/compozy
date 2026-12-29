/** The desk and the personal object of each always-on agent of one office. */
import type { PlacePlan } from "../contract";
import { seatOwnerOf } from "../layout/ids";
import type { ArtName } from "./art";
import { hashOf } from "./iso";

const DESKS: readonly ArtName[] = ["home-mug", "home-plant", "home-papers", "home-book"];
const OBJECTS: readonly ArtName[] = [
  "own-cactus",
  "own-globe",
  "own-guitar",
  "own-telescope",
  "own-rocket",
  "own-books",
  "own-radio",
  "own-easel",
  "own-cat",
];
const OBJECT_SALT = "own-i7c:";
const DESK_SALT = "desk-18y:";

export interface HomeThings {
  desk: ArtName;
  object: ArtName;
}

/**
 * One option for each id. The id picks it, and a second id with the same pick gets the next option
 * that is not in use. A thing repeats only when all options are in use. The id is the agent's, so
 * its things stay when it gets another session.
 */
function spread(options: readonly ArtName[], ids: readonly string[], salt: string) {
  const uses = options.map(() => 0);
  return ids.map(id => {
    const first = hashOf(salt + id) % options.length;
    const least = Math.min(...uses);
    const order = options.map((_, step) => (first + step) % options.length);
    const index = order.find(option => uses[option] === least) ?? first;
    uses[index] = least + 1;
    return options[index]!;
  });
}

function planThings(plan: PlacePlan): ReadonlyMap<string, HomeThings> {
  const homes = plan.seats.filter(seat => seat.home);
  const ids = homes.map(seat => seatOwnerOf(seat.id));
  const desks = spread(DESKS, ids, DESK_SALT);
  const objects = spread(OBJECTS, ids, OBJECT_SALT);
  return new Map(
    homes.map((seat, index) => [seat.id, { desk: desks[index]!, object: objects[index]! }])
  );
}

const planned = new WeakMap<PlacePlan, ReadonlyMap<string, HomeThings>>();

/** The homes of one plan share the work, so each home does not look at all others. */
export function homeThingsOf(plan: PlacePlan, seatId: string): HomeThings {
  let things = planned.get(plan);
  if (!things) {
    things = planThings(plan);
    planned.set(plan, things);
  }
  return things.get(seatId) ?? { desk: DESKS[0]!, object: OBJECTS[0]! };
}
