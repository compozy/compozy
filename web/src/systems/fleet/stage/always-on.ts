/** The words for an always-on agent on the map. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";

import type { FleetSession } from "../contract";

type Agent = Pick<FleetSession, "alwaysOn" | "state">;

/** "Next check 15:00", "Checking now" or the reason of the pause, such as "Paused by you". */
export function nextCheckWords({ alwaysOn }: Agent, locale: Locale): string | null {
  if (!alwaysOn) return null;
  const { pausedReason, checking, nextCheck } = alwaysOn;
  // The reason is a sentence of its own. A name on the map has no full stop.
  if (pausedReason) return pausedReason.replace(/\.$/, "");
  if (checking) return m.fleet_stage_checking_now({}, { locale });
  return nextCheck ? m.fleet_stage_next_check({ time: nextCheck }, { locale }) : null;
}

/** The same words for a name, but only while the agent has nothing else to say: it rests, checks or is paused. */
export function checkWords(agent: Agent, locale: Locale): string | null {
  const quiet = agent.state === "idle" || agent.state === "asleep" || agent.alwaysOn?.checking;
  const words = quiet ? nextCheckWords(agent, locale) : null;
  // The reason can have a second sentence with advice. A name has one short line, so the reason
  // stands there alone and the description of the seat keeps all of it.
  return agent.alwaysOn?.pausedReason ? (words?.replace(/[.!?]\s.*$/s, "") ?? null) : words;
}

/** The state of an always-on agent that does no work, or null when the common word says it. */
export function restWord({ alwaysOn, state }: Agent, locale: Locale): string | null {
  if (!alwaysOn || (state !== "idle" && state !== "asleep")) return null;
  return alwaysOn.pausedReason
    ? m.fleet_stage_paused({}, { locale })
    : m.fleet_stage_resting({}, { locale });
}
