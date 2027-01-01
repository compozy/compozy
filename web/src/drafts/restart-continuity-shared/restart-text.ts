/** Text built from restart data. */
import type { RestartOutcome, RestartRecord } from "./model";

const COUNT_ORDER: readonly RestartOutcome[] = [
  "needs_you",
  "continued",
  "relaunched",
  "reopened",
  "ended",
];
const COUNT_PHRASE: Record<RestartOutcome, (count: number) => string> = {
  needs_you: count => `${count} ${count === 1 ? "needs" : "need"} you`,
  continued: count => `${count} continued`,
  relaunched: count => `${count} came back`,
  reopened: count => `${count} ${count === 1 ? "waits" : "wait"} as before`,
  ended: count => `${count} ended`,
};

export function countsLine(counts: RestartRecord["counts"]): string {
  const parts = COUNT_ORDER.flatMap(key => (counts[key] ? [COUNT_PHRASE[key](counts[key])] : []));
  return parts.length > 0 ? parts.join(", ") : "Nothing was running";
}

export function itemPlace({ session, project }: { session?: string; project: string }): string {
  return session ? `${session} · ${project}` : project;
}
