import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionGoalFeedback } from "../stores/session-store";
import type { SessionGoalSnapshot } from "../types";
import {
  SESSION_LIVE_REFETCH_INTERVAL_MS,
  SESSION_STREAM_SAFETY_REFETCH_INTERVAL_MS,
} from "./session-stream-liveness";

/**
 * A Goal of an always-on agent runs in its own session. The main chat shows it and controls it,
 * and the Goal stays visible after a new main takes over (ADR-003).
 */
export function isLinkedGoal(
  snapshot: SessionGoalSnapshot | null | undefined,
  sessionId: string | undefined
): boolean {
  const goalSession = snapshot?.goal_session_id;
  return Boolean(goalSession) && Boolean(sessionId) && goalSession !== sessionId;
}

/** The place is reserved. The worktree, the session and the run do not exist yet. */
export function isGoalStarting(snapshot: SessionGoalSnapshot | null | undefined): boolean {
  return snapshot?.link_state === "reserved";
}

/**
 * The daemon sends the change of a linked Goal to the session of the Goal, not to the main chat.
 * The run stream covers a local Goal that runs. These reads cover the other cases: a Goal that
 * starts, a Goal of another computer, and a Goal that the agent starts by itself.
 */
export function goalRefetchInterval(
  snapshot: SessionGoalSnapshot | null | undefined,
  { alwaysOn, computerId }: { alwaysOn: boolean; computerId?: ComputerId }
): number | false {
  if (!alwaysOn) return false;
  const streamed = Boolean(snapshot?.run_id) && !isRemoteComputerId(computerId);
  return snapshot?.live && !streamed
    ? SESSION_LIVE_REFETCH_INTERVAL_MS
    : SESSION_STREAM_SAFETY_REFETCH_INTERVAL_MS;
}

/** The objective that a refused `/goal` command asked for. */
export function requestedGoalObjective(command: string | undefined): string | null {
  const value = command?.trim();
  if (!value?.startsWith("/goal ")) return null;
  const rest = value.slice("/goal ".length).trim();
  if (!rest.startsWith("replace ")) return rest || null;
  const replacement = rest.slice("replace ".length).trim();
  const separator = replacement.indexOf(" ");
  if (separator < 0) return null;
  return replacement.slice(separator + 1).trim() || null;
}

const REPLACE_REASONS: ReadonlySet<string> = new Set([
  "goal_replace_required",
  "goal_replace_stale",
  "goal_request_conflict",
]);

export interface GoalReplacement {
  open: SessionGoalSnapshot;
  objective: string;
}

/**
 * The refused command of a main chat that has an open Goal. A conflict of the request key carries
 * no snapshot, so the Goal that the chat shows is the open one.
 */
export function goalReplacement(
  feedback: SessionGoalFeedback | undefined,
  current: SessionGoalSnapshot | null,
  sessionId: string
): GoalReplacement | null {
  const result = feedback?.result;
  if (!feedback?.errorVisible || !result?.reason_code) return null;
  if (!REPLACE_REASONS.has(result.reason_code)) return null;
  const objective = requestedGoalObjective(feedback.command);
  // The read is newer than the refusal when both name the same agent.
  const open = current?.live ? current : result.snapshot;
  if (!objective || !open?.live || !isLinkedGoal(open, sessionId)) return null;
  return { open, objective };
}
