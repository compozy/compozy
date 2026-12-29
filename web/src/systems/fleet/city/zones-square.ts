/** Zones of 2.4 by 2.4 grid units. One fits where a block has a free seat. */
import { disc, frame, lot, main, marks, ring, tall, thing, way, type ZonePlan } from "./zone-kit";

const S = 2.4;
const square = (ground: ZonePlan["ground"], things: ZonePlan["things"]): ZonePlan => ({
  width: S,
  depth: S,
  ground,
  things,
});
const lawn = lot("lawn", 0, 0, S, S);

export const SQUARES = {
  pond: square(
    [
      lawn,
      way("path", 11, [0, 2.05], [1.2, 2.1], [2.1, 1.9], [2.15, 0]),
      disc("stone", 1.05, 1.0, 0.76),
      disc("water", 1.05, 1.0, 0.68),
    ],
    [
      main("tree-oak", 0.3, 0.35),
      thing("reeds", 0.6, 1.45),
      thing("lily", 1.25, 0.8),
      thing("duck", 0.95, 1.15, { motion: "bob" }),
      thing("rocks", 1.62, 1.42),
      thing("bench-v", 2.0, 1.35),
      thing("flowers", 0.4, 2.2),
    ]
  ),
  fountain: square(
    [disc("stone", 1.2, 1.2, 1.16), ring(1.2, 1.2, 1.02), ring(1.2, 1.2, 0.84)],
    [
      main("fountain", 1.2, 1.2),
      thing("planter-u", 0.55, 2.2),
      thing("planter-v", 2.2, 0.55),
      thing("pigeons", 2.0, 2.0),
      thing("bench-u", 1.2, 0.12),
    ]
  ),
  stalls: square(
    [lot("cobble", 0, 0, S, S)],
    [
      main("stall-red-u", 0.65, 0.5),
      main("stall-teal-u", 1.8, 0.55),
      thing("stall-mauve-u", 1.75, 1.6),
      thing("crates", 0.55, 1.45),
      thing("barrels", 0.95, 1.85),
      thing("sandwich-u", 0.35, 2.15),
      thing("dog", 1.4, 2.25),
    ]
  ),
  foodtruck: square(
    [
      lot("asphalt", 0, 0, S, 1.35),
      lot("cobble", 0, 1.35, S, 1.05),
      marks([
        [0.05, 1.35],
        [2.35, 1.35],
      ]),
    ],
    [
      main("foodtruck-u", 1.05, 0.62),
      thing("parasol", 0.45, 1.85),
      thing("parasol-teal", 1.3, 1.9),
      thing("sandwich-u", 2.0, 1.5),
      thing("bin", 2.15, 1.95),
      thing("pigeons", 0.9, 2.3),
    ]
  ),
  clock: square(
    [lot("cobble", 0, 0, S, S), disc("stone", 1.15, 1.15, 0.95), ring(1.15, 1.15, 0.86)],
    [
      main("clock-tower", 1.1, 1.1),
      thing("planter-u", 1.1, 2.05),
      thing("bench-v", 2.15, 1.1),
      thing("bike-u", 0.35, 1.95),
      thing("pigeons", 1.95, 2.05),
    ]
  ),
  statue: square(
    [
      lawn,
      way("path", 12, [1.2, 0], [1.2, 2.4]),
      way("path", 12, [0, 1.2], [2.4, 1.2]),
      disc("path", 1.2, 1.2, 0.58),
    ],
    [
      main("statue", 1.2, 1.2),
      thing("flowers", 0.5, 0.5),
      thing("flowers", 1.9, 0.5),
      thing("flowers", 0.5, 1.9),
      thing("flowers", 1.9, 1.9),
      thing("shrub", 0.75, 0.3),
      thing("shrub", 0.3, 0.8),
      thing("bench-u", 1.85, 0.95),
    ]
  ),
  cottage: square(
    [lawn, way("path", 9, [1.2, 1.35], [1.3, 2.4])],
    [
      main("cottage-red-u", 1.15, 0.8),
      thing("fence-u", 0.6, 2.2),
      thing("mailbox", 1.55, 2.15),
      thing("flowers", 0.55, 1.6),
      thing("shrub", 1.75, 1.5),
      tall("tree-small", 2.1, 1.75),
    ]
  ),
  bluehouse: square(
    [lawn, way("path", 9, [1.35, 1.2], [2.4, 1.3])],
    [
      main("cottage-slate-v", 0.8, 1.15),
      thing("fence-v", 2.2, 0.6),
      thing("roof-laundry", 1.7, 1.95),
      thing("bed-v", 1.6, 0.5),
      thing("cat", 2.15, 1.75),
    ]
  ),
  terrace: square(
    [lot("cobble", 0, 0, S, S), lot("lawn", 0.1, 1.5, 1.4, 0.8)],
    [
      main("rowhouse-u", 1.15, 0.7),
      thing("bins-u", 1.95, 1.5),
      tall("tree-slim", 0.35, 1.9),
      thing("flowers", 0.9, 1.9),
      thing("bike-u", 1.7, 2.1),
    ]
  ),
  playground: square(
    [lawn, lot("sand", 0.2, 0.25, 2.0, 1.65)],
    [
      main("slide-u", 0.75, 0.7),
      main("swing-u", 1.5, 1.35),
      thing("ball", 0.75, 1.7),
      thing("bench-u", 0.9, 2.15),
      tall("tree-round", 2.15, 0.3),
      thing("scooter-u", 1.9, 2.15),
    ]
  ),
  hoops: square(
    [
      lot("court", 0, 0, S, S),
      marks(frame(0.16, 0.16, 2.08, 2.08), frame(0.16, 0.85, 0.75, 0.7), [
        [0.16, 0.45],
        [0.8, 0.45],
        [1.25, 0.8],
        [1.4, 1.2],
        [1.25, 1.6],
        [0.8, 1.95],
        [0.16, 1.95],
      ]),
    ],
    [
      main("hoop-u", 0.2, 1.2),
      thing("ball", 1.35, 1.5),
      thing("bench-v", 2.3, 0.7),
      thing("bike-v", 2.25, 1.7),
    ]
  ),
  allotment: square(
    [lot("meadow", 0, 0, S, S), way("path", 9, [1.95, 0], [1.95, 2.4])],
    [
      main("bed-u", 0.95, 0.4),
      main("bed-u", 0.95, 1.05),
      main("bed-u", 0.95, 1.7),
      thing("scarecrow", 0.3, 0.72),
      thing("barrels", 2.2, 0.4),
      thing("fence-u", 0.7, 2.25),
      thing("hives", 2.15, 2.0),
    ]
  ),
  greenhouse: square(
    [lot("meadow", 0, 0, S, S), way("path", 9, [2.1, 0.6], [2.1, 2.4])],
    [
      main("greenhouse-u", 1.05, 0.65),
      thing("bed-u", 0.9, 1.65),
      thing("crates", 1.95, 1.55),
      thing("flowers", 0.4, 2.15),
      thing("flowers", 1.2, 2.15),
    ]
  ),
  gazebo: square(
    [lawn, way("path", 11, [1.2, 1.2], [1.25, 2.4]), disc("path", 1.2, 1.1, 0.8)],
    [
      main("gazebo", 1.2, 1.1),
      thing("flowers", 0.4, 1.75),
      thing("flowers", 2.0, 1.85),
      thing("bench-u", 0.6, 2.2),
      tall("tree-blossom", 2.15, 0.35),
    ]
  ),
  carousel: square(
    [disc("stone", 1.2, 1.15, 1.0), ring(1.2, 1.15, 0.9)],
    [
      main("carousel", 1.2, 1.15),
      thing("balloons", 0.35, 1.9),
      thing("bench-u", 1.4, 2.2),
      thing("lamp-twin", 2.2, 0.3),
    ]
  ),
  tent: square(
    [lawn, way("path", 12, [1.2, 1.9], [1.25, 2.4])],
    [
      main("tent", 1.15, 1.05),
      thing("booth-u", 2.05, 1.75),
      thing("balloons", 0.4, 2.0),
      thing("barrels", 0.2, 0.9),
    ]
  ),
  ferris: square(
    [lot("cobble", 0, 0, S, S), lot("stone", 0.6, 0.6, 1.2, 1.1)],
    [
      main("ferris-back-u", 1.2, 1.1),
      main("ferris-wheel", 1.2, 1.1, { up: 62, motion: "spin" }),
      main("ferris-front-u", 1.2, 1.1),
      thing("booth-u", 0.45, 1.8),
      thing("balloons", 2.05, 1.9),
    ]
  ),
  depot: square(
    [
      lot("asphalt", 0, 0, S, S),
      marks([
        [1.6, 0.2],
        [1.6, 2.2],
      ]),
    ],
    [
      main("stack-u", 0.8, 0.45),
      main("container-red-u", 0.85, 1.2),
      thing("pipes-v", 1.95, 0.8),
      thing("crates", 0.55, 1.85),
      thing("cone", 1.25, 1.85),
      thing("cone", 1.75, 2.05),
    ]
  ),
  dig: square(
    [lot("soil", 0, 0, S, S), disc("sand", 1.75, 0.7, 0.42)],
    [
      main("digger-u", 0.75, 1.0),
      thing("sand", 1.8, 0.7),
      thing("barrier-u", 0.6, 2.2),
      thing("barrier-u", 1.6, 2.2),
      thing("cone", 2.2, 1.9),
      thing("cone", 2.2, 1.3),
    ]
  ),
  shell: square(
    [lot("soil", 0, 0, S, S)],
    [main("frame", 1.15, 1.1), thing("barrier-v", 2.3, 1.1), thing("cone", 2.2, 2.2)]
  ),
  crane: square(
    [lot("soil", 0, 0, S, S), lot("asphalt", 0.3, 1.2, 1.7, 0.9)],
    [
      main("crane", 0.5, 0.75),
      main("crane-load", 1.65, 0.75, { up: 42, motion: "hoist" }),
      thing("pipes-u", 0.95, 1.6),
      thing("sand", 1.75, 0.8),
      thing("barrier-u", 0.6, 2.25),
      thing("cone", 1.35, 2.25),
      thing("crates", 1.95, 1.8),
    ]
  ),
  tank: square(
    [lot("meadow", 0, 0, S, S), disc("stone", 0.95, 0.95, 0.6)],
    [
      main("watertower", 0.95, 0.95),
      thing("fence-u", 0.7, 2.2),
      thing("logs-u", 1.8, 1.7),
      thing("barrels", 2.0, 0.8),
      thing("shrub", 0.4, 1.7),
      tall("tree-pine", 2.15, 0.25),
    ]
  ),
  parking: square(
    [
      lot("asphalt", 0, 0, S, S),
      marks(
        [
          [0.05, 0.2],
          [0.05, 1.5],
        ],
        [
          [0.8, 0.2],
          [0.8, 1.5],
        ],
        [
          [1.55, 0.2],
          [1.55, 1.5],
        ],
        [
          [2.3, 0.2],
          [2.3, 1.5],
        ]
      ),
    ],
    [
      main("car-cream-v", 0.42, 0.85),
      main("car-teal-v", 1.92, 0.85),
      thing("scooter-v", 1.05, 0.7),
      thing("lamp", 0.2, 2.2),
      thing("bins-u", 1.9, 2.15),
      thing("hydrant", 1.0, 2.25),
    ]
  ),
  lighthouse: square(
    [lot("stone", 0, 0, S, S), lot("water", 0.16, 0.16, 2.08, 2.08)],
    [
      main("lighthouse", 0.85, 0.85),
      thing("sailboat-u", 1.5, 1.6, { motion: "bob" }),
      thing("rocks", 0.5, 1.45),
      thing("duck", 1.95, 0.7),
      thing("reeds", 0.35, 2.05),
    ]
  ),
  marina: square(
    [lot("stone", 0, 0, S, S), lot("water", 0.16, 0.16, 2.08, 2.08)],
    [
      main("pier-u", 0.95, 1.05),
      main("sailboat-u", 1.25, 0.5, { motion: "bob" }),
      thing("rowboat-u", 0.95, 1.65),
      thing("duck", 1.8, 1.75, { motion: "bob" }),
      thing("reeds", 2.05, 0.4),
      thing("lily", 0.45, 2.0),
    ]
  ),
  picnic: square(
    [lawn, disc("meadow", 1.3, 1.4, 0.7)],
    [
      main("tree-oak", 0.55, 0.6),
      main("picnic-u", 1.35, 1.4),
      thing("dog", 2.0, 1.9),
      thing("ball", 0.8, 2.0),
      tall("tree-small", 2.05, 0.45),
      thing("flowers", 0.3, 1.5),
    ]
  ),
  grove: square(
    [lot("meadow", 0, 0, S, S), way("path", 9, [0, 1.7], [1.1, 1.6], [2.4, 2.0])],
    [
      main("tree-pine", 0.45, 0.5),
      main("tree-pine", 1.2, 0.35),
      main("tree-pine", 0.8, 1.1),
      tall("tree-pine", 1.95, 0.8),
      thing("logs-u", 1.5, 1.35),
      thing("rocks", 0.45, 2.1),
      thing("shrub", 2.1, 1.5),
    ]
  ),
  orchard: square(
    [lawn],
    [
      main("tree-blossom", 0.5, 0.5),
      main("tree-blossom", 1.75, 0.55),
      main("tree-blossom", 0.55, 1.7),
      thing("crates", 1.15, 1.2),
      thing("bench-u", 1.65, 2.1),
      thing("flowers", 1.9, 1.45),
    ]
  ),
  well: square(
    [lot("cobble", 0, 0, S, S), disc("stone", 1.1, 1.1, 0.62), ring(1.1, 1.1, 0.5)],
    [
      main("well", 1.1, 1.1),
      thing("bench-u", 1.1, 0.2),
      thing("barrels", 0.4, 1.7),
      thing("cat", 1.8, 1.6),
      tall("tree-slim", 2.1, 0.4),
      thing("planter-u", 1.3, 2.15),
    ]
  ),
} as const satisfies Readonly<Record<string, ZonePlan>>;
