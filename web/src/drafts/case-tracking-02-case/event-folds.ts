/** Runs of noise in All events. A run is one counted row that opens to every event (US-012.AC-3). */
import type { Case, CaseEvent } from "../case-tracking-shared/model";
import type { Noise } from "./use-case-options";

export interface LogItem {
  id: string;
  /** One event, or every loaded event of a run. */
  events: readonly [CaseEvent, ...CaseEvent[]];
  /** Set on a run. */
  noise?: Noise;
  /** The next page can continue the run, so its count and its last time are not final. */
  continues: boolean;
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
  noise: ReadonlySet<Noise>,
  hasMore: boolean
): LogItem[] {
  // A return after a confirmed fix opens a period. It is "Came back", not noise (BR-04).
  const returns = new Set(
    (data.periods ?? []).slice(1).map(period => Date.parse(period.started_at))
  );
  const noiseOf = (event: CaseEvent): Noise | undefined => {
    // A missing record is a problem, and a problem never folds.
    if (event.evidence === "unknown") return undefined;
    if (event.kind === "prompted" && noise.has("messages")) return "messages";
    if (event.kind !== "signal_collected" || !isRepeat(data, event)) return undefined;
    if (event.at && returns.has(Date.parse(event.at))) return undefined;
    return noise.has("repeated_signals") ? "repeated_signals" : undefined;
  };
  const runs: { noise?: Noise; events: [CaseEvent, ...CaseEvent[]] }[] = [];
  for (const event of events) {
    const type = noiseOf(event);
    const run = runs.at(-1);
    if (type && run?.noise === type) run.events.push(event);
    else runs.push({ noise: type, events: [event] });
  }
  return runs.map((run, index) => {
    const folded = run.events.length > 1;
    const [start] = run.events;
    return {
      id: folded ? `fold-${start.id}` : start.id,
      events: run.events,
      noise: folded ? run.noise : undefined,
      continues: folded && hasMore && index === runs.length - 1,
    };
  });
}
