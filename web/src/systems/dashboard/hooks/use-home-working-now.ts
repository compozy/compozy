import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLoopRunsList, type LoopRunRecord } from "@/systems/loops";
import { sessionBadgeSignal, useSessions, type SessionPayload } from "@/systems/session";
import { ownerDataScope, windowBindingValue, workspaceBadgeIdentity } from "@/systems/workspace";

import type { HomeScope } from "../lib/home-scope";
import {
  homeWorkingNowLoopFilters,
  homeWorkingNowSessionFilters,
} from "../lib/home-working-now-query";
import type { HomeRunCardModel, HomeWorkingNowModel, HomeWorkingNowStatus } from "../types";
import { elapsedSecondsSince } from "./use-elapsed-ticker";

const NO_NAMES: ReadonlyMap<string, string> = new Map();

/**
 * Reads live sessions and live Loop runs only after workspace scope has settled.
 * Totals come from each source's exact server aggregate (`page.total` and
 * `aggregates.live`), never from a bounded page length. Under All projects each
 * card names its project (from `workspaceNames`).
 */
export function useHomeWorkingNow(
  scope: HomeScope,
  enabled: boolean,
  workspaceNames: ReadonlyMap<string, string> = NO_NAMES
): HomeWorkingNowModel {
  const locale = useLocale();

  const projectOf =
    scope.dataScope.kind === "all"
      ? (workspaceId: string | undefined) => ({
          project: {
            badge: workspaceBadgeIdentity(workspaceId, workspaceNames, locale),
            binding: windowBindingValue(ownerDataScope(workspaceId)),
          },
        })
      : () => ({});

  const sessionsQuery = useSessions(scope.workspaceParam || null, {
    enabled,
    filters: homeWorkingNowSessionFilters(),
  });
  const loopRunsQuery = useLoopRunsList(scope.loopTarget, homeWorkingNowLoopFilters(), enabled);

  const sessionsAtMs = sessionsQuery.dataUpdatedAt;
  const loopsAtMs = loopRunsQuery.dataUpdatedAt;

  const sessionRows = sessionsQuery.data ?? [];
  const sessions: HomeRunCardModel[] = sessionRows.map(session => ({
    ...workingSessionCard(session, sessionsAtMs, locale),
    ...projectOf(session.workspace_id),
  }));

  const loopRows = loopRunsQuery.data?.runs ?? [];
  const loops: HomeRunCardModel[] = loopRows.map(run => ({
    ...workingLoopCard(run, loopsAtMs, locale),
    ...projectOf(run.workspace_id),
  }));

  const cards = [...sessions, ...loops];
  const sessionCount = sessionsQuery.isError
    ? 0
    : typeof sessionsQuery.total === "number"
      ? sessionsQuery.total
      : sessions.length;
  const loopCount = loopRunsQuery.isError
    ? 0
    : (loopRunsQuery.data?.aggregates?.live ?? loops.length);

  const anyLoading = sessionsQuery.isLoading || loopRunsQuery.isLoading;
  const anyError = sessionsQuery.isError || loopRunsQuery.isError;
  const errorMessage = anyError
    ? firstErrorMessage(sessionsQuery.error, loopRunsQuery.error)
    : null;

  return {
    sessions,
    loops,
    cards,
    total: sessionCount + loopCount,
    sessionCount,
    loopCount,
    sessionsKnown: !sessionsQuery.isError,
    loopsKnown: !loopRunsQuery.isError,
    status: deriveWorkingNowStatus(cards.length > 0, anyLoading, anyError),
    errorMessage,
    retry: () => {
      void sessionsQuery.refetch();
      void loopRunsQuery.refetch();
    },
  };
}

/** Keeps loaded cards visible as partial and avoids flashing an error while empty reads settle. */
function deriveWorkingNowStatus(
  hasCards: boolean,
  anyLoading: boolean,
  anyError: boolean
): HomeWorkingNowStatus {
  if (hasCards) {
    return anyError ? "partial" : "ready";
  }
  if (anyLoading) {
    return "loading";
  }
  return anyError ? "error" : "ready";
}

function firstErrorMessage(...errors: unknown[]): string | null {
  for (const error of errors) {
    if (error instanceof Error && error.message.trim()) {
      return error.message;
    }
  }
  return null;
}

function workingSessionCard(
  session: SessionPayload,
  sessionsAtMs: number,
  locale: Locale = getLocale()
): HomeRunCardModel {
  const activity = session.activity;
  return {
    key: `session:${session.id}`,
    kind: "session",
    agentName: session.agent_name,
    agentScope: { workspace: session.workspace_id || null, profile: session.profile_name },
    title: session.name?.trim() ? session.name : session.agent_name,
    subtitle:
      session.badge === "waiting"
        ? sessionBadgeSignal(session.badge, session.waiting_on, locale).displayLabel
        : activity?.current_tool?.trim()
          ? m.dashboard_running_current_tool({ current_tool: activity.current_tool }, { locale })
          : m.dashboard_working_on_the_current_turn({}, { locale }),
    elapsedBaseSeconds: elapsedSecondsSince(
      Math.floor(sessionsAtMs / 1000),
      activity?.turn_started_at ?? session.created_at ?? ""
    ),
    baseAtMs: sessionsAtMs,
    sessionLink: { agentName: session.agent_name, sessionId: session.id },
  };
}

function loopRunLeadLabel(run: LoopRunRecord, locale: Locale = getLocale()): string {
  switch (run.status) {
    case "needs-approval":
      return m.dashboard_waiting_on_you({}, { locale });
    case "paused":
      return m.dashboard_paused({}, { locale });
    case "watching":
      return m.dashboard_watching({}, { locale });
    case "queued":
      return m.dashboard_queued({}, { locale });
    default: {
      const round = run.progress.round || run.generation || 1;
      return m.dashboard_round_round({ round }, { locale });
    }
  }
}

function workingLoopCard(
  run: LoopRunRecord,
  fetchedAtMs: number,
  locale: Locale = getLocale()
): HomeRunCardModel {
  const stepsDone = run.progress.steps_done;
  const stepsTotal = run.progress.steps_total;
  const lead = loopRunLeadLabel(run, locale);
  const subtitle =
    stepsTotal > 0
      ? m.dashboard_lead_steps_done_of_steps_total_steps(
          {
            lead,
            steps_done: stepsDone,
            steps_total: stepsTotal,
          },
          { locale }
        )
      : lead;
  const loopStatus: "running" | "waiting" =
    run.status === "needs-approval" || run.status === "paused" || run.status === "watching"
      ? "waiting"
      : "running";

  return {
    key: `loop:${run.id}`,
    kind: "loop_run",
    agentName: "",
    title: run.loop_name,
    subtitle,
    elapsedBaseSeconds: elapsedSecondsSince(
      Math.floor(fetchedAtMs / 1000),
      run.started_at || run.created_at || ""
    ),
    baseAtMs: fetchedAtMs,
    loopRunLink: { runId: run.id, workspaceId: run.workspace_id || undefined },
    loopStatus,
    stepsDone,
    stepsTotal,
  };
}
