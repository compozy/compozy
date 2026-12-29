/** The two answers of a question. A choice brings its own words; the rest asks for permission. */
import type { FleetSession } from "../contract";

const PERMISSION = ["Allow", "Not now"] as const;

export function answersOf(session: Pick<FleetSession, "answers">): readonly [string, string] {
  return session.answers ?? PERMISSION;
}
