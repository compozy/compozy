import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  terminalCatalogQuery,
  terminalInputRequestsQuery,
  terminalScope,
  terminalStreamFallbackInterval,
} from "../lib/query-options";
import { sessionTerminals, type SessionTerminals } from "../lib/session-terminals";
import type { TerminalInputRequest } from "../types";
import { useTerminalCatalogLive } from "./use-terminal-catalog-live";
import { useTerminalCatalogStream } from "./use-terminal-catalog-stream";

export interface SessionTerminalsScope {
  workspaceId: string;
  /** The profile that owns the session. */
  profile: string;
  computerId?: ComputerId;
}

export interface SessionTerminalsResult extends SessionTerminals {
  /** Every open question of the session and its subagents, oldest first. */
  requests: TerminalInputRequest[];
  pending: boolean;
  error: Error | null;
}

/**
 * The terminals of one session and its subagents, with their open questions.
 *
 * The catalog stream keeps both reads current, and it is shared per scope, so each caller costs
 * no extra connection. The reads poll only while that stream is not open.
 */
export function useSessionTerminals(
  scope: SessionTerminalsScope,
  sessionId: string,
  { enabled = true }: { enabled?: boolean } = {}
): SessionTerminalsResult {
  const active = enabled && scope.workspaceId !== "" && sessionId !== "";
  const queryScope = terminalScope(scope.workspaceId, scope.profile, false, scope.computerId);
  useTerminalCatalogStream({
    workspaceId: scope.workspaceId,
    profileKey: scope.profile,
    computerId: scope.computerId,
    enabled: active,
  });
  const refetchInterval = terminalStreamFallbackInterval(useTerminalCatalogLive(queryScope));
  const catalog = useQuery({
    ...terminalCatalogQuery(queryScope),
    enabled: active,
    refetchInterval,
  });
  const input = useQuery({
    ...terminalInputRequestsQuery(queryScope),
    enabled: active,
    refetchInterval,
  });
  const model = sessionTerminals(catalog.data ?? [], input.data?.pending ?? [], sessionId);
  const owned = new Set(model.terminals.map(row => row.terminal.id));
  return {
    ...model,
    requests: (input.data?.pending ?? [])
      .filter(request => owned.has(request.terminal_id))
      .sort((left, right) => Date.parse(left.requested_at) - Date.parse(right.requested_at)),
    pending: active && catalog.isPending,
    error: catalog.error ?? input.error,
  };
}
