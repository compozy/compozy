import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState } from "react";

import { useProfileReadScopeParams } from "@/systems/profiles";
import {
  terminalCatalogQuery,
  terminalScope,
  useSessionTerminals,
  type SessionTerminal,
} from "@/systems/terminal/parts";

import type { SessionTerminalScope } from "../lib/session-terminal-stop";
import {
  listedSessionTerminals,
  sessionTerminalAvailability,
  sessionTerminalSummary,
  sessionTerminalToToggle,
} from "../lib/session-terminal-summary";
import {
  subscribeSessionTerminalToggle,
  type SessionTerminalToggleTarget,
} from "../lib/session-terminal-toggle-request";
import { useSessionTerminalControls } from "./use-session-terminal-controls";
import { useSessionTerminalWindows, useShownTerminals } from "./use-session-terminal-windows";
import { useSubagentRoster } from "./use-subagent-roster";

export interface SessionTerminalProps {
  scope: SessionTerminalScope;
  sessionId: string;
  /** The managed worktree that the session works in. Without one, the project root. */
  worktreeId?: string | null;
  readOnly: boolean;
}

/** Names the subagent that opened a terminal. The session's own terminals need no name. */
function useTerminalAgentName(workspaceId: string, sessionId: string) {
  const locale = useLocale();
  const roster = useSubagentRoster(workspaceId, sessionId);
  return ({ terminal: { owner } }: SessionTerminal): string | undefined => {
    if (!owner || owner.session_id === sessionId) return undefined;
    const subagent = roster.rows.find(row => row.child_session_id === owner.session_id);
    return subagent?.title.trim() || m.session_work_terminal_subagent({}, { locale });
  };
}

/** Answers the requests to this session window, and to the terminals that it shows. */
function useTerminalToggleShortcut(
  windowId: string,
  { toggle, showList, holds }: SessionTerminalToggleTarget
) {
  const onToggle = useEffectEvent(toggle);
  const onShowList = useEffectEvent(showList);
  const onHolds = useEffectEvent(holds);
  useEffect(
    () =>
      subscribeSessionTerminalToggle(windowId, {
        toggle: () => onToggle(),
        showList: () => onShowList(),
        holds: id => onHolds(id),
      }),
    [windowId]
  );
}

export function useSessionTerminalActions({
  windowId,
  scope,
  sessionId,
  worktreeId,
  readOnly,
}: SessionTerminalProps & { windowId: string }) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const canOperate = !useProfileReadScopeParams().all_profiles && !readOnly;
  const model = useSessionTerminals(scope, sessionId);
  const agentName = useTerminalAgentName(scope.workspaceId, sessionId);
  const [listOpen, setListOpen] = useState(false);
  const windows = useSessionTerminalWindows({ windowId, scope });
  const { create, created, runningCreated, stop, stopping, closeIdle, remove, again, mark } =
    useSessionTerminalControls({
      scope,
      sessionId,
      worktreeId,
      onClosed: windows.close,
      onStarted: terminalId => {
        setListOpen(false);
        windows.open(
          terminalId,
          model.terminals.map(row => row.terminal.id)
        );
      },
    });

  const terminalIds = [...new Set([...model.terminals.map(row => row.terminal.id), ...created])];
  const shown = useShownTerminals(terminalIds);
  const { live, idle, status, unavailable, unknown, hasRecords } =
    sessionTerminalAvailability(model);
  const opensList = unknown || hasRecords || live.length > 1 || (live.length === 0 && !canOperate);

  const open = (terminalId: string) => {
    setListOpen(false);
    windows.open(terminalId, terminalIds);
  };
  const createAndOpen = () => {
    if (!canOperate || create.isPending) return;
    create.mutate(undefined, { onSuccess: terminal => open(terminal.id) });
  };
  const hide = () => {
    setListOpen(false);
    void windows.hide(terminalIds);
  };
  const toggle = () => {
    if (windows.shownNow(terminalIds).length > 0) {
      hide();
      return;
    }
    const target = sessionTerminalToToggle(live, windows.hiddenId) ?? runningCreated();
    if (target) open(target);
    else if (unknown || hasRecords) setListOpen(true);
    else createAndOpen();
  };

  useTerminalToggleShortcut(windowId, {
    toggle,
    showList: () => setListOpen(true),
    holds: id => windows.shownNow(terminalIds).some(window => window.id === id),
  });

  const nothingToShow = !canOperate && !unknown && model.terminals.length === 0;
  if (!windows.available || nothingToShow) return null;

  const retry = () => {
    const query = terminalCatalogQuery(
      terminalScope(scope.workspaceId, scope.profile, false, scope.computerId)
    );
    void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
  };
  const operatorActions = {
    onStop: (row: SessionTerminal) => stop.mutate(row),
    onRunAgain: ({ terminal }: SessionTerminal) => again.runAgain(terminal),
    onRemove: (row: SessionTerminal) => remove.mutate(row),
    onRestartableChange: ({ terminal }: SessionTerminal, restartable: boolean) =>
      mark.setRestartable({ terminal, restartable }),
    onCreate: createAndOpen,
    onCloseIdle:
      idle.length > 1 ? () => closeIdle.mutate(idle.map(row => row.terminal)) : undefined,
  };
  return {
    summary: sessionTerminalSummary(model, unavailable, locale),
    /** A terminal of the session is on screen. */
    shown: shown.size > 0,
    toggle,
    opensList,
    listOpen,
    setListOpen,
    list: {
      rows: listedSessionTerminals(model.terminals).map(row => ({
        row,
        detail: agentName(row),
        current: shown.has(row.terminal.id),
        starting: again.isStarting(row.terminal),
      })),
      status,
      stopping,
      creating: create.isPending,
      closingIdle: closeIdle.isPending,
      onRetry: retry,
      onOpen: open,
      ...(canOperate ? operatorActions : {}),
      onHide: shown.size > 0 ? hide : undefined,
    },
  } as const;
}
