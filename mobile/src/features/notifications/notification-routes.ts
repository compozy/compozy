import type { Href } from "expo-router";

import type { NotificationTarget, VisibleSession } from "@/data/notifications";

/** The transcript screen of S5. Its parameters are the parts of a `SessionRef`. */
const SESSION_PATH = "/session";
/** The card screen of S6. */
export const REQUEST_PATH = "/needs-you/request";

/** These screens show before the app knows its account, or while it is not usable. */
const START_PATHS = new Set(["/", "/sign-in", "/paywall"]);

export function isStartPath(pathname: string): boolean {
  return START_PATHS.has(pathname);
}

/** A tap on a group of notifications opens a list. A tap on one notification opens its item. */
export function opensList(target: NotificationTarget): boolean {
  return target.kind === "needs_you_list" || target.kind === "finished_list";
}

/** Where a tap goes: the exact card, the transcript of a finished turn (US-020.AC-2), or a list. */
export function notificationRoute(target: NotificationTarget): Href {
  if (target.kind === "needs_you_list") return "/needs-you";
  if (target.kind === "finished_list") return "/sessions";
  const params = {
    computer: target.computerId,
    workspace: target.workspaceId,
    session: target.sessionId,
  };
  if (target.kind === "finished" || target.kind === "reminder")
    return { pathname: SESSION_PATH, params } as Href;
  return { pathname: REQUEST_PATH, params: { ...params, request: target.requestId } } as Href;
}

/** The session on the screen, from the current route. */
export function visibleSession(
  pathname: string,
  params: { computer?: string | string[]; session?: string | string[] }
): VisibleSession | null {
  const { computer, session } = params;
  if (pathname !== SESSION_PATH) return null;
  if (typeof computer !== "string" || typeof session !== "string") return null;
  return { computerId: computer, sessionId: session };
}
