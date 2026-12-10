/**
 * Session panels · Panel states prototype (`swarm-04-panel-states`):
 * covers all 9 S3 host states around the extension panel block tree.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { NORMAL_SWARM } from "../swarm-shared/fixtures/swarm";
import { PanelStatesScreen, type PanelStatesPreset } from "./panel-states-screen";

export const meta = definePrototype({
  title: "Session panels · Panel states",
  spec: "swarm",
  surface: "S3",
  route: "/sessions/$id",
  states: [
    { id: "opening", label: "S3 - Panel states - opening skeleton" },
    { id: "timeout", label: "S3 - Panel states - open timed out with Retry" },
    { id: "crashed", label: "S3 - Panel states - provider crashed (last good dimmed)" },
    { id: "reconnecting", label: "S3 - Panel states - reconnecting (no band, content stays)" },
    { id: "version-mismatch", label: "S3 - Panel states - protocol major mismatch" },
    { id: "missing-capability", label: "S3 - Panel states - missing required capability" },
    { id: "unsupported-block", label: "S3 - Panel states - unsupported block placeholder" },
    { id: "invalid-block", label: "S3 - Panel states - block with invalid data" },
    { id: "disabled", label: "S3 - Panel states - extension disabled while open" },
  ],
});

const BASE: PanelStatesPreset = {
  swarm: NORMAL_SWARM,
  kind: "opening",
};

const PRESETS: Record<string, PanelStatesPreset> = {
  opening: BASE,
  timeout: { swarm: NORMAL_SWARM, kind: "timeout" },
  crashed: { swarm: NORMAL_SWARM, kind: "crashed" },
  reconnecting: { swarm: NORMAL_SWARM, kind: "reconnecting" },
  "version-mismatch": { swarm: NORMAL_SWARM, kind: "version-mismatch" },
  "missing-capability": { swarm: NORMAL_SWARM, kind: "missing-capability" },
  "unsupported-block": { swarm: NORMAL_SWARM, kind: "unsupported-block" },
  "invalid-block": { swarm: NORMAL_SWARM, kind: "invalid-block" },
  disabled: { swarm: NORMAL_SWARM, kind: "disabled" },
};

export default function PanelStatesPrototype({ state }: PrototypeProps) {
  return <PanelStatesScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
