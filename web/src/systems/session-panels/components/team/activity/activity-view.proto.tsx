import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";

import type { TeamRun } from "../../../lib/team-run/types";
import {
  activityScene,
  NO_MORE_PAIRS,
  type ActivitySetup,
} from "../../../mocks/team-run/activity-scene";
import { FIXTURE_NAV } from "../../../mocks/team-run/host";
import { DELIVERED_RUN } from "../../../mocks/team-run/results";
import {
  MANY_RUN,
  STARTING_RUN,
  STOPPED_RUN,
  VOLUME_RUN,
  WORKING_RUN,
} from "../../../mocks/team-run/runs";
import { TeamScene } from "../../../mocks/team-run/team-scene";
import { ActivityView } from "./activity-view";

export const meta = definePrototype({
  title: "Team activity",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "timeline", label: "Timeline: who did what, and which message moved it" },
    { id: "turn", label: "A turn open: its tool calls and messages" },
    { id: "replay", label: "The replay plays the run from the start" },
    { id: "moment", label: "You hold an earlier moment" },
    { id: "trace", label: "Trace: every turn and tool call" },
    { id: "trace-errors", label: "Trace: only the errors" },
    { id: "trace-loading", label: "Trace: the calls of the turns load" },
    { id: "turn-unavailable", label: "A turn open: its details are not available" },
    { id: "turn-no-result", label: "A turn open: a call without a recorded result" },
    { id: "turn-background", label: "A turn open: a call that continues in the background" },
    { id: "map", label: "Map: who talks to whom" },
    { id: "map-pair", label: "Map: the messages of one pair" },
    { id: "map-table", label: "Map: the same pairs as a table" },
    { id: "messages", label: "Messages in order" },
    { id: "tokens", label: "Tokens: where they went" },
    { id: "tokens-missing", label: "Tokens: one member reported no usage" },
    { id: "stopped", label: "A member stopped" },
    { id: "sent", label: "Only the entries of the program: unnamed turns, a stop and a question" },
    { id: "sent-tokens", label: "Tokens: a part that no turn reported" },
    { id: "finished", label: "The full run after the swarm ended" },
    { id: "volume", label: "26 members" },
    { id: "volume-replay", label: "26 members: the replay plays" },
    { id: "starting", label: "No turn yet" },
    { id: "earlier-part", label: "The run began before the loaded part" },
    { id: "earlier-loading", label: "The earlier part loads" },
    { id: "earlier-failed", label: "The earlier part did not load" },
    { id: "later-start", label: "The replay starts later than the run" },
    { id: "narrow", label: "Panel at its smallest width, 360 px" },
    { id: "narrow-turn", label: "360 px: a turn open" },
    { id: "wide", label: "Wide panel, 1090 px: the moment stands beside the chart" },
    { id: "wide-turn", label: "Wide panel: the open turn stands beside the trace" },
    { id: "wide-map", label: "Wide panel: the pairs stand beside the map" },
    { id: "wide-messages", label: "Wide panel: the open message stands beside the ladder" },
    { id: "wide-tokens", label: "Wide panel: the ranking stands beside the tokens" },
  ],
});

interface Preset extends ActivitySetup {
  run?: TeamRun;
  width?: number;
}

const FIRST_VERSION = "s1-stream:0";
const FIX = "s1-stream:1";
const WIDE = 1090;
const NARROW = 360;

const PRESETS: Record<string, Preset> = {
  timeline: {},
  turn: { turn: FIX },
  replay: { minute: 0, playing: true },
  moment: { minute: 111 },
  trace: { view: "trace" },
  "trace-errors": { view: "trace", errorsOnly: true },
  "trace-loading": { view: "trace", calls: "loading" },
  "turn-unavailable": { turn: FIX, calls: "unavailable" },
  "turn-no-result": { turn: FIRST_VERSION, calls: "no-result" },
  "turn-background": { turn: FIRST_VERSION, calls: "background" },
  map: { view: "map" },
  "map-pair": { view: "map", pair: { a: "review-fable", b: "s1-stream" } },
  "map-table": { view: "map", table: true },
  messages: { view: "messages" },
  tokens: { view: "tokens" },
  "tokens-missing": { view: "tokens", run: DELIVERED_RUN },
  stopped: { run: STOPPED_RUN },
  sent: { run: MANY_RUN, sent: true },
  "sent-tokens": { view: "tokens", run: MANY_RUN, sent: true },
  finished: { run: DELIVERED_RUN },
  volume: { run: VOLUME_RUN },
  "volume-replay": { run: VOLUME_RUN, minute: 0, playing: true },
  starting: { run: STARTING_RUN },
  "earlier-part": { loadedFrom: 100, earlier: "ready" },
  "earlier-loading": { loadedFrom: 100, earlier: "loading" },
  "earlier-failed": { loadedFrom: 100, earlier: "failed" },
  "later-start": { loadedFrom: 100, earlier: "limit", minute: 100 },
  narrow: { width: NARROW },
  "narrow-turn": { width: NARROW, turn: FIX },
  wide: { width: WIDE },
  "wide-turn": { view: "trace", turn: FIX, width: WIDE },
  "wide-map": { view: "map", width: WIDE },
  "wide-messages": { view: "messages", message: 126, width: WIDE },
  "wide-tokens": { view: "tokens", width: WIDE },
};

/** Questions that the sessions of the run have for the operator. Overview shows the same ones. */
const ASKS = new Map<TeamRun, number>([
  [WORKING_RUN, 1],
  [VOLUME_RUN, 1],
  [MANY_RUN, 2],
]);

function withBadge(run: TeamRun, asks: number): TeamRun {
  const badge = asks + run.attention.length || undefined;
  return {
    ...run,
    tabs: run.tabs.map(tab => (tab.id === "overview" ? { ...tab, badge } : tab)),
  };
}

function Scene({ preset }: { preset: Preset }) {
  const { run = WORKING_RUN, width, ...setup } = preset;
  const [scene] = useState(() => activityScene(run, setup));
  return (
    <TeamScene run={withBadge(scene.run, ASKS.get(run) ?? 0)} tab="activity" width={width}>
      <ActivityView
        {...scene}
        morePairs={NO_MORE_PAIRS}
        nav={FIXTURE_NAV}
        now={scene.activity.timeline.to}
      />
    </TeamScene>
  );
}

export default function ActivityPrototype({ state }: PrototypeProps) {
  return <Scene key={state} preset={PRESETS[state] ?? {}} />;
}
