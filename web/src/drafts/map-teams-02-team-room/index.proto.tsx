/** The inside of one team, and the rooms of finished work and of agents at rest. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { MapWindow, type MapScenario } from "../map-teams-shared/map-window";
import { AFTERNOON, FINISHED_LATER, NEEDS_YOU, NESTED_TEAM } from "../map-teams-shared/sessions";

export const meta = definePrototype({
  title: "Team room",
  description: "A press on a team opens its room. Escape goes one step back.",
  route: "/sessions?view=map",
  states: [
    { id: "team", label: "A team of 28 sessions" },
    { id: "nested", label: "A team inside the team" },
    { id: "needs-you", label: "Two sessions ask in this room, one outside" },
    { id: "session-open", label: "A session open beside the room" },
    { id: "asks-session-open", label: "A session that asks, open beside the room" },
    { id: "always-on", label: "An always-on agent with 84 sessions" },
    { id: "finished", label: "Finished work" },
    { id: "finished-later", label: "Finished work with the team that ended last" },
    { id: "resting", label: "Agents at rest" },
    { id: "city", label: "The team in City" },
    { id: "city-session-open", label: "A session open beside the team in City" },
    { id: "islands", label: "The team in Islands" },
    { id: "islands-session-open", label: "A session open beside the team in Islands" },
  ],
});

const TEAM: MapScenario = { snapshot: AFTERNOON, room: { kind: "team", sessionId: "batch" } };

const SCENARIOS: Readonly<Record<string, MapScenario>> = {
  nested: { snapshot: AFTERNOON, room: { kind: "team", sessionId: NESTED_TEAM } },
  "needs-you": { ...TEAM, snapshot: NEEDS_YOU },
  "session-open": { ...TEAM, sessionId: "batch-0" },
  "asks-session-open": { ...TEAM, snapshot: NEEDS_YOU, sessionId: "batch-0" },
  "always-on": { snapshot: AFTERNOON, room: { kind: "team", sessionId: "maestro" } },
  finished: { snapshot: AFTERNOON, room: { kind: "finished", computerId: "local" } },
  "finished-later": {
    snapshot: FINISHED_LATER,
    room: { kind: "finished", computerId: "local" },
  },
  resting: { snapshot: AFTERNOON, room: { kind: "resting", computerId: "local" } },
  city: { ...TEAM, styleId: "city" },
  "city-session-open": { ...TEAM, styleId: "city", sessionId: "batch-0" },
  islands: { ...TEAM, styleId: "islands" },
  "islands-session-open": { ...TEAM, styleId: "islands", sessionId: "batch-0" },
};

export default function MapTeamRoomPrototype({ state }: PrototypeProps) {
  return <MapWindow key={state} scenario={SCENARIOS[state] ?? TEAM} />;
}
