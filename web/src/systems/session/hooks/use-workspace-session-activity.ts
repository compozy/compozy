import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useQueries } from "@tanstack/react-query";

import { fetchSessions } from "../adapters/session-api";
import { getSessionDisplayTitle } from "../lib/session-display-title";
import { sessionKeys } from "../lib/query-keys";
import type { SessionsResponse } from "../types";
import type { WorkspacePayload } from "@/systems/workspace";

export interface WorkspaceSessionReturnTarget {
  sessionId: string;
  agentName: string;
  title: string;
}

export type WorkspaceSessionActivity =
  | { state: "loading" }
  | { state: "error"; message: string }
  | { state: "ready"; count: number; returnTarget?: WorkspaceSessionReturnTarget };

export type WorkspaceSessionActivityMap = Record<string, WorkspaceSessionActivity>;

interface WorkspaceSessionActivityResult {
  data: SessionsResponse | undefined;
  error?: unknown;
  isError?: boolean;
}

export function workspaceSessionActivityFromResults(
  workspaceIds: readonly string[],
  results: readonly WorkspaceSessionActivityResult[],
  locale: Locale = getLocale()
): WorkspaceSessionActivityMap {
  const activity: WorkspaceSessionActivityMap = {};
  workspaceIds.forEach((workspaceId, index) => {
    const result = results[index];
    if (result?.isError) {
      activity[workspaceId] = {
        state: "error",
        message:
          result.error instanceof Error
            ? result.error.message
            : m.session_actions_session_activity_is_unavailable({}, { locale }),
      };
      return;
    }
    const data = result?.data;
    if (!data) {
      activity[workspaceId] = { state: "loading" };
      return;
    }
    const count = data.page.total;

    const latest = data.sessions[0];
    activity[workspaceId] = {
      state: "ready",
      count,
      ...(latest
        ? {
            returnTarget: {
              sessionId: latest.id,
              agentName: latest.agent_name,
              title: getSessionDisplayTitle(latest, undefined, locale),
            },
          }
        : {}),
    };
  });
  return activity;
}

export function useWorkspaceSessionActivity(
  workspaces: readonly WorkspacePayload[],
  enabled = true
): WorkspaceSessionActivityMap {
  const locale = useLocale();

  const workspaceIds = workspaces.flatMap(workspace => {
    const workspaceId = workspace.id.trim();
    return workspaceId === "" ? [] : [workspaceId];
  });
  const results = useQueries({
    queries: workspaceIds.map(workspace => ({
      queryKey: sessionKeys.workspaceActivity(workspace),
      queryFn: ({ signal }: { signal: AbortSignal }) =>
        fetchSessions(
          {
            workspace_id: workspace,
            state: "active",
            type: "user",
            sort: "last_activity",
            limit: 1,
          },
          signal
        ),
      enabled: enabled && workspace !== "",
      staleTime: 5_000,
      refetchOnWindowFocus: false,
      retry: false,
    })),
  });

  return workspaceSessionActivityFromResults(workspaceIds, results, locale);
}
