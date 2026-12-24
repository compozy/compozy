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

const IMAGES: readonly (Omit<TeamImage, "asset" | "at"> & { minute: number })[] = [
  {
    id: "sharp",
    title: "Text on a Retina screen",
    before: "sharp-before",
    member: "s1-stream",
    minute: 318,
  },
  { id: "window", title: "Two windows, one page", member: "s5-window", minute: 402 },
  { id: "downloads", title: "History of downloads", member: "s4-media-journal", minute: 287 },
  { id: "start", title: "The new start page", member: "s6-home", minute: 431 },
  { id: "signals", title: "What the agent sees", member: "qa-lab", minute: 655 },
];

export function teamImages(start: number): readonly TeamImage[] {
  return IMAGES.map(({ minute, ...image }) => ({
    ...image,
    asset: image.id,
    at: start + minute * MINUTE,
  }));
}
