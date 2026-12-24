/** Images of the demo seed. They show a test product, so no private screen is in a fixture. */
import baseline from "../../../../../../internal/demoseed/captures/pix-baseline.png?url";
import gates from "../../../../../../internal/demoseed/captures/pix-gates.png?url";
import ledger from "../../../../../../internal/demoseed/captures/pix-ledger.png?url";
import revised from "../../../../../../internal/demoseed/captures/pix-revised.png?url";
import incident from "../../../../../../internal/demoseed/captures/pix-route-incident.png?url";
import replay from "../../../../../../internal/demoseed/captures/pix-route-replay.png?url";

import type { TeamImage } from "../../lib/team-run/types";
import { MINUTE } from "./members";

const ASSETS: ReadonlyMap<string, string> = new Map([
  ["sharp-before", baseline],
  ["sharp", revised],
  ["window", incident],
  ["downloads", ledger],
  ["start", gates],
  ["signals", replay],
]);

export function teamAssetUrl(asset: string | undefined): string | null {
  return (asset && ASSETS.get(asset)) || null;
}

type ImageFixture = Omit<TeamImage, "asset" | "at"> & { minute: number };

const SHARP: ImageFixture = {
  id: "sharp",
  title: "Text on a Retina screen",
  before: "sharp-before",
  member: "s1-stream",
  minute: 246,
};

const IMAGES: readonly ImageFixture[] = [
  SHARP,
  { id: "downloads", title: "History of downloads", member: "s4-media-journal", minute: 262 },
  { id: "window", title: "Two windows, one page", member: "s5-window", minute: 356 },
  { id: "start", title: "The new start page", member: "s6-home", minute: 431 },
  { id: "signals", title: "What the agent sees", member: "qa-lab", minute: 648 },
];

/** The first images, from the hours that the working run covers. */
const EARLY_IMAGES: readonly ImageFixture[] = [
  { ...SHARP, minute: 131 },
  { id: "window", title: "First window that moves", member: "s5-window", minute: 149 },
  { id: "start", title: "First start page", member: "s6-home", minute: 156 },
];

function toTeamImages(images: readonly ImageFixture[], start: number): readonly TeamImage[] {
  return images.map(({ minute, ...image }) => ({
    ...image,
    asset: image.id,
    at: start + minute * MINUTE,
  }));
}

export function teamImages(start: number): readonly TeamImage[] {
  return toTeamImages(IMAGES, start);
}

export function earlyTeamImages(start: number): readonly TeamImage[] {
  return toTeamImages(EARLY_IMAGES, start);
}
