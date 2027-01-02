import { resolveSessionTitle } from "@compozy/client-core";

import type { SessionRef } from "@/data/sessions";

import type { SessionAction } from "./session-menu";
import type { ListedSession } from "./session-threads";

/** What a verb needs: the session, and where it is. A row of the list is one. */
export type SessionTarget = Pick<ListedSession, "ref" | "session">;

/** The parameters of `/session` and of the session sheets. */
export interface SessionRouteParams extends Record<string, string> {
  computer: string;
  workspace: string;
  session: string;
}

/** `agent` names the always-on agent of the session. It takes the place of `title`. */
export type TitledRouteParams = SessionRouteParams & { title?: string; agent?: string };

export const sessionParams = (ref: SessionRef): SessionRouteParams => ({
  computer: ref.computerId,
  workspace: ref.workspaceId,
  session: ref.sessionId,
});

export const sessionRefOf = (params: SessionRouteParams): SessionRef => ({
  computerId: params.computer,
  workspaceId: params.workspace,
  sessionId: params.session,
});

/**
 * The parameters with the title that the session has, for the screen before it loads. A session
 * without one sends none, because the words for it follow the language. An always-on session sends
 * its agent, whose name the next screen reads as the row does.
 */
export function titledSessionParams({ ref, session }: SessionTarget): TitledRouteParams {
  const params = sessionParams(ref);
  if (session.instance_summary) return { ...params, agent: session.agent_name };
  const title = resolveSessionTitle(session);
  return title ? { ...params, title } : params;
}

/** The verbs that ask something first, each in its own sheet. */
export type SheetVerb = "rename" | "labels" | "later";

const SHEET_VERBS: ReadonlySet<SessionAction> = new Set<SheetVerb>(["rename", "labels", "later"]);

export const isSheetVerb = (action: SessionAction): action is SheetVerb => SHEET_VERBS.has(action);

export function sessionSheetHref(verb: SheetVerb, target: SessionTarget) {
  if (verb === "rename") {
    return {
      pathname: "/session-rename",
      params: { ...sessionParams(target.ref), name: target.session.name?.trim() ?? "" },
    } as const;
  }
  return {
    pathname: verb === "later" ? "/session-later" : "/session-labels",
    params: titledSessionParams(target),
  } as const;
}
