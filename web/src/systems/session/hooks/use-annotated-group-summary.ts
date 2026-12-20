import { useLocale } from "@compozy/i18n/react";
import { createContext, use } from "react";
import { useQueries } from "@tanstack/react-query";

// Deep imports: the session-panels barrel reaches the panel blocks, which read sessions through
// this system, so a barrel edge here would close a cycle.
import { panelIcon } from "@/systems/session-panels/lib/panel-icon";
import { sessionPanelsOptions } from "@/systems/session-panels/lib/query-options";

import { annotatedGroupSummary, type AnnotatedGroupSummary } from "../lib/session-annotated-fold";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

export const AnnotatedGroupSummaryContext = createContext<
  ReadonlyMap<string, AnnotatedGroupSummary>
>(new Map());

/**
 * Only mounted group heads need panel polling, on the computer that runs each head. Adding one
 * never replaces the row tree.
 */
export function useAnnotatedGroupSummaries(sessions: readonly SessionPayload[]) {
  const locale = useLocale();

  const heads: SessionPayload[] = [];
  const queries: ReturnType<typeof sessionPanelsOptions>[] = [];
  for (const session of sessions) {
    if (
      !session.annotation ||
      session.annotation.fold ||
      !session.annotated ||
      !session.workspace_id ||
      session.archived_at
    )
      continue;
    heads.push(session);
    queries.push(
      sessionPanelsOptions({
        workspaceId: session.workspace_id,
        sessionId: session.id,
        profile: session.profile_name,
        computerId: session.computerId,
      })
    );
  }
  const panels = useQueries({ queries });
  const summaries = new Map<string, AnnotatedGroupSummary>();
  for (const [index, session] of heads.entries()) {
    const panel = panels[index]?.data?.find(
      item => item.extension === session.annotation?.namespace
    );
    if (!panel) continue;
    const summary = annotatedGroupSummary(
      session,
      {
        icon: panelIcon(panel.icon),
        count: panel.badge?.count,
      },
      locale
    );
    if (summary) summaries.set(sessionRowKeyFor(session), summary);
  }
  return summaries;
}

export function useAnnotatedGroupSummary(session: SessionPayload) {
  const locale = useLocale();

  if (!session.annotation || session.annotation.fold || !session.annotated) return null;
  return (
    use(AnnotatedGroupSummaryContext).get(sessionRowKeyFor(session)) ??
    annotatedGroupSummary(session, undefined, locale)
  );
}
