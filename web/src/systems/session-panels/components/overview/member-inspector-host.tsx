import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

import type { PanelScope } from "../../adapters/session-panels-api";
import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { usePanelMemberFocus } from "../../hooks/use-panel-member-focus";
import { isRosterList, memberCells, PREVIOUS_MEMBERS } from "../../lib/panel-member-roster";
import type { PanelTab } from "../../types";
import { MemberInspector } from "./member-inspector";

interface Selection {
  sessionId: string;
  member?: string;
}

/** The frame stays mounted at the same size, including its feed, drafts and replay controls. */
export function MemberInspectorHost({
  scope,
  swarmId,
  tabs,
  viewSession,
  children,
}: {
  scope: PanelScope;
  swarmId: string | undefined;
  tabs: readonly PanelTab[];
  viewSession: string | undefined;
  children: ReactNode;
}) {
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
  const clearFocus = usePanelMemberFocus(viewSession, selected);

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
  return (
    <div className="relative isolate h-full min-h-0 min-w-0 overflow-hidden">
      <PanelBlockHostContext value={local}>
        <div className="relative z-0 h-full min-h-0 min-w-0" inert={Boolean(selection)} ref={frame}>
          {children}
        </div>
      </PanelBlockHostContext>
      {selection ? (
        <PanelBlockHostContext value={detail}>
          <MemberInspector
            cell={selected}
            swarmId={swarmId}
            scope={scope}
            onBack={close}
            onOpenFull={selection.sessionId !== scope.sessionId ? host.onOpenSession : undefined}
          />
        </PanelBlockHostContext>
      ) : null}
    </div>
  );
}
