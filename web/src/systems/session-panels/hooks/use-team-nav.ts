import { useSelector, useStore } from "@xstate/store-react";
import { useRef } from "react";

import type { TeamFocus, TeamNav, TeamTabId } from "../lib/team-run/types";
import { teamPanelLogic } from "../stores/team-panel-store";

export interface UseTeamNavInput {
  selectTab: (tab: TeamTabId) => void;
  openSession?: (sessionId: string) => void;
}

export interface UseTeamNavResult {
  nav: TeamNav;
  /** The open member, by name. */
  member: string | null;
  focus: TeamFocus | null;
  /** Returns to the tab, and gives the focus back to the control that opened the member. */
  closeMember: () => void;
}

/** The moves of one team panel. Mount it again for another swarm. */
export function useTeamNav({ selectTab, openSession }: UseTeamNavInput): UseTeamNavResult {
  const store = useStore(teamPanelLogic);
  const member = useSelector(store, snapshot => snapshot.context.member);
  const focus = useSelector(store, snapshot => snapshot.context.focus);
  const opener = useRef<HTMLElement | null>(null);

  const nav: TeamNav = {
    openTab: tab => {
      store.trigger.memberClosed();
      selectTab(tab);
    },
    openActivity: (target = {}) => {
      store.trigger.activityRequested(target);
      selectTab("activity");
    },
    openMessage: message => {
      store.trigger.messageRequested({ message });
      selectTab("messages");
    },
    openMember: name => {
      // A member that opens from another member keeps the first opener: Back returns to the tab.
      if (store.getSnapshot().context.member === null) {
        opener.current =
          document.activeElement instanceof HTMLElement ? document.activeElement : null;
      }
      store.trigger.memberOpened({ name });
    },
    openSession,
  };

  return {
    nav,
    member,
    focus,
    closeMember: () => {
      store.trigger.memberClosed();
      const target = opener.current;
      opener.current = null;
      // The tab shows again on the next frame.
      requestAnimationFrame(() => target?.focus({ preventScroll: true }));
    },
  };
}
