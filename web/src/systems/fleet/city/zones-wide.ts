/** Zones for a long curb, 3.6 by 1.2 units, and landmarks for two free seats, 4.9 by 2.4 units. */
import { disc, frame, lot, main, marks, ring, tall, thing, way, type ZonePlan } from "./zone-kit";

const strip = (ground: ZonePlan["ground"], things: ZonePlan["things"]): ZonePlan => ({
  width: 3.6,
  depth: 1.2,
  ground,
  things,
});
const wide = (ground: ZonePlan["ground"], things: ZonePlan["things"]): ZonePlan => ({
  width: 4.9,
  depth: 2.4,
  ground,
  things,
});

export const STRIPS = {
  cafe: strip(
    [lot("cobble", 0, 0, 3.6, 1.2)],
    [
      main("parasol", 0.45, 0.4),
      main("parasol-teal", 1.25, 0.55),
      main("parasol", 2.05, 0.4),
      thing("planter-u", 2.75, 0.4),
      thing("sandwich-u", 3.3, 0.6),
      thing("barrels", 0.1, 0.9),
      thing("cat", 1.75, 0.95),
      thing("pigeons", 2.6, 0.95),
    ]
  ),
  platform: strip(
    [
      lot("stone", 0, 0, 3.6, 1.2),
      lot("asphalt", 0, 0.76, 3.6, 0.44),
      marks(
        [
          [0, 0.88],
          [3.6, 0.88],
        ],
        [
          [0, 1.08],
          [3.6, 1.08],
        ]
      ),
    ],
    [
      main("platform-u", 1.7, 0.4),
      thing("clockpost", 3.2, 0.4),
      thing("signal", 0.2, 0.55),
      thing("newsbox", 3.35, 0.2),
    ]
  ),
  hedges: strip(
    [lot("lawn", 0, 0, 3.6, 1.2), way("path", 9, [0, 0.95], [3.6, 0.95])],
    [
      main("hedge-u", 0.8, 0.35),
      main("hedge-u", 2.3, 0.35),
      thing("bench-u", 1.55, 0.45),
      thing("flowers", 3.2, 0.4),
      tall("tree-slim", 0.12, 0.3),
      thing("dog", 2.7, 0.95),
    ]
  ),
  rack: strip(
    [lot("cobble", 0, 0, 3.6, 1.2)],
    [
      main("bikes-u", 0.7, 0.45),
      thing("bikes-u", 1.7, 0.45),
      thing("bench-u", 2.75, 0.45),
      tall("tree-round", 3.35, 0.35),
      thing("bin", 2.2, 0.75),
      thing("scooter-u", 1.2, 0.95),
    ]
  ),
  arcade: strip(
    [lot("cobble", 0, 0, 3.6, 1.2)],
    [
      main("stall-red-u", 0.65, 0.45),
      main("stall-mauve-u", 1.8, 0.45),
      main("stall-teal-u", 2.95, 0.45),
      thing("crates", 1.25, 0.9),
      thing("barrels", 2.4, 0.95),
      thing("pigeons", 0.6, 1.05),
    ]
  ),
  canal: strip(
    [lot("stone", 0, 0, 3.6, 1.2), lot("water", 0, 0.14, 3.6, 0.92)],
    [
      main("bridge-v", 1.8, 0.6),
      thing("rowboat-u", 0.7, 0.55, { motion: "bob" }),
      thing("duck", 2.8, 0.75, { motion: "bob" }),
      thing("lily", 3.2, 0.45),
      thing("reeds", 0.15, 0.95),
    ]
  ),
  beds: strip(
    [lot("meadow", 0, 0, 3.6, 1.2)],
    [
      main("bed-u", 0.95, 0.35),
      main("bed-u", 2.65, 0.35),
      thing("scarecrow", 1.8, 0.4),
      thing("hives", 3.3, 0.85),
      thing("fence-u", 0.7, 1.05),
      thing("fence-u", 2.0, 1.05),
    ]
  ),
  bays: strip(
    [
      lot("asphalt", 0, 0, 3.6, 1.2),
      marks(frame(0.1, 0.12, 1.65, 0.62), frame(1.85, 0.12, 1.65, 0.62)),
    ],
    [
      main("van-u", 0.92, 0.42),
      main("car-slate-u", 2.65, 0.42),
      thing("cone", 1.8, 0.95),
      thing("hydrant", 3.4, 1.0),
    ]
  ),
  stands: strip(
    [lot("court", 0, 0, 3.6, 1.2), marks(frame(0.1, 0.72, 3.4, 0.4))],
    [
      main("bleachers-u", 1.2, 0.4),
      thing("goal-u", 3.05, 0.55),
      thing("ball", 2.4, 0.9),
      thing("bin", 2.3, 0.3),
    ]
  ),
  yard: strip(
    [lot("asphalt", 0, 0, 3.6, 1.2)],
    [
      main("container-teal-u", 0.75, 0.4),
      main("pipes-u", 2.05, 0.4),
      thing("sand", 3.0, 0.45),
      thing("cone", 1.5, 0.95),
      thing("barrier-u", 2.4, 1.0),
    ]
  ),
  avenue: strip(
    [lot("lawn", 0, 0, 3.6, 1.2), way("path", 10, [0, 0.9], [3.6, 0.9])],
    [
      main("tree-round", 0.4, 0.4),
      main("tree-blossom", 1.4, 0.4),
      main("tree-round", 2.4, 0.4),
      tall("tree-small", 3.25, 0.45),
      thing("bench-u", 1.9, 0.6),
      thing("flowers", 0.9, 0.45),
    ]
  ),
} as const satisfies Readonly<Record<string, ZonePlan>>;

export const HEROES = {
  park: wide(
    [
      lot("lawn", 0, 0, 4.9, 2.4),
      way("path", 12, [0, 2.0], [1.3, 2.05], [2.3, 2.0], [3.4, 2.0], [4.9, 1.7]),
      way("path", 12, [2.1, 0], [2.1, 2.0]),
      disc("stone", 1.05, 0.95, 0.8),
      disc("stone", 2.7, 0.95, 0.84),
      lot("stone", 0.9, 0.35, 2.0, 1.2),
      disc("water", 1.05, 0.95, 0.72),
      disc("water", 2.7, 0.95, 0.76),
      lot("water", 0.95, 0.43, 1.9, 1.04),
    ],
    [
      main("bridge-v", 2.05, 0.95),
      main("gazebo", 4.1, 0.85),
      tall("tree-oak", 0.25, 0.25),
      thing("duck", 1.1, 0.9, { motion: "bob" }),
      thing("duck", 1.35, 1.2),
      thing("lily", 2.9, 0.8),
      thing("reeds", 0.55, 1.5),
      thing("bench-u", 0.9, 1.85),
      thing("flowers", 3.4, 2.25),
      thing("flowers", 4.6, 2.1),
      tall("tree-blossom", 3.35, 0.2),
      thing("dog", 1.9, 2.15),
    ]
  ),
  harbor: wide(
    [lot("stone", 0, 0, 4.9, 2.4), lot("water", 0.16, 0.16, 4.58, 2.08)],
    [
      main("lighthouse", 0.75, 0.75),
      main("ferry-u", 2.55, 0.75, { motion: "bob" }),
      main("pier-u", 3.75, 1.35),
      thing("sailboat-u", 1.4, 1.75, { motion: "bob" }),
      thing("rowboat-u", 3.5, 1.9),
      thing("duck", 2.3, 1.7),
      thing("reeds", 4.5, 0.4),
      thing("rocks", 0.45, 1.5),
      thing("lily", 4.4, 2.0),
    ]
  ),
  site: wide(
    [lot("soil", 0, 0, 4.9, 2.4), lot("asphalt", 2.4, 1.5, 2.5, 0.9)],
    [
      main("frame", 1.15, 1.1),
      main("crane", 2.75, 0.6),
      main("crane-load", 3.9, 0.6, { up: 44, motion: "hoist" }),
      main("digger-u", 3.25, 1.5),
      thing("sand", 4.3, 0.75),
      thing("pipes-u", 4.35, 1.4),
      thing("barrier-u", 2.9, 2.25),
      thing("barrier-u", 3.9, 2.25),
      thing("cone", 2.4, 2.2),
      thing("cone", 4.6, 2.2),
    ]
  ),
  fair: wide(
    [
      lot("cobble", 0, 0, 4.9, 2.4),
      disc("stone", 3.65, 1.1, 0.95),
      ring(3.65, 1.1, 0.85),
      lot("stone", 0.6, 0.5, 1.2, 1.1),
    ],
    [
      main("ferris-back-u", 1.2, 1.0),
      main("ferris-wheel", 1.2, 1.0, { up: 62, motion: "spin" }),
      main("ferris-front-u", 1.2, 1.0),
      main("carousel", 3.65, 1.1),
      thing("booth-u", 2.35, 1.5),
      thing("balloons", 2.6, 2.1),
      thing("bench-u", 0.7, 2.1),
      thing("lamp-twin", 2.4, 0.25),
      thing("bin", 4.6, 2.1),
      thing("stall-mauve-u", 1.6, 2.0),
    ]
  ),
  sports: wide(
    [
      lot("court", 0, 0, 4.9, 2.4),
      marks(
        frame(0.16, 0.16, 4.58, 2.08),
        [
          [2.45, 0.16],
          [2.45, 2.24],
        ],
        frame(0.16, 0.85, 0.75, 0.7),
        frame(3.99, 0.85, 0.75, 0.7)
      ),
      ring(2.45, 1.2, 0.36),
    ],
    [
      main("hoop-u", 0.2, 1.2),
      thing("ball", 2.9, 1.5),
      main("bleachers-u", 2.0, 0.2),
      thing("bench-v", 4.75, 0.7),
      thing("bike-u", 3.4, 2.25),
      thing("scooter-u", 4.3, 0.35),
    ]
  ),
  market: wide(
    [lot("cobble", 0, 0, 4.9, 2.4), disc("stone", 2.45, 1.2, 1.0), ring(2.45, 1.2, 0.9)],
    [
      main("fountain", 2.45, 1.2),
      main("stall-red-u", 0.75, 0.5),
      main("stall-teal-u", 0.75, 1.65),
      main("foodtruck-u", 4.05, 0.6),
      thing("parasol", 3.85, 1.75),
      thing("parasol-teal", 4.5, 1.8),
      thing("crates", 1.35, 1.1),
      thing("pigeons", 2.6, 2.2),
      thing("sandwich-u", 3.3, 1.5),
      thing("barrels", 0.2, 1.15),
    ]
  ),
  oldtown: wide(
    [
      lot("cobble", 0, 0, 4.9, 2.4),
      disc("stone", 3.0, 1.15, 0.9),
      ring(3.0, 1.15, 0.8),
      lot("lawn", 0.1, 1.55, 1.6, 0.75),
    ],
    [
      main("rowhouse-u", 1.1, 0.7),
      main("clock-tower", 3.0, 1.1),
      thing("well", 4.3, 0.8),
      tall("tree-slim", 0.35, 1.9),
      thing("flowers", 1.1, 1.95),
      thing("bench-u", 2.3, 2.15),
      thing("pigeons", 3.4, 2.1),
      thing("barrels", 4.6, 1.5),
      thing("cat", 4.1, 1.9),
    ]
  ),
  station: wide(
    [
      lot("stone", 0, 0, 4.9, 2.4),
      lot("asphalt", 0, 0.95, 4.9, 0.72),
      marks(
        [
          [0, 1.14],
          [4.9, 1.14],
        ],
        [
          [0, 1.48],
          [4.9, 1.48],
        ]
      ),
    ],
    [
      main("platform-u", 1.75, 0.5),
      main("tram-u", 1.7, 1.31),
      main("kiosk-u", 3.85, 0.5),
      thing("clockpost", 3.2, 0.6),
      thing("signal", 4.6, 0.75),
      thing("bench-u", 1.0, 2.1),
      thing("newsbox", 4.5, 0.3),
      thing("bikes-u", 3.7, 2.1),
      tall("tree-round", 2.4, 2.1),
      thing("bin", 1.7, 2.1),
    ]
  ),
} as const satisfies Readonly<Record<string, ZonePlan>>;
