/** The small mark beside a name. */
import type { StateGlyphState } from "@compozy/ui";

import { lightOf } from "../characters/light";
import type { FleetSessionState } from "../contract";
import type { SceneSeat } from "./scene";

const GLYPH: Readonly<Partial<Record<FleetSessionState, StateGlyphState>>> = {
  needs_you: "attention",
  waiting: "queued",
  done: "done",
  failed: "failed",
  idle: "idle",
  asleep: "stopped",
};

/**
 * Work is the normal case and stays silent, and so does an always-on agent at rest. Every other
 * state has a mark with its own shape.
 */
export function stateMark({ session, online }: SceneSeat): StateGlyphState | undefined {
  const rests = session.state === "idle" && lightOf(session, online) === "on";
  return rests ? undefined : GLYPH[session.state];
}
