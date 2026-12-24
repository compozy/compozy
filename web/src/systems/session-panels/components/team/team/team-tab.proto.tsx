import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { TeamRun } from "../../../lib/team-run/types";
import { FIXTURE_NAV } from "../../../mocks/team-run/host";
import { MINUTE, TEAM_NOW } from "../../../mocks/team-run/members";
import { DELIVERED_RUN } from "../../../mocks/team-run/results";
import { STARTING_RUN, WORKING_RUN } from "../../../mocks/team-run/runs";
import { HELPERS_RUN } from "../../../mocks/team-run/helpers-run";
import { TeamScene } from "../../../mocks/team-run/team-scene";
import { TeamTab, type TeamLayout } from "./team-tab";

export const meta = definePrototype({
  title: "Team",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "working", label: "The lead, its groups, and every active member as a card" },
    { id: "timeline", label: "The same team on one clock" },
    { id: "replay", label: "You look back at an earlier moment" },
    { id: "starting", label: "No members yet" },
    { id: "volume", label: "26 members, and three of them are helpers" },
    { id: "finished", label: "The full run after the swarm ended" },
    { id: "narrow", label: "Panel at its smallest width, 360 px" },
    { id: "wide", label: "Wide panel, 1090 px: cards in more columns, waits beside them" },
  ],
});

interface Preset {
  run: TeamRun;
  layout?: TeamLayout;
  /** Minute of the run. */
  minute?: number;
  width?: number;
}

const BASE: Preset = { run: WORKING_RUN };

const PRESETS: Record<string, Preset> = {
  working: BASE,
  timeline: { ...BASE, layout: "timeline" },
  replay: { ...BASE, layout: "timeline", minute: 111 },
  starting: { run: STARTING_RUN },
  volume: { run: HELPERS_RUN },
  finished: { run: DELIVERED_RUN },
  narrow: { ...BASE, width: 360 },
  wide: { ...BASE, width: 1090 },
};

export default function TeamTabPrototype({ state }: PrototypeProps) {
  const { run, layout, minute, width } = PRESETS[state] ?? BASE;
  return (
    <TeamScene key={state} run={run} tab="members" width={width}>
      <TeamTab
        defaultLayout={layout}
        defaultMoment={minute === undefined ? undefined : (run.startedAt ?? 0) + minute * MINUTE}
        nav={FIXTURE_NAV}
        now={run.endedAt ?? TEAM_NOW}
        run={run}
      />
    </TeamScene>
  );
}
