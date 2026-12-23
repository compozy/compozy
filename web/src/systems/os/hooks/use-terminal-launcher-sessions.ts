import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useQueries } from "@tanstack/react-query";

import { notifyUser } from "@/lib/user-feedback";
import { useProfileReadScope } from "@/systems/profiles";
import { useSessionCatalog, useSessionTitleOf } from "@/systems/session";
import {
  terminalInputRequestsQuery,
  terminalScope,
  type TerminalInfo,
  type TerminalInputRequest,
} from "@/systems/terminal";
import { ownerDataScope, workspaceSelectorForScope, type DataScope } from "@/systems/workspace";

import { terminalSessionWindow } from "../lib/terminal-launcher-terminals";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import { useOpenSessionTerminal } from "./use-open-session-terminal";
import { useOpenTarget } from "./use-open-target";
import { useOsShell } from "./use-os-shell";

/** The dock badge reads the same questions at the same pace. */
const INPUT_REQUEST_REFETCH_MS = 5_000;

export function terminalOpenTarget(terminal: TerminalInfo) {
  return {
    app: "terminal" as const,
    instanceKey: terminal.id,
    binding: ownerDataScope(terminal.workspace_id),
    route: { pathname: `/terminal/${encodeURIComponent(terminal.id)}`, search: {} },
  };
}

/**
 * What the launcher knows about its live terminals beyond the catalog: their open questions and
 * the titles of their sessions. Questions have one list per project, so only the projects that
 * have a live terminal are read.
 */
export function useTerminalLauncherContext({
  enabled,
  dataScope,
  terminals,
}: {
  enabled: boolean;
  dataScope: DataScope | null;
  terminals: readonly TerminalInfo[];
}): { requests: TerminalInputRequest[]; sessionTitles: ReadonlyMap<string, string> } {
  const profile = useProfileReadScope();
  const selectors = new Set(
    terminals.map(terminal => workspaceSelectorForScope(ownerDataScope(terminal.workspace_id)))
  );
  const questions = useQueries({
    queries: [...selectors].sort().map(selector => ({
      ...terminalInputRequestsQuery(
        terminalScope(selector, profile.destination, profile.aggregate)
      ),
      enabled,
      refetchInterval: INPUT_REQUEST_REFETCH_MS,
    })),
  });
  // The page the palette reads before a search. A session beyond it shows its project.
  const sessions = useSessionCatalog(
    dataScope,
    { limit: 100, q: "", search_fields: "title_agent" },
    enabled,
    { facets: false }
  );
  const titleOf = useSessionTitleOf({ enabled });
  return {
    requests: questions.flatMap(question => question.data?.pending ?? []),
    sessionTitles: new Map(sessions.sessions.map(session => [session.id, titleOf(session)])),
  };
}

/**
 * Goes back to a live terminal. It opens beside its session while that session is on screen, else
 * where any other item opens.
 */
export function useTerminalLauncherAttach(
  terminals: readonly TerminalInfo[]
): (terminal: TerminalInfo) => void {
  const locale = useLocale();
  const { manager, coordinator } = useOsShell();
  const openItem = useOpenTarget();
  const openSessionTerminal = useOpenSessionTerminal();
  return terminal => {
    const failure = m.shell_commands_couldnt_open_the_terminal_try_again({}, { locale });
    const state = manager.getState();
    const session = windowManagerCommandsAvailable(state)
      ? terminalSessionWindow(terminal, state)
      : undefined;
    if (session === undefined || openSessionTerminal === null) {
      openItem(terminalOpenTarget(terminal), failure);
      return;
    }
    const openBeside = async () => {
      const open = Object.values(state.windows).some(
        window => window.app === "terminal" && window.instanceKey === terminal.id
      );
      // A split opens beside the focused window. A terminal that has a window only takes the focus.
      if (!open && state.focusedId !== session.id) await coordinator.userFocus(session.id);
      const home = terminal.owner?.home_session_id;
      await openSessionTerminal({
        workspaceId: terminal.workspace_id,
        terminalId: terminal.id,
        siblingIds: terminals
          .filter(other => other.id !== terminal.id && other.owner?.home_session_id === home)
          .map(other => other.id),
      });
    };
    void openBeside().catch(() => notifyUser({ message: failure, tone: "error" }));
  };
}
