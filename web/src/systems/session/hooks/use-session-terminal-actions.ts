import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState } from "react";
import { toast } from "@compozy/ui";

import { shownTerminalWindows, useDesktop, useOpenSessionTerminal, useOsShell } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import {
  terminalCatalogQuery,
  terminalScope,
  useSessionTerminals,
  type SessionTerminal,
} from "@/systems/terminal/parts";

import type { SessionTerminalScope } from "../lib/session-terminal-stop";
import { listedSessionTerminals, sessionTerminalSummary } from "../lib/session-terminal-summary";
import { subscribeSessionTerminalToggle } from "../lib/session-terminal-toggle-request";
import { useSessionTerminalControls } from "./use-session-terminal-controls";
import { useSubagentRoster } from "./use-subagent-roster";

export interface SessionTerminalProps {
  scope: SessionTerminalScope;
  sessionId: string;
  /** The managed worktree that the session works in. Without one, the project root. */
  worktreeId?: string | null;
  readOnly: boolean;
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
  const { coordinator, projection } = useOsShell();
  const openTerminal = useOpenSessionTerminal();
  const canOperate = !useProfileReadScopeParams().all_profiles && !readOnly;
  const model = useSessionTerminals(scope, sessionId);
  const roster = useSubagentRoster(scope.workspaceId, sessionId);
  const [listOpen, setListOpen] = useState(false);
  // A second toggle brings back the terminal that the first one hid.
  const [hiddenId, setHiddenId] = useState<string | null>(null);

  const shownWindows = (terminalIds: readonly string[]) => {
    const { windows, activeDesktopId } = projection.get();
    return shownTerminalWindows(windows, activeDesktopId, terminalIds);
  };
  const { create, created, runningCreated, stop, stopping, closeIdle } = useSessionTerminalControls(
    {
      scope,
      sessionId,
      worktreeId,
      onClosed: terminalIds => {
        for (const window of shownWindows(terminalIds)) void coordinator.userClose(window.id, true);
      },
    }
  );

  const terminalIds = [...new Set([...model.terminals.map(row => row.terminal.id), ...created])];
  const shownKeys = useDesktop(state =>
    shownTerminalWindows(state.windows, state.activeDesktopId, terminalIds)
      .map(window => window.instanceKey ?? "")
      .join("\n")
  );
  const shown = new Set(shownKeys === "" ? [] : shownKeys.split("\n"));

  const live = model.terminals.filter(row => row.state !== "exited");
  const idle = live.filter(row => row.state === "idle");
  const unavailable = model.error !== null && model.terminals.length === 0;
  const unknown = model.pending || unavailable;
  const opensList = unknown || live.length > 1 || (live.length === 0 && !canOperate);

  const open = (terminalId: string) => {
    setListOpen(false);
    const opened = openTerminal?.({
      workspaceId: scope.workspaceId,
      computerId: scope.computerId,
      terminalId,
      siblingIds: terminalIds.filter(id => id !== terminalId),
    });
    opened?.catch(() => toast.error(m.session_work_terminal_open_failed({}, { locale })));
  };
  const createAndOpen = () => {
    if (!canOperate || create.isPending) return;
    create.mutate(undefined, { onSuccess: terminal => open(terminal.id) });
  };
  const hide = async () => {
    setListOpen(false);
    const windows = shownWindows(terminalIds);
    setHiddenId(windows[0]?.instanceKey ?? null);
    for (const window of windows) {
      // The view only. The process keeps running, so nothing asks to end it.
      if (!(await coordinator.userClose(window.id, true))) return;
    }
    // This activation puts the caret back in the composer.
    await coordinator.userActivateWindow(windowId);
  };
  const toggle = () => {
    if (shownWindows(terminalIds).length > 0) {
      void hide();
      return;
    }
    const last = live.find(row => row.terminal.id === hiddenId) ?? live[0];
    const target = last?.terminal.id ?? runningCreated();
    if (target) open(target);
    else if (unknown) setListOpen(true);
    else createAndOpen();
  };

  const onToggle = useEffectEvent(toggle);
  const holds = useEffectEvent((id: string) =>
    shownWindows(terminalIds).some(window => window.id === id)
  );
  useEffect(
    () =>
      subscribeSessionTerminalToggle(windowId, {
        toggle: () => onToggle(),
        holds: id => holds(id),
      }),
    [windowId]
  );

  if (!openTerminal || (!canOperate && !unknown && model.terminals.length === 0)) return null;

  const agentName = ({ terminal: { owner } }: SessionTerminal) => {
    if (!owner || owner.session_id === sessionId) return undefined;
    const subagent = roster.rows.find(row => row.child_session_id === owner.session_id);
    return subagent?.title.trim() || m.session_work_terminal_subagent({}, { locale });
  };
  const retry = () => {
    const query = terminalCatalogQuery(
      terminalScope(scope.workspaceId, scope.profile, false, scope.computerId)
    );
    void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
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
      })),
      status: model.pending ? "loading" : unavailable ? "failed" : "ready",
      stopping,
      creating: create.isPending,
      closingIdle: closeIdle.isPending,
      onRetry: retry,
      onOpen: open,
      onStop: canOperate ? (row: SessionTerminal) => stop.mutate(row) : undefined,
      onCreate: canOperate ? createAndOpen : undefined,
      onCloseIdle:
        canOperate && idle.length > 1
          ? () => closeIdle.mutate(idle.map(row => row.terminal.id))
          : undefined,
      onHide: shown.size > 0 ? () => void hide() : undefined,
    },
  } as const;
}
