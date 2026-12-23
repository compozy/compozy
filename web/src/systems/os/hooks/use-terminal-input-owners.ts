import { useQueries } from "@tanstack/react-query";

import {
  getSessionDisplayTitle,
  sessionScopedDetailOptions,
  type SessionPayload,
} from "@/systems/session";
import {
  terminalInputRequestsQuery,
  terminalScope,
  type TerminalInputRequest,
} from "@/systems/terminal";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";
import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

/** The bell learns of a request first: the read that names its session follows at this pace. */
const OWNER_REFETCH_INTERVAL_MS = 1_000;

/** One terminal request in the bell. */
export interface TerminalInputAsk {
  requestId: string;
  workspaceId: string;
}

/** What the bell knows of the session behind a terminal request. */
export interface TerminalInputOwner {
  /** True until the reads end. A notice waits for it, so that it can name the session. */
  pending: boolean;
  /** Absent for a terminal that no session started. */
  sessionId?: string;
  /** `sessionId`, and the subagent session that asks when it is another one. */
  waitingSessionIds?: string[];
  title?: string;
  agentName?: string;
  /** The line on which the program waits. */
  prompt?: string;
}

const NO_SESSION: TerminalInputOwner = { pending: false };

function selectorOf(ask: TerminalInputAsk): string {
  return workspaceSelectorForScope(ownerDataScope(ask.workspaceId));
}

/** The conversation that shows the request: the topmost parent when a subagent started it. */
function sessionOf(request: TerminalInputRequest | undefined): string | undefined {
  return request?.home_session_id || request?.session_id;
}

function ownerOf(
  request: TerminalInputRequest,
  detail: { data: SessionPayload | undefined; isPending: boolean } | undefined,
  agentLabelOf: SessionAgentLabelOf,
  locale: Locale
): TerminalInputOwner {
  const prompt = request.prompt_excerpt.trim();
  const sessionId = sessionOf(request);
  // Without a session, or when it is gone, the request opens its terminal.
  if (!sessionId || !detail || (!detail.isPending && !detail.data)) {
    return { pending: false, prompt };
  }
  const asker = request.session_id;
  return {
    pending: detail.isPending,
    sessionId,
    waitingSessionIds: asker && asker !== sessionId ? [sessionId, asker] : [sessionId],
    prompt,
    ...(detail.data
      ? {
          title: getSessionDisplayTitle(detail.data, agentLabelOf, locale),
          agentName: detail.data.agent_name,
        }
      : {}),
  };
}

/**
 * The session of each terminal request in the bell. The bell item names only the terminal, so the
 * request projection of its workspace gives the session. A subagent's request belongs to the
 * conversation that started it. Nothing is read while the bell holds no terminal request.
 */
export function useTerminalInputOwners(
  asks: readonly TerminalInputAsk[],
  profile: string,
  agentLabelOf: SessionAgentLabelOf,
  locale: Locale
): (ask: TerminalInputAsk) => TerminalInputOwner {
  const workspaces = [...new Set(asks.map(selectorOf))];
  const projections = useQueries({
    queries: workspaces.map(workspace => ({
      // The bell spans every profile.
      ...terminalInputRequestsQuery(terminalScope(workspace, profile, true)),
      refetchInterval: (query: {
        state: { data?: { pending: readonly { id: string }[] } | undefined };
      }) => {
        const known = new Set(query.state.data?.pending.map(request => request.id));
        return asks.some(ask => selectorOf(ask) === workspace && !known.has(ask.requestId))
          ? OWNER_REFETCH_INTERVAL_MS
          : false;
      },
      // A desktop notification matters most while the app is hidden.
      refetchIntervalInBackground: true,
    })),
  });
  const requests = new Map(
    projections.flatMap(projection =>
      (projection.data?.pending ?? []).map(request => [request.id, request] as const)
    )
  );
  const failed = new Set(workspaces.filter((_, index) => projections[index]?.isError));

  const sessionIds = new Set<string>();
  for (const ask of asks) {
    const sessionId = sessionOf(requests.get(ask.requestId));
    if (sessionId) sessionIds.add(sessionId);
  }
  const targets = [...sessionIds];
  const details = useQueries({
    queries: targets.map(sessionId =>
      sessionScopedDetailOptions(sessionId, { all_profiles: true }, { liveTail: false })
    ),
  });
  const detailOf = new Map(targets.map((sessionId, index) => [sessionId, details[index]]));

  return ask => {
    const request = requests.get(ask.requestId);
    if (!request) return failed.has(selectorOf(ask)) ? NO_SESSION : { pending: true };
    const sessionId = sessionOf(request);
    return ownerOf(request, sessionId ? detailOf.get(sessionId) : undefined, agentLabelOf, locale);
  };
}
