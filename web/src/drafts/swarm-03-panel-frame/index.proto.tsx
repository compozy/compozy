/**
 * Session panels · Panel frame prototype (`swarm-03-panel-frame`):
 * covers every S2 right-region state (default 45%, min 420 px, max 75%, side-chat drawer
 * beside panel, narrow-split drawer fallback, switching from Changes panel, and two synced
 * windows of the same session).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { NORMAL_SWARM } from "../swarm-shared/fixtures/swarm";
import { PanelFrameScreen, type PanelFramePreset } from "./panel-frame-screen";

export const meta = definePrototype({
  title: "Session panels · Panel frame",
  spec: "swarm",
  surface: "S2",
  route: "/sessions/$id",
  states: [
    { id: "default", label: "S2 - Panel frame - open at default 45%" },
    { id: "min", label: "S2 - Panel frame - minimum width (420 px)" },
    { id: "max", label: "S2 - Panel frame - maximum width (75%)" },
    { id: "with-side-chat", label: "S2 - Panel frame - side chat drawer open beside panel" },
    { id: "drawer", label: "S2 - Panel frame - narrow split below 900 px (drawer fallback)" },
    { id: "from-review", label: "S2 - Panel frame - switching from Changes panel" },
    { id: "two-windows", label: "S2 - Panel frame - two windows of the same session synced" },
  ],
});

const BASE: PanelFramePreset = {
  swarm: NORMAL_SWARM,
  mode: "default",
};

const PRESETS: Record<string, PanelFramePreset> = {
  default: BASE,
  min: { swarm: NORMAL_SWARM, mode: "min" },
  max: { swarm: NORMAL_SWARM, mode: "max" },
  "with-side-chat": { swarm: NORMAL_SWARM, mode: "with-side-chat" },
  drawer: { swarm: NORMAL_SWARM, mode: "drawer" },
  "from-review": { swarm: NORMAL_SWARM, mode: "from-review" },
  "two-windows": { swarm: NORMAL_SWARM, mode: "two-windows" },
};

export default function PanelFramePrototype({ state }: PrototypeProps) {
  return <PanelFrameScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
