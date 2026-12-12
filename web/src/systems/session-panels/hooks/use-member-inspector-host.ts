import { useSelector } from "@xstate/store-react";
import { useLayoutEffect, useRef } from "react";

import { useProfileReadScopeParams, type ProfileScopeParams } from "@/systems/profiles";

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

function memberReadScope(
  swarmId: string | undefined,
  ownerProfile: string | undefined,
  params: ProfileScopeParams
): PanelBlockHost["memberReadScope"] {
  const owner = params.all_profiles ? ownerProfile : params.profile;
  if (!swarmId || !owner || (ownerProfile && ownerProfile !== owner)) return undefined;
  return { params, owner };
}

/** Keep the original identity through reconnects and resolve its details from the current roster. */
export function useMemberInspectorHost({
  scope,
  swarmId,
  tabs,
  viewSession,
}: MemberInspectorSource) {
  const host = usePanelBlockHost();
  const params = useProfileReadScopeParams();
  const store = host.memberInspector;
  if (!store) throw new Error("The member inspector requires a scoped panel store.");
  const selection = useSelector(store, snapshot => snapshot.context.selection);
  const frame = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const roster = viewSession && swarmId ? tabs.find(tab => tab.id === "members") : undefined;
  // The program prioritizes a reduced tab when selected. A missing binding alone is not
  // evidence of truncation and must never authorize a member read.
  const reduced =
    roster?.blocks.length === 1 && roster.blocks[0]?.id === "swarm-size-limit-members";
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
    if (!viewSession) return;
    const event = { selection: { sessionId, member: cellForSession(sessionId)?.row.id } };
    if (!store.can.select(event)) return;
    const showMembers = reduced ? host.onTabLink?.("members") : undefined;
    if (showMembers) {
      showMembers();
      return;
    }
    opener.current =
      trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    store.trigger.select(event);
  };
  const close = () => {
    clearFocus();
    store.trigger.close();
  };
  const local: PanelBlockHost = {
    ...host,
    inspectMember,
    memberReadScope: memberReadScope(swarmId, scope.profile, params),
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
        onViewMembers: reduced ? detail.onTabLink?.("members") : undefined,
        onOpenFull: selection.sessionId !== scope.sessionId ? host.onOpenSession : undefined,
      }
    : null;
  return { frame, local, detail, inspector };
}
