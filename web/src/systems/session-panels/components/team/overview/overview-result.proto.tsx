import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { TeamRun } from "../../../lib/team-run/types";
import {
  CANCELLED_RUN,
  DELIVERED_CLEAN_RUN,
  DELIVERED_RUN,
  NO_REPORT_RUN,
  PARTLY_RUN,
} from "../../../mocks/team-run/results";
import { FIXTURE_NAV } from "../../../mocks/team-run/host";
import { TeamScene } from "../../../mocks/team-run/team-scene";
import { OverviewResult } from "./overview-result";

export const meta = definePrototype({
  title: "Team result",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "delivered", label: "Delivered, with two checks left for you" },
    { id: "nothing-left", label: "Delivered, with nothing left for you" },
    { id: "partly", label: "Partly delivered, with work that is not merged" },
    { id: "cancelled", label: "You cancelled the swarm" },
    { id: "no-report", label: "The lead wrote only a long text" },
    { id: "another-image", label: "Another image of the result" },
    { id: "summary-open", label: "The full summary of the lead is open" },
    { id: "narrow", label: "Panel at its smallest width, 360 px" },
    { id: "wide", label: "Wide panel, 1090 px: the numbers stand beside the result" },
  ],
});

interface Preset {
  run: TeamRun;
  image?: string;
  summaryOpen?: boolean;
  width?: number;
}

const BASE: Preset = { run: DELIVERED_RUN };

const PRESETS: Record<string, Preset> = {
  delivered: BASE,
  "nothing-left": { run: DELIVERED_CLEAN_RUN },
  partly: { run: PARTLY_RUN },
  cancelled: { run: CANCELLED_RUN },
  "no-report": { run: NO_REPORT_RUN },
  "another-image": { run: DELIVERED_RUN, image: "downloads" },
  "summary-open": { run: DELIVERED_CLEAN_RUN, summaryOpen: true },
  narrow: { run: DELIVERED_RUN, width: 360 },
  wide: { run: DELIVERED_RUN, width: 1090 },
};

export default function OverviewResultPrototype({ state }: PrototypeProps) {
  const { run, image, summaryOpen, width } = PRESETS[state] ?? BASE;
  const { result } = run;
  if (!result) return null;
  return (
    <TeamScene key={state} run={run} tab="overview" width={width}>
      <OverviewResult
        defaultImage={image}
        defaultSummaryOpen={summaryOpen}
        nav={FIXTURE_NAV}
        result={result}
        run={run}
      />
    </TeamScene>
  );
}
