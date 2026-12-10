/**
 * Swarm · Progress prototype (`swarm-10-progress`): covers every S11 state (`US-024`, `US-017`).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { NORMAL_SWARM, VOLUME_SWARM } from "../swarm-shared/fixtures/swarm";
import {
  PROGRESS_COMPARE_SIZES_SERIES,
  PROGRESS_FAILED_SERIES,
  PROGRESS_NORMAL_SERIES,
  PROGRESS_SINGLE_SERIES,
  PROGRESS_VOLUME_SERIES,
} from "../swarm-shared/progress/fixtures/progress-captures";
import { ProgressScreen, type ProgressPreset } from "./progress-screen";

export const meta = definePrototype({
  title: "Swarm · Progress",
  spec: "swarm",
  surface: "S11",
  route: "/sessions/$id",
  states: [
    { id: "series", label: "S11 - Progress - captures by series (3 series)" },
    { id: "empty", label: "S11 - Progress - no captures" },
    { id: "single-capture", label: "S11 - Progress - single capture (no compare)" },
    { id: "compare", label: "S11 - Progress - compare overlaid with divider" },
    { id: "compare-sizes", label: "S11 - Progress - compare different sizes with notice" },
    { id: "viewer", label: "S11 - Progress - full-size viewer dialog" },
    { id: "image-failed", label: "S11 - Progress - image failed with Retry" },
    { id: "volume-40", label: "S11 - Progress - volume (40 captures in 6 series)" },
  ],
});

const BASE: ProgressPreset = {
  swarm: NORMAL_SWARM,
  series: PROGRESS_NORMAL_SERIES,
  initialOpenSeriesId: null,
};

const PRESETS: Record<string, ProgressPreset> = {
  series: BASE,
  empty: {
    swarm: NORMAL_SWARM,
    series: [],
  },
  "single-capture": {
    swarm: NORMAL_SWARM,
    series: PROGRESS_SINGLE_SERIES,
  },
  compare: {
    swarm: NORMAL_SWARM,
    series: PROGRESS_NORMAL_SERIES,
    initialOpenSeriesId: "invoices-table",
    initialCompare: {
      seriesId: "invoices-table",
      beforeId: "cap-invoices-table-3",
      afterId: "cap-invoices-table-4",
      position: 50,
    },
  },
  "compare-sizes": {
    swarm: NORMAL_SWARM,
    series: PROGRESS_COMPARE_SIZES_SERIES,
    initialOpenSeriesId: "invoices-table",
    initialCompare: {
      seriesId: "invoices-table",
      beforeId: "cap-invoices-table-3",
      afterId: "cap-invoices-table-4",
      position: 50,
    },
  },
  viewer: {
    swarm: NORMAL_SWARM,
    series: PROGRESS_NORMAL_SERIES,
    initialViewer: {
      seriesId: "invoices-table",
      captureId: "cap-invoices-table-3",
    },
  },
  "image-failed": {
    swarm: NORMAL_SWARM,
    series: PROGRESS_FAILED_SERIES,
    initialOpenSeriesId: "payment-history",
    initialSelectedBySeries: {
      "payment-history": "cap-payment-history-3",
    },
  },
  "volume-40": {
    swarm: VOLUME_SWARM,
    series: PROGRESS_VOLUME_SERIES,
    initialOpenSeriesId: null,
  },
};

export default function SwarmProgressPrototype({ state }: PrototypeProps) {
  return <ProgressScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
