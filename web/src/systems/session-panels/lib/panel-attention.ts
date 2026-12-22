import { pendingInteractions } from "@/systems/session/lib/session-pending-interactions";
import type { SessionPayload, SessionPendingInteraction } from "@/systems/session/types";

import type { PanelBoundSession } from "./panel-bound-session";

/** The ask kinds the `attention` block answers in place with the session's native controls. */
const ANSWERABLE_KINDS: ReadonlySet<string> = new Set(["clarify", "permission"]);

/** A browser sign-in has the clarification kind, but only the Browser can answer it. */
export function isBrowserSignIn(ask: SessionPendingInteraction): boolean {
  return ask.kind === "clarify" && ask.tool_id === "compozy__browser_request_login";
}

export interface PanelAttentionAsk {
  ask: SessionPendingInteraction;
  session: SessionPayload;
}

function askedAt(ask: SessionPendingInteraction): number {
  const at = Date.parse(ask.created_at);
  return Number.isFinite(at) ? at : Number.POSITIVE_INFINITY;
}

/**
 * The pending questions and approvals of the bound sessions, oldest first across sessions
 * (UT-051). An ask answered here leaves at once through `resolved`; an ask answered elsewhere
 * leaves when the session read model drops it.
 */
export function panelAttentionAsks(
  sessions: readonly PanelBoundSession[],
  resolved: ReadonlySet<string>
): PanelAttentionAsk[] {
  const asks: PanelAttentionAsk[] = [];
  for (const bound of sessions) {
    if (bound.kind !== "live") continue;
    for (const ask of pendingInteractions(bound.session)) {
      if (!ANSWERABLE_KINDS.has(ask.kind) || resolved.has(ask.interaction_id)) continue;
      asks.push({ ask, session: bound.session });
    }
  }
  return asks.sort(
    (left, right) =>
      askedAt(left.ask) - askedAt(right.ask) ||
      left.ask.interaction_id.localeCompare(right.ask.interaction_id)
  );
}

/** Each session id once, in the program's order, without blanks. */
export function uniqueSessionIds(ids: readonly string[] | undefined): string[] {
  const unique = new Set<string>();
  for (const id of ids ?? []) {
    const trimmed = id.trim();
    if (trimmed) unique.add(trimmed);
  }
  return [...unique];
}
