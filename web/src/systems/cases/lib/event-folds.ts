/** Runs of noise in All events. A run is one counted row that opens to every event (US-012.AC-3). */
import type { Case, CaseEvent } from "../types";
import type { NoiseType } from "./view-memory";

export interface EventItem {
  id: string;
  /** One event, or every loaded event of a run. */
  events: readonly [CaseEvent, ...CaseEvent[]];
  /** Set on a run. */
  noise?: NoiseType;
  /** Events that are not loaded can continue the run, so its count is not final. */
  continues: boolean;
}

/** Whether a side of a loaded stretch touches events that are not loaded. */
export interface OpenEnds {
  start?: boolean;
  end?: boolean;
}

/** The first event of each signal never folds. The signal says when that was, not the loaded page. */
function isRepeat({ origin }: Case, { at, signal_key }: CaseEvent): boolean {
  const signal = origin.signals.find(item => item.key === signal_key);
  return (
    signal !== undefined && at !== undefined && Date.parse(at) > Date.parse(signal.first_seen_at)
  );
}

export function foldEvents(
  data: Case,
  events: readonly CaseEvent[],
  noise: readonly NoiseType[],
  open: OpenEnds = {}
): EventItem[] {
  // A return after a confirmed fix opens a period. It is "Came back", not noise (BR-04).
  const returns = new Set(
    (data.periods ?? []).slice(1).map(period => Date.parse(period.started_at))
  );
  const noiseOf = (event: CaseEvent): NoiseType | undefined => {
    // A missing record is a problem, and a problem never folds.
    if (event.evidence === "unknown") return undefined;
    if (event.kind === "prompted") return noise.includes("messages") ? "messages" : undefined;
    if (event.kind !== "signal_collected" || !isRepeat(data, event)) return undefined;
    if (event.at && returns.has(Date.parse(event.at))) return undefined;
    return noise.includes("repeated_signals") ? "repeated_signals" : undefined;
  };
  const runs: { noise?: NoiseType; events: [CaseEvent, ...CaseEvent[]] }[] = [];
  for (const event of events) {
    const type = noiseOf(event);
    const run = runs.at(-1);
    if (type && run?.noise === type) run.events.push(event);
    else runs.push({ noise: type, events: [event] });
  }
  return runs.map((run, index) => {
    const folded = run.events.length > 1;
    const [start] = run.events;
    const touches = (open.start && index === 0) || (open.end && index === runs.length - 1);
    return {
      id: folded ? `fold-${start.id}` : start.id,
      events: run.events,
      noise: folded ? run.noise : undefined,
      continues: folded && Boolean(touches),
    };
  });
}
