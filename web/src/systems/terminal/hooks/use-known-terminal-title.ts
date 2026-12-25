import type { ComputerId } from "@/lib/computer-scope";
import { useQuery } from "@tanstack/react-query";

import { terminalActivityQuery, terminalCatalogQuery, terminalScope } from "../lib/query-options";
import { activeTerminalCommand } from "../lib/terminal-badge";

/**
 * Live catalog title for a terminal id, when this session's profile already
 * knows that terminal. An unnamed shell may use its visible window's cached
 * command. The session never starts a separate process inspection.
 */
export function useKnownTerminalTitle(
  workspaceId: string,
  profile: string | undefined,
  terminalId: string | null,
  computerId?: ComputerId
): string | undefined {
  const enabled = Boolean(workspaceId && profile && terminalId);
  const scope = terminalScope(workspaceId, profile ?? "", false, computerId);
  const query = useQuery({
    ...terminalCatalogQuery(scope),
    enabled,
  });
  const activity = useQuery({
    ...terminalActivityQuery(scope, terminalId ?? ""),
    enabled: false,
  });
  const terminal = enabled ? query.data?.find(entry => entry.id === terminalId) : undefined;
  if (!terminal) return undefined;
  return (
    terminal.title.trim() ||
    (terminal.state === "running" && !activity.isError
      ? activeTerminalCommand(activity.data)
      : undefined)
  );
}
