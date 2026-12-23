/** The events of a case, from the same attempts and results as the rest of the fixture. */
import type { AttemptStatus, CaseEvent, CaseOutcome, LinkKind } from "../model";
import type { RelatedAttempt, RelatedSeed } from "./relations";

/** A clock on the day of the case, or a full ISO time. */
export const time = (day: string, clock: string) =>
  clock.includes("T") ? clock : `${day}T${clock}Z`;

const START_EVENT: Partial<Record<LinkKind, CaseEvent["kind"]>> = {
  picked: "picked",
  prompted: "prompted",
};

function startKind(item: RelatedAttempt): CaseEvent["kind"] {
  if (item.relation?.kind === "retry") return "retried";
  if (item.relation?.kind === "resumed") return "resumed";
  return START_EVENT[item.cause?.kind ?? "delegated"] ?? "delegated";
}

const END_EVENT: Partial<Record<AttemptStatus, CaseEvent["kind"]>> = {
  failed: "failed",
  stalled: "stalled",
  completed: "returned",
  interrupted: "interrupted",
  canceled: "canceled",
};

/** An event with its place in the list. Without a recorded time it follows its cause. */
interface PlacedEvent {
  event: CaseEvent;
  place: number;
}

/** Events that belong to no start and no end of an attempt. */
function looseEventsOf({
  day,
  steps,
  origin,
  sightings = [],
  messages = [],
}: RelatedSeed): PlacedEvent[] {
  const seen = sightings.map((sighting, index): CaseEvent => ({
    id: `e_seen_${index + 1}`,
    at: time(day, typeof sighting === "string" ? sighting : sighting.at),
    signal_key: typeof sighting === "string" ? origin.signals[0]?.key : sighting.key,
    kind: "signal_collected",
    step_id: "origin",
    evidence: "recorded",
  }));
  const sent = messages.map(({ at, attempt_id, text }, index): CaseEvent => ({
    id: `e_message_${index + 1}`,
    at: time(day, at),
    kind: "prompted",
    step_id: steps.find(step => step.attempts.some(item => item.id === attempt_id))?.id,
    attempt_id,
    summary: text,
    evidence: "recorded",
  }));
  return [...seen, ...sent].map(event => ({ event, place: Date.parse(event.at ?? "") }));
}

export function eventsOf(seed: RelatedSeed, outcomes: readonly CaseOutcome[]): CaseEvent[] {
  const events = seed.steps.flatMap(step =>
    step.attempts.flatMap((item): PlacedEvent[] => {
      const base = { step_id: step.id, attempt_id: item.id };
      const own: PlacedEvent[] = [];
      const started = Date.parse(item.started_at ? time(seed.day, item.started_at) : "");
      const push = (event: CaseEvent) =>
        own.push({ event, place: event.at ? Date.parse(event.at) : started });
      if (item.started_at && item.cause?.kind === "collected") {
        // One event for each signal that the heartbeat found, so a later return can name its own.
        for (const [index, { key, first_seen_at }] of seed.origin.signals.entries()) {
          if (Date.parse(first_seen_at) > started) continue;
          push({
            ...base,
            id: `e_${item.id}_start${index > 0 ? `_${index + 1}` : ""}`,
            at: time(seed.day, item.started_at),
            kind: "signal_collected",
            signal_key: key,
            evidence: item.cause.evidence,
          });
        }
      } else if (item.started_at) {
        push({
          ...base,
          id: `e_${item.id}_start`,
          at: time(seed.day, item.started_at),
          kind: startKind(item),
          summary: item.asked,
          evidence: item.cause?.evidence ?? "recorded",
        });
      }
      const kind = item.proposes
        ? "proposed"
        : item.stated?.kind === "rejected"
          ? "rejected"
          : END_EVENT[item.status];
      if (kind) {
        push({
          ...base,
          id: `e_${item.id}_end`,
          at: item.ended_at ? time(seed.day, item.ended_at) : undefined,
          kind,
          summary: item.error?.detail ?? item.returned,
          stated_by: item.stated?.by,
          evidence: "recorded",
        });
      }
      if (item.waiting_for) {
        push({
          ...base,
          id: `e_${item.id}_wait`,
          at: time(seed.day, item.waiting_for.since),
          kind: "waiting_operator",
          summary: item.waiting_for.title,
          evidence: "recorded",
        });
      }
      return own;
    })
  );
  const results = outcomes.flatMap((outcome, index): PlacedEvent[] =>
    outcome.at
      ? [
          {
            place: Date.parse(outcome.at),
            event: {
              id: `e_outcome_${index}`,
              at: outcome.at,
              kind: "outcome",
              step_id: "outcome",
              stated_by: outcome.stated_by,
              outcome,
              evidence: outcome.evidence,
            },
          },
        ]
      : []
  );
  return [...events, ...results, ...looseEventsOf(seed)]
    .sort((a, b) => a.place - b.place)
    .map(item => item.event);
}
