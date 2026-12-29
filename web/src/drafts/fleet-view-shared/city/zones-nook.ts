/** Small zones of 1.5 by 1.25 grid units for the places that no larger zone can use. */
import { disc, lot, main, marks, tall, thing, way, type ZonePlan } from "./zone-kit";

const W = 1.5;
const D = 1.25;
const nook = (ground: ZonePlan["ground"], things: ZonePlan["things"]): ZonePlan => ({
  width: W,
  depth: D,
  ground,
  things,
});

export const NOOKS = {
  garden: nook(
    [lot("lawn", 0, 0, W, D)],
    [
      main("tree-blossom", 0.45, 0.45),
      thing("flowers", 1.1, 0.4),
      thing("shrub", 0.4, 1.0),
      thing("bench-u", 1.0, 0.95),
    ]
  ),
  news: nook(
    [lot("stone", 0, 0, W, D)],
    [
      main("kiosk-u", 0.65, 0.5),
      thing("newsbox", 1.3, 0.35),
      thing("sandwich-u", 1.2, 0.9),
      thing("pigeons", 0.5, 1.1),
    ]
  ),
  tables: nook(
    [lot("cobble", 0, 0, W, D)],
    [
      main("parasol", 0.4, 0.45),
      main("parasol-teal", 1.1, 0.55),
      thing("planter-u", 0.7, 1.1),
      thing("cat", 1.3, 1.05),
    ]
  ),
  stop: nook(
    [lot("stone", 0, 0, W, D)],
    [
      main("busstop-u", 0.75, 0.5),
      thing("busflag", 1.4, 0.75),
      thing("bin", 0.15, 0.85),
      thing("scooter-u", 0.85, 1.05),
    ]
  ),
  bees: nook(
    [lot("meadow", 0, 0, W, D)],
    [
      main("hives", 0.5, 0.45),
      thing("flowers", 1.1, 0.4),
      thing("flowers", 0.45, 1.0),
      thing("bush", 1.15, 0.95),
    ]
  ),
  beach: nook(
    [lot("sand", 0, 0, W, D)],
    [main("sunbeds-u", 0.6, 0.6), thing("parasol-teal", 1.2, 0.45), thing("ball", 1.1, 1.0)]
  ),
  repair: nook(
    [lot("asphalt", 0, 0, W, D), lot("soil", 0.3, 0.3, 0.75, 0.55)],
    [
      main("barrier-u", 0.65, 1.0),
      thing("sand", 0.55, 0.45),
      thing("cone", 1.25, 0.35),
      thing("cone", 1.3, 1.0),
      thing("pipes-u", 0.9, 0.15),
    ]
  ),
  phone: nook(
    [lot("cobble", 0, 0, W, D)],
    [
      main("phonebox", 0.3, 0.35),
      thing("mailbox", 0.75, 0.3),
      thing("bench-u", 0.85, 0.75),
      tall("tree-small", 1.3, 0.35),
      thing("dog", 0.5, 1.1),
    ]
  ),
  rockery: nook(
    [lot("lawn", 0, 0, W, D), disc("stone", 0.7, 0.62, 0.42), disc("water", 0.7, 0.62, 0.35)],
    [
      main("reeds", 0.35, 0.8),
      thing("rocks", 1.15, 0.75),
      thing("lily", 0.8, 0.55),
      tall("tree-small", 0.15, 0.2),
      thing("flowers", 1.2, 0.25),
    ]
  ),
  woodpile: nook(
    [lot("meadow", 0, 0, W, D)],
    [
      main("tree-pine", 0.35, 0.35),
      thing("logs-u", 0.85, 0.8),
      thing("shrub", 1.25, 0.3),
      tall("tree-pine", 1.0, 0.25),
    ]
  ),
  bikes: nook(
    [
      lot("cobble", 0, 0, W, D),
      marks([
        [0.1, 0.85],
        [1.4, 0.85],
      ]),
    ],
    [
      main("bikes-u", 0.7, 0.45),
      thing("scooter-u", 0.5, 1.05),
      thing("bin", 1.35, 0.3),
      thing("hydrant", 1.3, 1.05),
    ]
  ),
  supper: nook(
    [lot("lawn", 0, 0, W, D), way("path", 9, [0, 1.1], [1.5, 1.05])],
    [
      main("picnic-u", 0.75, 0.55),
      thing("flowers", 0.2, 0.25),
      thing("dog", 1.2, 1.05),
      tall("tree-round", 1.3, 0.2),
    ]
  ),
} as const satisfies Readonly<Record<string, ZonePlan>>;
