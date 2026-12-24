/** One situation of the Activity tab: a run, its loaded part, its calls and what is selected. */
import type { ActivityPages } from "../../hooks/use-activity-pages";
import type { ActivityPairs } from "../../hooks/use-activity-pairs";
import { laneWithoutTrace, toLaneTrace, type LaneTrace } from "../../lib/team-run/activity-trace";
import type { SessionTrace, SessionTraceCall } from "../../lib/session-trace";
import type { TeamActivity, TeamActivityView, TeamRun } from "../../lib/team-run/types";
import { teamActivityLogic, type TeamActivityStore } from "../../stores/team-activity-store";
import { withActivity } from "./activity";
import { MINUTE } from "./members";
import { memberTrace } from "./traces";

const ignore = () => undefined;

export const NO_MORE_PAIRS: ActivityPairs = {
  pairs: [],
  more: false,
  loading: false,
  failed: false,
  loadMore: ignore,
  retry: ignore,
};

export interface ActivitySetup {
  view?: TeamActivityView;
  turn?: string;
  /** Minutes from the start of the run to the held moment. */
  minute?: number;
  playing?: boolean;
  errorsOnly?: boolean;
  pair?: { a: string; b: string };
  table?: boolean;
  message?: number;
  /** The calls of each lane. `loading` and `unavailable` replace the calls of all lanes. */
  calls?: "loading" | "unavailable" | "no-result" | "background";
  /** The loaded part starts this many minutes after the run. */
  loadedFrom?: number;
  earlier?: "ready" | "loading" | "failed" | "limit";
  /** Only what the program sends: turns without a name, no open stop and no open question. */
  sent?: boolean;
}

/** The turn of `s1-stream` that the states of a single call use. */
const CALL_TURN = "s1-stream:0";

/** Changes the last command of the turn, for the results that most runs do not have. */
function patchLastCommand(trace: SessionTrace, patch: Partial<SessionTraceCall>): SessionTrace {
  return {
    turns: trace.turns.map(turn => {
      if (turn.turn_id !== CALL_TURN) return turn;
      const last = turn.calls.findLastIndex(call => call.kind === "run");
      return {
        ...turn,
        calls: turn.calls.map((call, index) => (index === last ? { ...call, ...patch } : call)),
      };
    }),
  };
}

function traceOf(run: TeamRun, lane: string, calls: ActivitySetup["calls"]): LaneTrace {
  if (calls === "loading" || calls === "unavailable") return laneWithoutTrace(calls);
  const complete = memberTrace(run, lane);
  const patched =
    calls === undefined
      ? complete
      : patchLastCommand(
          complete,
          calls === "background"
            ? { status: "background" }
            : { status: "unknown", ended_at: undefined }
        );
  return toLaneTrace(
    { trace: patched, unavailable: false, error: false, hasOlder: false, loadingOlder: false },
    "en"
  );
}

/** The entries as the program sends them. The tab adds the names, the stops and the questions. */
function sentEntries(activity: TeamActivity): TeamActivity {
  const { spans } = activity.timeline;
  const stopped = new Map(
    spans.flatMap(span => (span.kind === "failed" ? [[span.member, span.from] as const] : []))
  );
  const sent = spans.flatMap(span => {
    if (span.kind === "wait") return [{ ...span, from: span.from - 4 * MINUTE }];
    if (span.kind !== "work") return [];
    const failed = span.to !== null && stopped.get(span.member) === span.to;
    return [{ ...span, label: undefined, failed: failed || undefined }];
  });
  const tokens = activity.tokens.flatMap(row => {
    if (row.tokens === undefined) return [row];
    const rest = Math.round(row.tokens / 8);
    return [
      { ...row, tokens: row.tokens - rest },
      { ...row, model: undefined, tokens: rest, unassigned: true },
    ];
  });
  return { ...activity, tokens, timeline: { ...activity.timeline, spans: sent } };
}

/** The part of the run that the program sent, when older entries are still on its side. */
function loadedPart(activity: TeamActivity, minute: number | undefined): TeamActivity {
  if (minute === undefined) return activity;
  const { timeline } = activity;
  const from = timeline.from + minute * MINUTE;
  return {
    ...activity,
    part: "activity:sw_browser",
    next: "older",
    timeline: {
      ...timeline,
      from,
      spans: timeline.spans.filter(span => span.to === null || span.to > from),
      marks: timeline.marks.filter(mark => mark.at >= from),
    },
  };
}

export interface ActivityScene {
  run: TeamRun;
  activity: TeamActivity;
  store: TeamActivityStore;
  pages: ActivityPages;
}

export function activityScene(source: TeamRun, setup: ActivitySetup = {}): ActivityScene {
  const complete = withActivity(source);
  const start = complete.activity.timeline.from;
  const entries = setup.sent ? sentEntries(complete.activity) : complete.activity;
  const activity = loadedPart(entries, setup.loadedFrom);
  const store = teamActivityLogic.createStore({
    activity,
    focus: {
      tab: "activity",
      key: 1,
      view: setup.view ?? "timeline",
      turn: setup.turn,
      at: setup.minute === undefined ? undefined : start + setup.minute * MINUTE,
    },
  });
  for (const { name } of complete.members) {
    store.trigger.traceArrived({ lane: name, trace: traceOf(complete, name, setup.calls) });
  }
  if (setup.errorsOnly) store.trigger.filterChanged({ filter: "errors" });
  if (setup.pair) store.trigger.pairPicked({ pair: setup.pair });
  if (setup.table) store.trigger.pairViewChanged({ view: "table" });
  if (setup.message !== undefined) store.trigger.messagePicked({ message: setup.message });
  if (setup.playing) store.trigger.playToggled();
  return {
    run: { ...complete, activity },
    activity,
    store,
    pages: {
      startsAt: setup.loadedFrom === undefined ? undefined : activity.timeline.from,
      canLoad: setup.earlier !== "limit",
      loading: setup.earlier === "loading",
      failed: setup.earlier === "failed",
      loadEarlier: ignore,
      retry: ignore,
    },
  };
}
