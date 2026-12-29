/** The zones of an office: what stands in each one, and the rug below it. */
import { floorArt, type FloorItem } from "./art";
import type { KitName } from "./character";

export type RugKind = "border" | "round" | "stripes";

interface Part {
  name: FloorItem;
  u: number;
  v: number;
}

export interface Kit {
  /** Grid cells. A turned kit changes its two sides. */
  width: number;
  depth: number;
  /** World pixels. */
  height: number;
  parts: readonly Part[];
  rug?: RugKind;
}

function single(name: FloorItem, rug?: RugKind): Kit {
  const { foot, top } = floorArt(name);
  return { ...foot, height: top, parts: [{ name, u: 0, v: 0 }], rug };
}

export const KITS: Readonly<Record<KitName, Kit>> = {
  lounge: {
    width: 2.15,
    depth: 1.9,
    height: 36,
    rug: "border",
    parts: [
      { name: "sofa", u: 0.05, v: 0.2 },
      { name: "table", u: 1.35, v: 0.6 },
    ],
  },
  briefing: {
    width: 3.2,
    depth: 1.85,
    height: 62,
    rug: "stripes",
    parts: [
      { name: "k-easel", u: 0, v: 0.25 },
      { name: "k-meeting", u: 0.75, v: 0 },
    ],
  },
  meeting: single("k-meeting", "border"),
  pingpong: single("k-pingpong"),
  foosball: single("k-foosball", "stripes"),
  reading: single("k-reading", "round"),
  bar: single("k-bar"),
  island: single("k-island"),
  project: single("k-project", "border"),
  train: single("k-train", "border"),
  chess: single("k-chess", "round"),
  easel: single("k-easel"),
  mats: single("k-mats"),
  cushions: single("k-cushions", "round"),
};
