import type { HomeActivityEvent } from "../types";

const QUIET_TYPE_PREFIXES = ["tool.", "config.", "hook.", "stream."] as const;
const QUIET_TYPES = new Set(["tool_call", "usage_update", "current_mode_update", "plan"]);
const LIFECYCLE_TYPE_PREFIXES = ["loop.", "session."] as const;

/**
 * Quiet events fold behind the activity feed's "quieter events" disclosure:
 * per-call tool traffic, config reads, and hook bookkeeping stay truthful
 * but never compete with lifecycle events for attention.
 */
export function isQuietActivityEvent(event: Pick<HomeActivityEvent, "type" | "outcome">): boolean {
  if (event.outcome === "failure" || event.outcome === "warning") {
    return false;
  }
  if (QUIET_TYPES.has(event.type)) {
    return true;
  }
  return QUIET_TYPE_PREFIXES.some(prefix => event.type.startsWith(prefix));
}

export type HomeActivityTone = "neutral" | "success" | "warning" | "destructive";

export function homeActivityTone(event: Pick<HomeActivityEvent, "outcome">): HomeActivityTone {
  switch (event.outcome) {
    case "success":
      return "success";
    case "warning":
      return "warning";
    case "failure":
      return "destructive";
    default:
      return "neutral";
  }
}

/** Session and Loop lifecycle events that must refresh Home aggregates immediately. */
export function isWorkLifecycleEvent(event: Pick<HomeActivityEvent, "type">): boolean {
  return LIFECYCLE_TYPE_PREFIXES.some(prefix => event.type.startsWith(prefix));
}
