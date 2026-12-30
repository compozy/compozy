/** Sessions map with one place for each team. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { MapWindow, type MapScenario } from "../map-teams-shared/map-window";
import {
  AFTERNOON,
  CALM,
  COMPUTERS,
  JUST_FINISHED,
  MANY_TEAMS,
  NEEDS_YOU,
} from "../map-teams-shared/sessions";

export const meta = definePrototype({
  title: "Map",
  description: "One place for each team. Finished work and agents at rest are one place each.",
  route: "/sessions?view=map",
  states: [
    { id: "afternoon", label: "A real afternoon, 324 sessions" },
    { id: "needs-you", label: "Sessions that ask or failed stand beside the leader" },
    { id: "just-finished", label: "A team that finished 3 minutes ago" },
    { id: "calm", label: "A calm day, one team works" },
    { id: "many-teams", label: "32 teams at the same time" },
    { id: "computers", label: "Three computers" },
    { id: "city", label: "The afternoon in City" },
    { id: "islands", label: "The afternoon in Islands" },
  ],
});

const SCENARIOS: Readonly<Record<string, MapScenario>> = {
  "needs-you": { snapshot: NEEDS_YOU },
  "just-finished": { snapshot: JUST_FINISHED },
  calm: { snapshot: CALM },
  "many-teams": { snapshot: MANY_TEAMS },
  computers: { snapshot: COMPUTERS },
  city: { snapshot: AFTERNOON, styleId: "city" },
  islands: { snapshot: AFTERNOON, styleId: "islands" },
};

export default function MapTeamsPrototype({ state }: PrototypeProps) {
  return <MapWindow key={state} scenario={SCENARIOS[state] ?? { snapshot: AFTERNOON }} />;
}
