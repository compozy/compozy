import type { TraceFilter } from "@compozy/ui";
import { createStoreLogic } from "@xstate/store";

import {
  canLoadOlder,
  ENTRY_LIMIT,
  ENTRY_STEP,
  entryCount,
  holdActivity,
  holdFrame,
  holdPage,
  shownFrom,
  type HeldEntries,
} from "../lib/team-run/activity-entries";
import { keptSnapshot, pairSnapshot, type PairSnapshot } from "../lib/team-run/activity-talk";
import type { LaneTrace, LaneTraces } from "../lib/team-run/activity-trace";
import type { TeamActivityPage } from "../lib/team-run/activity-types";
import type { TeamActivity, TeamActivityView, TeamFocus } from "../lib/team-run/types";

export const REPLAY_SPEEDS = [1, 2, 4] as const;
export type ReplaySpeed = (typeof REPLAY_SPEEDS)[number];

/** Calls that the tab asks for in one lane, and for each "Load the earlier calls". */
export const CALL_STEP = 1_000;

export interface ReplayClock {
  /** The held moment. `null` follows the newest moment. */
  cursor: number | null;
  playing: boolean;
  /** Play waits until the earlier part is here. */
  waiting: boolean;
  speed: ReplaySpeed;
}

export interface TalkPairEnds {
  a: string;
  b: string;
  /** The author of the direction that the reader picked in the table. */
  from?: string;
}

interface TeamActivityContext {
  held: HeldEntries;
  /** The tab loads older entries until it holds this many. */
  target: number;
  clock: ReplayClock;
  view: TeamActivityView;
  turn: string | null;
  /** Start of the turn that another surface asked for. The tab loads back to it. */
  turnFrom: number | null;
  message: number | null;
  pair: TalkPairEnds | null;
  pairView: "bars" | "table";
  /** The reader asked for the pairs after the heaviest ones. The pages keep the order of this moment. */
  morePairs: PairSnapshot | null;
  filter: TraceFilter;
  traces: LaneTraces;
  /** Lanes of the trace that are on the screen. `null` means that the browser cannot tell. */
  shownLanes: readonly string[] | null;
  /** The calls to load in each lane, when it is more than one step. */
  callTargets: Readonly<Record<string, number>>;
  /** The last request of another surface that the tab followed. */
  focusKey: number | null;
}

export type ActivityFocus = Extract<TeamFocus, { tab: "activity" }>;

export interface TeamActivityInput {
  activity: TeamActivity;
  focus?: ActivityFocus;
}

const LIVE: ReplayClock = { cursor: null, playing: false, waiting: false, speed: 1 };

function applyFocus(context: TeamActivityContext, focus: ActivityFocus): TeamActivityContext {
  const held = focus.at !== undefined;
  return {
    ...context,
    view: focus.view ?? (focus.turn === undefined ? context.view : "timeline"),
    turn: focus.turn ?? null,
    turnFrom: focus.turnFrom ?? null,
    clock: { ...context.clock, playing: false, waiting: false, cursor: focus.at ?? null },
    target: held ? ENTRY_LIMIT : context.target,
    focusKey: focus.key,
  };
}

function start({ activity, focus }: TeamActivityInput): TeamActivityContext {
  const context: TeamActivityContext = {
    held: holdActivity(activity),
    target: ENTRY_STEP,
    clock: LIVE,
    view: "timeline",
    turn: null,
    turnFrom: null,
    message: null,
    pair: null,
    pairView: "bars",
    morePairs: null,
    filter: "all",
    traces: {},
    shownLanes: [],
    callTargets: {},
    focusKey: null,
  };
  return focus ? applyFocus(context, focus) : context;
}

/** A replay from the start begins when no older entry can come any more. */
function beginWaiting(context: TeamActivityContext): TeamActivityContext {
  if (!context.clock.waiting || canLoadOlder(context.held)) return context;
  return {
    ...context,
    clock: { ...context.clock, waiting: false, playing: true, cursor: shownFrom(context.held) },
  };
}

function hold(context: TeamActivityContext, held: HeldEntries): TeamActivityContext {
  return beginWaiting({ ...context, held, morePairs: keptSnapshot(context.morePairs, held) });
}

/** One open Activity tab: its entries, its one clock and what is selected. */
export const teamActivityLogic = createStoreLogic({
  context: start,
  on: {
    frameArrived: (context, { activity }: { activity: TeamActivity }) =>
      hold(context, holdFrame(context.held, activity)),
    pageArrived: (
      context,
      event: { page: TeamActivityPage; cursor: string; next: string | undefined }
    ) => {
      const held = holdPage(context.held, event.page, event.cursor, event.next);
      return held === context.held ? undefined : hold(context, held);
    },
    /** A page failed. The replay then begins at the oldest held entry. */
    pageFailed: context =>
      context.clock.waiting
        ? {
            ...context,
            clock: {
              ...context.clock,
              waiting: false,
              playing: true,
              cursor: shownFrom(context.held),
            },
          }
        : undefined,
    earlierRequested: context => ({
      ...context,
      target: Math.min(ENTRY_LIMIT, entryCount(context.held) + ENTRY_STEP),
    }),
    playToggled: context => {
      const { clock } = context;
      if (clock.playing || clock.waiting) {
        return { ...context, clock: { ...clock, playing: false, waiting: false } };
      }
      if (clock.cursor !== null) return { ...context, clock: { ...clock, playing: true } };
      return beginWaiting({ ...context, target: ENTRY_LIMIT, clock: { ...clock, waiting: true } });
    },
    ticked: (context, { by, end }: { by: number; end: number }) => {
      const { clock } = context;
      if (!clock.playing || clock.cursor === null) return undefined;
      const cursor = clock.cursor + by;
      // The end of the run is the newest moment, so the replay ends there.
      return {
        ...context,
        clock: cursor >= end ? { ...clock, playing: false, cursor: null } : { ...clock, cursor },
      };
    },
    seeked: (context, { at, end }: { at: number; end: number }) => ({
      ...context,
      target: at >= end ? context.target : ENTRY_LIMIT,
      clock: {
        ...context.clock,
        playing: false,
        waiting: false,
        cursor: at >= end ? null : Math.max(shownFrom(context.held), at),
      },
    }),
    liveRequested: context => ({
      ...context,
      clock: { ...context.clock, playing: false, waiting: false, cursor: null },
    }),
    speedChanged: (context, { speed }: { speed: ReplaySpeed }) => ({
      ...context,
      clock: { ...context.clock, speed },
    }),
    viewChanged: (context, { view }: { view: TeamActivityView }) => ({ ...context, view }),
    turnPicked: (context, { turn }: { turn: string | null }) => ({
      ...context,
      turn,
      turnFrom: null,
    }),
    /** The chart of the messages reads the message beside it. */
    messagePicked: (context, { message }: { message: number | null }) => ({
      ...context,
      message,
      view: message === null ? context.view : ("messages" as const),
    }),
    pairPicked: (context, { pair }: { pair: TalkPairEnds | null }) => ({ ...context, pair }),
    pairViewChanged: (context, { view }: { view: "bars" | "table" }) => ({
      ...context,
      pairView: view,
    }),
    filterChanged: (context, { filter }: { filter: TraceFilter }) => ({ ...context, filter }),
    morePairsRequested: (context, { activity }: { activity: TeamActivity }) => ({
      ...context,
      morePairs: context.morePairs ?? pairSnapshot(activity),
    }),
    lanesShown: (context, { lanes }: { lanes: readonly string[] | null }) => ({
      ...context,
      shownLanes: lanes,
    }),
    earlierCallsRequested: (context, { lanes }: { lanes: readonly string[] }) => ({
      ...context,
      callTargets: {
        ...context.callTargets,
        ...Object.fromEntries(
          lanes.map(lane => [lane, (context.callTargets[lane] ?? CALL_STEP) + CALL_STEP])
        ),
      },
    }),
    traceArrived: (context, { lane, trace }: { lane: string; trace: LaneTrace }) => ({
      ...context,
      traces: { ...context.traces, [lane]: trace },
    }),
    /** The tab shows again after a member view, and the same request must not run a second time. */
    focusRequested: (context, { focus }: { focus: ActivityFocus }) =>
      context.focusKey === focus.key ? undefined : applyFocus(context, focus),
  },
});

export type TeamActivityStore = ReturnType<typeof teamActivityLogic.createStore>;
