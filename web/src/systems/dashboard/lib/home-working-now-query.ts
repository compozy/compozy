import type { LoopRunsFilter } from "@/systems/loops";
import type { SessionListFilters } from "@/systems/session";

/** Newest working or waiting sessions the dashboard shows. */
export const WORKING_NOW_SESSION_LIMIT = 6;

/** Newest live Loop runs the dashboard shows. */
export const WORKING_NOW_LOOP_LIMIT = 6;

/** Sessions needing operator attention surfaced in Home's Needs you list. */
export const NEEDS_YOU_SESSION_LIMIT = 20;

/** Maximum Loop attention nodes fetched per Home read (daemon page max). */
export const NEEDS_YOU_LOOP_NODE_LIMIT = 200;

/**
 * The session catalog filters by runtime badge before the page limit. The hook
 * and route preload use the same filter so they share the cached page.
 */
export function homeWorkingNowSessionFilters(): Omit<
  SessionListFilters,
  "workspace_id" | "all_workspaces"
> {
  return {
    state: "active",
    badge: "running,waiting",
    type: "user",
    sort: "last_activity",
    limit: WORKING_NOW_SESSION_LIMIT,
  };
}

/** Live Loop runs shown alongside live sessions; hook and preload share the filter. */
export function homeWorkingNowLoopFilters(): Omit<LoopRunsFilter, "profile" | "all_profiles"> {
  return {
    live: true,
    limit: WORKING_NOW_LOOP_LIMIT,
  };
}

/** Active user sessions needing operator attention, newest transition first. */
export function homeNeedsYouSessionFilters(): Omit<
  SessionListFilters,
  "workspace_id" | "all_workspaces"
> {
  return {
    state: "active",
    attention: true,
    type: "user",
    sort: "attention",
    limit: NEEDS_YOU_SESSION_LIMIT,
  };
}
