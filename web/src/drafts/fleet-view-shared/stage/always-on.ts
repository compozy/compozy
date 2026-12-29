/** The words for an always-on agent, on the map and in the session panel. */
import type { FleetSession } from "../contract";

type Agent = Pick<FleetSession, "alwaysOn" | "state">;

/** The one reason that already says "paused". */
const BY_OWNER = "paused by you";

/** "Next check 15:00", "Checking now" or "Paused: daily budget reached". */
export function nextCheckWords({ alwaysOn }: Agent): string | null {
  if (!alwaysOn) return null;
  if (alwaysOn.pausedReason) {
    return alwaysOn.pausedReason === BY_OWNER
      ? "Paused by you"
      : `Paused: ${alwaysOn.pausedReason}`;
  }
  if (alwaysOn.checking) return "Checking now";
  return alwaysOn.nextCheck ? `Next check ${alwaysOn.nextCheck}` : null;
}

/** The same words, but only while the agent has nothing else to say: it rests, checks or is paused. */
export function checkWords(agent: Agent): string | null {
  const quiet = agent.state === "idle" || agent.state === "asleep" || agent.alwaysOn?.checking;
  return quiet ? nextCheckWords(agent) : null;
}

/** The state of an always-on agent that does no work, or null when the common word says it. */
export function restWord({ alwaysOn, state }: Agent): string | null {
  if (!alwaysOn || (state !== "idle" && state !== "asleep")) return null;
  return alwaysOn.pausedReason ? "Paused" : "Resting";
}
