import { resolveSessionTitle } from "@compozy/client-core";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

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
 * the name of its agent, as its row shows it.
 */
export function titledSessionParams({
  ref,
  session,
}: SessionTarget): SessionRouteParams & { title?: string } {
  const params = sessionParams(ref);
  const title = session.instance_summary
    ? humanizeAgentSlug(session.agent_name)
    : resolveSessionTitle(session);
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
