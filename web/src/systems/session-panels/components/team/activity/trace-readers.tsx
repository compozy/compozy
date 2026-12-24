import { useLocale } from "@compozy/i18n/react";
import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

import { usePanelBlockHost } from "../../../hooks/use-panel-block-host";
import { usePanelBoundSession } from "../../../hooks/use-panel-bound-session";
import { useSessionTrace } from "../../../hooks/use-session-trace";
import type { SessionTraceRange } from "../../../lib/session-trace-options";
import { activityPeople } from "../../../lib/team-run/activity-people";
import { withCurrentMembers } from "../../../lib/team-run/activity-roster";
import {
  callCount,
  laneWithoutTrace,
  toLaneTrace,
  wantedLanes,
} from "../../../lib/team-run/activity-trace";
import { memberOf } from "../../../lib/team-run/identity";
import { traceRange } from "../../../lib/team-run/member-facts";
import type { TeamRun } from "../../../lib/team-run/types";
import { CALL_STEP, type TeamActivityStore } from "../../../stores/team-activity-store";
import type { SessionPayload } from "@/systems/session/types";

interface LaneReaderProps {
  store: TeamActivityStore;
  lane: string;
  /** The part of the session that belongs to the run. */
  range: SessionTraceRange;
  /** The calls of the lane show now. A hidden lane keeps its calls and does not read. */
  visible: boolean;
}

/** Reads the newest calls, then older pages until the lane has the calls that it asks for. */
function LaneTraceReader({
  session,
  store,
  lane,
  range,
  visible,
}: LaneReaderProps & { session: SessionPayload }) {
  const locale = useLocale();
  const target = useSelector(store, ({ context }) => context.callTargets[lane] ?? CALL_STEP);
  const read = useSessionTrace(session, { ...range, visible });
  const { trace, unavailable, error, hasOlder, loadingOlder, failedRequest, loadOlder } = read;
  // The target names the request. After a failure, only a new target asks for the page again.
  const wantsOlder = visible && hasOlder && failedRequest !== target && callCount(trace) < target;

  useEffect(() => {
    if (wantsOlder && !loadingOlder) loadOlder(target);
  }, [wantsOlder, loadingOlder, loadOlder, target]);

  useEffect(() => {
    store.trigger.traceArrived({
      lane,
      trace: toLaneTrace(
        { trace, unavailable, error, hasOlder, loadingOlder: loadingOlder || wantsOlder },
        locale
      ),
    });
  }, [store, lane, trace, unavailable, error, hasOlder, loadingOlder, wantsOlder, locale]);
  return null;
}

/** Opens the session of a lane. A session that the reader cannot open has no calls. */
function LaneReader({ sessionId, ...reader }: LaneReaderProps & { sessionId: string }) {
  const { workspaceId } = usePanelBlockHost();
  const bound = usePanelBoundSession(sessionId, workspaceId);
  const { kind } = bound;
  const { store, lane } = reader;
  useEffect(() => {
    if (kind === "live") return;
    store.trigger.traceArrived({
      lane,
      trace: laneWithoutTrace(kind === "loading" ? "loading" : "unavailable"),
    });
  }, [store, lane, kind]);
  return bound.kind === "live" ? <LaneTraceReader {...reader} session={bound.session} /> : null;
}

type ReaderContext = ReturnType<TeamActivityStore["getSnapshot"]>["context"];

const READER_KEYS = ["held", "view", "filter", "shownLanes", "turn", "traces"] as const;

/** A move of the clock changes no reader. */
function sameReaders(before: ReaderContext | undefined, next: ReaderContext): boolean {
  return before !== undefined && READER_KEYS.every(key => before[key] === next[key]);
}

export interface TraceReadersProps {
  run: TeamRun;
  store: TeamActivityStore;
}

/** One reader for each lane that showed its calls. It draws nothing. */
export function TraceReaders({ run, store }: TraceReadersProps) {
  const context = useSelector(store, snapshot => snapshot.context, sameReaders);
  const team = withCurrentMembers(run, context.held);
  const people = activityPeople(team, context.held.lanes);
  const wanted = wantedLanes({ ...context, people, spans: context.held.spans });
  return people.map(({ id, sessionId }) =>
    sessionId && (wanted.has(id) || context.traces[id]) ? (
      <LaneReader
        key={`${id} ${sessionId}`}
        lane={id}
        range={traceRange(team, memberOf(team, id))}
        sessionId={sessionId}
        store={store}
        visible={wanted.has(id)}
      />
    ) : null
  );
}
