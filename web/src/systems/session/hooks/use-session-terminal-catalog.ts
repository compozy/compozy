import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import {
  terminalCatalogQuery,
  terminalScope,
  useSessionTerminals,
  useTerminalCatalogStream,
  type SessionTerminal,
  type TerminalInfo,
} from "@/systems/terminal/parts";

export interface SessionTerminalRowState {
  catalog?: TerminalInfo;
  /** The terminal's state and its open question, when the catalog names its session. */
  row?: SessionTerminal;
  /** The other terminals of the session, in the order of the session's list. */
  siblingIds: readonly string[];
}

/**
 * The catalog row for a supervised terminal in a known session scope.
 *
 * Subscribes to that workspace + session profile only — never the Terminal
 * app's all-profiles aggregate. The stream hook refcounts per query client, so
 * many transcript blocks share one EventSource with the window that already
 * holds the same cache. Only a live terminal that has an owner can wait for the
 * operator, so a finished row reads no questions.
 */
export function useSessionTerminalRow(
  terminalId: string,
  scope: { workspaceId: string; profile: string; computerId?: ComputerId },
  sessionId: string
): SessionTerminalRowState {
  useTerminalCatalogStream({
    workspaceId: scope.workspaceId,
    profileKey: scope.profile,
    computerId: scope.computerId,
    allProfiles: false,
  });
  const catalog = useQuery(
    terminalCatalogQuery(terminalScope(scope.workspaceId, scope.profile, false, scope.computerId))
  ).data?.find(terminal => terminal.id === terminalId);
  const { terminals } = useSessionTerminals(scope, sessionId, {
    enabled: catalog?.state === "running" && catalog.owner !== undefined,
  });
  return {
    catalog,
    row: terminals.find(({ terminal }) => terminal.id === terminalId),
    siblingIds: terminals.flatMap(({ terminal }) =>
      terminal.id === terminalId ? [] : [terminal.id]
    ),
  };
}
