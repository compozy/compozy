/**
 * What the server decides before a read: how each attempt relates to an earlier one, and what a reader
 * without access gets. A fixture states times, sessions and callers, never the relation itself.
 */
import type { Attempt, AttemptRelation, AttemptStatus } from "../model";
import type { AttemptSeed, CaseSeed, StepSeed } from "./build";
import { time } from "./events";

export interface RelatedAttempt extends AttemptSeed {
  relation?: AttemptRelation;
}
export type RelatedStep = StepSeed<RelatedAttempt>;
export type RelatedSeed = CaseSeed<RelatedAttempt>;

/** A stated refusal ranks as a failure; without the statement it stays a completed attempt. */
export const rank = (attempt: Pick<Attempt, "status" | "stated">): AttemptStatus =>
  attempt.stated?.kind === "rejected" ? "failed" : attempt.status;

const LIVE = new Set<AttemptStatus>(["queued", "running", "waiting"]);
const NOT_DONE = new Set<AttemptStatus>(["failed", "canceled", "interrupted"]);

const at = (day: string, clock: string | undefined) => Date.parse(clock ? time(day, clock) : "");

/** An ended attempt with no recorded end does not prove an overlap. */
function wasOpen(day: string, earlier: AttemptSeed, asked: number): boolean {
  return earlier.ended_at ? at(day, earlier.ended_at) > asked : LIVE.has(earlier.status);
}

function otherSignals(seed: AttemptSeed, earlier: readonly AttemptSeed[]): boolean {
  const own = new Set(seed.signal_keys);
  return (
    own.size > 0 &&
    earlier.every(item => item.signal_keys?.length && item.signal_keys.every(key => !own.has(key)))
  );
}

/** The first rule that applies wins, in the order of Part II, "How attempts of one step relate". */
function relationOf(
  day: string,
  seed: AttemptSeed,
  before: readonly AttemptSeed[]
): AttemptRelation | undefined {
  // The origin starts a check, and the pick of its proposal. A later pick compares with that pick.
  const kind = seed.cause?.kind;
  if (kind === "collected") return undefined;
  const earlier =
    kind === "picked" ? before.filter(item => item.cause?.kind !== "collected") : before;
  const last = earlier.at(-1);
  if (!last) return undefined;

  const session = seed.session && earlier.findLast(item => item.session === seed.session);
  if (session) {
    return { kind: "resumed", to: session.id, evidence: "recorded", rule: "same_session" };
  }
  const prior = earlier.find(item => item.id === seed.prior);
  if (prior) {
    return {
      kind: rank(prior) === "completed" ? "again" : "retry",
      to: prior.id,
      evidence: "recorded",
      rule: "prior_subagent",
    };
  }
  if (otherSignals(seed, earlier)) {
    const evidence = seed.signal_evidence ?? "derived";
    return { kind: "separate", to: last.id, evidence, rule: "different_signal" };
  }
  const asked = at(day, seed.started_at);
  const open = earlier.findLast(item => wasOpen(day, item, asked));
  if (open) {
    return { kind: "separate", to: open.id, evidence: "derived", rule: "overlaps_earlier" };
  }
  const status = rank(last);
  if (NOT_DONE.has(status)) {
    return { kind: "retry", to: last.id, evidence: "derived", rule: "follows_failed_attempt" };
  }
  return status === "completed"
    ? { kind: "again", to: last.id, evidence: "derived", rule: "follows_completed_attempt" }
    : undefined;
}

/** Only what a reader without access may know: that it ran, who asked for it, its status and times. */
const withheld = ({ id, status, started_at, ended_at, cause }: AttemptSeed): RelatedAttempt => ({
  id,
  title: "",
  denied: true,
  status,
  started_at,
  ended_at,
  cause,
});

/**
 * Attempts without access leave the step of their agent, because the step would name it. They form a
 * step with no agent, in the group of the step that asked for them.
 */
function deniedSteps(steps: readonly StepSeed[]): RelatedStep[] {
  const groups = new Map<string | null, RelatedAttempt[]>();
  for (const attempt of steps.flatMap(step => step.attempts)) {
    if (!attempt.denied) continue;
    const { from } = attempt.cause ?? {};
    const caller = steps.find(step => step.attempts.some(item => item.id === from && !item.denied));
    const key = caller?.attached_to ?? caller?.id ?? null;
    groups.set(key, [...(groups.get(key) ?? []), withheld(attempt)]);
  }
  return [...groups].map(([attached_to, attempts], index) => ({
    id: `no_access_${index + 1}`,
    label: "",
    accessible: false,
    attached_to,
    attempts,
  }));
}

export function relate(seed: CaseSeed): RelatedSeed {
  const steps = seed.steps.flatMap((step): RelatedStep[] => {
    const seen = step.attempts
      .filter(item => !item.denied)
      .toSorted((a, b) => at(seed.day, a.started_at) - at(seed.day, b.started_at));
    if (seen.length === 0) return [];
    const related = seen.map((item, index) => ({
      ...item,
      relation: relationOf(seed.day, item, seen.slice(0, index)),
    }));
    return [{ ...step, attempts: related }];
  });
  return { ...seed, steps: [...steps, ...deniedSteps(seed.steps)] };
}
