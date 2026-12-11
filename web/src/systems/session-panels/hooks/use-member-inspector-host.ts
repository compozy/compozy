import { useLayoutEffect, useRef, useState } from "react";

import type { PanelScope } from "../adapters/session-panels-api";
import type { PanelBlockHost } from "../contexts/panel-block-context";
import { isRosterList, memberCells, PREVIOUS_MEMBERS } from "../lib/panel-member-roster";
import type { PanelTab } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";
import { usePanelMemberFocus } from "./use-panel-member-focus";

export interface MemberInspectorSource {
  scope: PanelScope;
  swarmId: string | undefined;
  tabs: readonly PanelTab[];
  viewSession: string | undefined;
}

interface Selection {
  sessionId: string;
  member?: string;
}

/** Keep the original identity through reconnects and resolve its details from the current roster. */
export function useMemberInspectorHost({
  scope,
  swarmId,
  tabs,
  viewSession,
}: MemberInspectorSource) {
  const host = usePanelBlockHost();
  const [selection, setSelection] = useState<Selection | null>(null);
  const frame = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const roster = viewSession && swarmId ? tabs.find(tab => tab.id === "members") : undefined;
  const cells = memberCells(roster?.blocks.filter(isRosterList) ?? []);
  const cellForSession = (sessionId: string) =>
    cells.find(cell => cell.row.session_id === sessionId);
  const selected = selection?.member
    ? cells.find(
        cell => cell.row.session_id === selection.sessionId && cell.row.id === selection.member
      )
    : undefined;
  const clearFocus = usePanelMemberFocus(viewSession, selected, cells, Boolean(selection));

  useLayoutEffect(() => {
    if (selection || !opener.current) return;
    const target = opener.current;
    opener.current = null;
    if (frame.current?.contains(target)) target.focus({ preventScroll: true });
    if (document.activeElement !== target || !frame.current?.contains(target)) {
      frame.current
        ?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')
        ?.focus({ preventScroll: true });
    }
  }, [selection]);

  const inspectMember = (sessionId: string, trigger?: HTMLElement) => {
    if (!viewSession || !sessionId || selection) return;
    opener.current =
      trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    setSelection({ sessionId, member: cellForSession(sessionId)?.row.id });
  };
  const close = () => {
    clearFocus();
    setSelection(null);
  };
  const local: PanelBlockHost = {
    ...host,
    inspectMember,
    onOpenSession: viewSession ? inspectMember : undefined,
    canInspectActiveMember: sessionId => {
      const cell = cellForSession(sessionId);
      return Boolean(cell?.row.id && cell.group !== PREVIOUS_MEMBERS);
    },
    memberSessionId: name => cells.find(cell => cell.row.id === name)?.row.session_id,
  };
  const detail: PanelBlockHost = {
    ...host,
    onOpenSession: undefined,
    onTabLink: (id, ref) => {
      const jump = host.onTabLink?.(id, ref);
      if (!jump) return undefined;
      return () => {
        close();
        jump();
      };
    },
  };
  const inspector = selection
    ? {
        cell: selected,
        scope,
        swarmId,
        onBack: close,
        onOpenFull: selection.sessionId !== scope.sessionId ? host.onOpenSession : undefined,
      }
    : null;
  return { frame, local, detail, inspector };
}
