/** The zones on the free floor of an office, and the small things that somebody left there. */
import type { PlacePlan } from "../contract";
import { floorArt, type FloorItem } from "./art";
import { COMMON, type KitName, type RoomCharacter } from "./character";
import { KITS, type RugKind } from "./kits";
import { hashOf } from "./iso";
import { randomOf, shuffled } from "./random";
import { boxShape, Cover, screenShape, type FloorBox, type Shape } from "./shapes";
import { cornerOf, placedShape, type Placed } from "./wall-plan";

export interface Rug {
  u: number;
  v: number;
  width: number;
  depth: number;
  kind: RugKind;
}

export interface FloorPlan {
  kits: readonly Placed[];
  rugs: readonly Rug[];
  /** Boxes with plants on the open sides. */
  planters: readonly Placed[];
  small: readonly Placed[];
}

/** Grid cells of floor for one zone, and for one small thing. */
const KIT_EVERY = 13;
const MOST_KITS = 9;
const SMALL_EVERY = 6;
const SMALL = { least: 5, most: 26, tries: 60, near: 0.75, edge: 0.3 };
const KIT = { edge: 0.32, gap: 0.16, apart: 0.5 };
/** The scan has at most this many steps along one side. */
const SCAN = { least: 0.4, steps: 34 };
/** A zone likes to be far from the others, up to this distance. */
const SPREAD = { most: 6, weight: 0.3 };
const PLANTER = { inset: 0.52, start: 1.9, end: 1.6, step: 0.5, gap: 2.1, share: 0.4, most: 2 };

const NOISE = { u: 12.9898, v: 78.233, seed: 0.0001, spread: 43_758.5453 };

/** A number from 0 to 1 for one place on the floor. The same place always gives the same one. */
function noise(u: number, v: number, seed: number): number {
  const wave = Math.sin(u * NOISE.u + v * NOISE.v + seed * NOISE.seed) * NOISE.spread;
  return wave - Math.floor(wave);
}

const PLANTS: readonly FloorItem[] = ["s-plant", "s-fern", "s-monstera"];

/** The whole picture of a small thing, because its cable or its papers lie beside its foot. */
function pictureShape(thing: Placed): Shape {
  const { width, height } = floorArt(thing.name);
  const { x, y } = cornerOf(thing);
  return screenShape(x, y, x + width, y + height);
}

interface Spot extends FloorBox {
  turned: boolean;
}

function findKit(
  { width, depth }: PlacePlan,
  name: KitName,
  cover: Cover,
  zones: readonly Spot[],
  seed: number
): Spot | null {
  const kit = KITS[name];
  const step = Math.max(SCAN.least, Math.max(width, depth) / SCAN.steps);
  let best: Spot | null = null;
  let bestScore = Number.NEGATIVE_INFINITY;
  for (const turned of [false, true]) {
    const [w, d] = turned ? [kit.depth, kit.width] : [kit.width, kit.depth];
    for (let u = KIT.edge; u + w <= width - KIT.edge; u += step) {
      for (let v = KIT.edge; v + d <= depth - KIT.edge; v += step) {
        const score =
          noise(u, v, seed) +
          Math.min(
            SPREAD.most,
            ...zones.map(zone =>
              Math.hypot(zone.u + zone.width / 2 - u - w / 2, zone.v + zone.depth / 2 - v - d / 2)
            )
          ) *
            SPREAD.weight;
        if (score <= bestScore) continue;
        const spot = { u, v, width: w, depth: d, height: kit.height, turned };
        if (!cover.isClear(boxShape(spot, KIT.gap))) continue;
        [best, bestScore] = [spot, score];
      }
    }
  }
  return best;
}

/** A flat runner needs only a free floor, so it fits where no furniture does. */
const RUNNER = { width: 0.75, depth: 2.3, enough: 3 };

function planRunners({ width, depth }: PlacePlan, cover: Cover, seed: number): readonly Rug[] {
  const runners: Rug[] = [];
  // Small things can lie on a runner, so it does not take its place from them.
  const own = new Cover([]);
  for (const turned of [false, true]) {
    const [w, d] = turned ? [RUNNER.depth, RUNNER.width] : [RUNNER.width, RUNNER.depth];
    let best: Rug | null = null;
    let bestScore = 0;
    for (let u = KIT.edge; u + w <= width - KIT.edge; u += SCAN.least) {
      for (let v = KIT.edge; v + d <= depth - KIT.edge; v += SCAN.least) {
        // The front of the floor is the part that looks empty.
        const score = noise(u, v, seed) + (u + v) / (width + depth);
        if (score <= bestScore) continue;
        const shape = boxShape({ u, v, width: w, depth: d, height: 0 }, KIT.gap);
        if (!cover.isClear(shape) || !own.isClear(shape)) continue;
        [best, bestScore] = [{ u, v, width: w, depth: d, kind: "border" }, score];
      }
    }
    if (!best) continue;
    runners.push(best);
    own.add(boxShape({ ...best, height: 0 }, KIT.gap));
  }
  return runners;
}

/** The parts of a kit on the floor. A turned kit changes u and v. */
function partsOf(name: KitName, { u, v, turned }: Spot): readonly Placed[] {
  return KITS[name].parts.map(part => ({
    name: part.name,
    u: u + (turned ? part.v : part.u),
    v: v + (turned ? part.u : part.v),
    turned,
  }));
}

function planPlanters(plan: PlacePlan, cover: Cover): readonly Placed[] {
  const random = randomOf(`${plan.computerId}:planters`);
  const planters: Placed[] = [];
  const { depth: length } = floorArt("f-planter").foot;
  for (const turned of [false, true]) {
    const side = turned ? plan.width : plan.depth;
    let left = PLANTER.most;
    for (let from = PLANTER.start; from + length < side - PLANTER.end; from += PLANTER.step) {
      if (left === 0) break;
      const placed: Placed = turned
        ? { name: "f-planter", u: from, v: plan.depth - PLANTER.inset, turned }
        : { name: "f-planter", u: plan.width - PLANTER.inset, v: from, turned };
      const shape = placedShape(placed);
      if (!cover.isClear(shape) || random() > PLANTER.share) continue;
      planters.push(placed);
      cover.add(shape);
      from += length + PLANTER.gap;
      left -= 1;
    }
  }
  return planters;
}

/** A small thing lies beside something larger more often than alone. */
function planSmall(
  plan: PlacePlan,
  names: readonly FloorItem[],
  anchors: readonly Placed[],
  extra: number,
  cover: Cover
): readonly Placed[] {
  const { width, depth, computerId } = plan;
  const count = Math.min(
    SMALL.most,
    Math.max(SMALL.least, Math.round((width * depth) / SMALL_EVERY)) + extra
  );
  const small: Placed[] = [];
  for (let index = 0; index < count; index += 1) {
    // After one of each, only plants repeat.
    const name = names[index] ?? PLANTS[index % PLANTS.length]!;
    const { foot } = floorArt(name);
    const random = randomOf(`${computerId}:small:${index}`);
    for (let tries = 0; tries < SMALL.tries; tries += 1) {
      const anchor =
        anchors.length > 0 && random() < SMALL.near
          ? anchors[Math.floor(random() * anchors.length)]
          : undefined;
      let u = SMALL.edge + random() * (width - foot.width - SMALL.edge * 2);
      let v = SMALL.edge + random() * (depth - foot.depth - SMALL.edge * 2);
      if (anchor) {
        const own = floorArt(anchor.name).foot;
        const [w, d] = anchor.turned ? [own.depth, own.width] : [own.width, own.depth];
        const reach = 0.1 + random() * 0.5;
        // In front of it, or at its open side.
        if (random() < 0.5) [u, v] = [anchor.u + w + reach, anchor.v + random() * d - 0.2];
        else [u, v] = [anchor.u + random() * w - 0.2, anchor.v + d + reach];
      }
      const inside =
        u >= 0.1 &&
        v >= 0.1 &&
        u + foot.width <= width - SMALL.edge &&
        v + foot.depth <= depth - SMALL.edge;
      if (!inside) continue;
      const placed: Placed = { name, u, v, turned: random() < 0.5 };
      const shape = pictureShape(placed);
      if (!cover.isClear(shape)) continue;
      small.push(placed);
      cover.add(shape);
      break;
    }
  }
  return small;
}

export function planFloor(
  plan: PlacePlan,
  character: RoomCharacter,
  along: readonly Placed[],
  cover: Cover
): FloorPlan {
  const { computerId, width, depth } = plan;
  const own = shuffled(character.kits, computerId);
  const ownKits = new Set(character.kits);
  const order = [
    ...own,
    ...shuffled<KitName>(COMMON.kits, computerId).filter(name => !ownKits.has(name)),
  ];
  const most = Math.min(MOST_KITS, Math.max(2, Math.round((width * depth) / KIT_EVERY)));
  const zones: Spot[] = [];
  const kits: Placed[] = [];
  const rugs: Rug[] = [];
  for (const name of order) {
    if (zones.length >= most) break;
    const spot = findKit(plan, name, cover, zones, hashOf(computerId + name));
    if (!spot) continue;
    zones.push(spot);
    cover.add(boxShape(spot, KIT.apart / 2));
    kits.push(...partsOf(name, spot));
    const { rug } = KITS[name];
    if (rug) rugs.push({ u: spot.u, v: spot.v, width: spot.width, depth: spot.depth, kind: rug });
  }
  if (zones.length < RUNNER.enough) {
    rugs.push(...planRunners(plan, cover, hashOf(computerId)));
  }
  const planters = planPlanters(plan, cover);
  const ownSmall = new Set(character.small);
  const names: readonly FloorItem[] = [
    ...shuffled(character.small, computerId),
    ...shuffled<FloorItem>(COMMON.small, computerId).filter(name => !ownSmall.has(name)),
  ];
  const small = planSmall(plan, names, [...along, ...kits], most - zones.length, cover);
  return { kits, rugs, planters, small };
}
