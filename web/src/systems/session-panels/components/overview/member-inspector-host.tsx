import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

import type { PanelScope } from "../../adapters/session-panels-api";
import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { isRosterList, memberCells } from "../../lib/panel-member-roster";
import type { PanelTab } from "../../types";
import { MemberInspector } from "./member-inspector";

interface Selection {
  sessionId: string;
  member?: string;
  block?: string;
}

/** The frame stays mounted at the same size, including its feed, drafts and replay controls. */
export function MemberInspectorHost({
  scope,
  swarmId,
  tabs,
  available,
  children,
}: {
  scope: PanelScope;
  swarmId: string | undefined;
  tabs: readonly PanelTab[];
  available: boolean;
  children: ReactNode;
}) {
  const host = usePanelBlockHost();
  const [selection, setSelection] = useState<Selection | null>(null);
  const frame = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const roster = tabs.find(tab => tab.id === "members");
  const cells = memberCells(roster?.blocks.filter(isRosterList) ?? []);
  const selected =
    selection && available
      ? cells.find(
          cell => cell.row.session_id === selection.sessionId && cell.row.id === selection.member
        )
      : undefined;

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
    if (!sessionId || selection) return;
    opener.current =
      trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    const cell = available ? cells.find(entry => entry.row.session_id === sessionId) : undefined;
    setSelection({ sessionId, member: cell?.row.id, block: cell?.blockId });
    if (cell) host.sendEvent?.("focus", [{ block: cell.blockId, member: cell.row.id }]);
  };
  const close = () => {
    if (selection?.block && available) {
      host.sendEvent?.("focus", [{ block: selection.block, member: "" }]);
    }
    setSelection(null);
  };
  const local: PanelBlockHost = {
    ...host,
    inspectMember,
    onOpenSession: inspectMember,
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
