import { useSelector, useStore } from "@xstate/store-react";
import { useRef } from "react";

import type { TeamFocus, TeamNav, TeamTabId } from "../lib/team-run/types";
import { teamPanelLogic } from "../stores/team-panel-store";

export interface UseTeamNavInput {
  /** `item` opens the page of one message in the same event. */
  selectTab: (tab: TeamTabId, item?: number) => void;
  openSession?: (sessionId: string) => void;
  /** The program has a form of the limits. */
  hasLimits?: boolean;
}

export interface UseTeamNavResult {
  nav: TeamNav;
  /** The open member, by name. */
  member: string | null;
  focus: TeamFocus | null;
  /** The form of the limits must show. Only Overview has it. */
  limitsOpen: boolean;
  closeLimits: () => void;
  /** Returns to the tab, and gives the focus back to the control that opened the member. */
  closeMember: () => void;
  /** The operator goes to a tab that is not a team view. */
  leaveViews: () => void;
}

/** The moves of one team panel. Mount it again for another swarm. */
export function useTeamNav({
  selectTab,
  openSession,
  hasLimits = false,
}: UseTeamNavInput): UseTeamNavResult {
  const store = useStore(teamPanelLogic);
  const member = useSelector(store, snapshot => snapshot.context.member);
  const focus = useSelector(store, snapshot => snapshot.context.focus);
  const limitsOpen = useSelector(store, snapshot => snapshot.context.limits);
  const opener = useRef<HTMLElement | null>(null);

  const nav: TeamNav = {
    openTab: tab => {
      store.trigger.tabRequested();
      selectTab(tab);
    },
    openNeed: need => {
      store.trigger.needRequested({ need });
      selectTab("overview");
    },
    openActivity: (target = {}) => {
      store.trigger.activityRequested(target);
      selectTab("activity");
    },
    openMessage: message => {
      store.trigger.messagesRequested({ message });
      selectTab("messages", message);
    },
    writeTo: to => {
      store.trigger.messagesRequested({ to });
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
    openLimits: hasLimits
      ? () => {
          store.trigger.limitsRequested();
          selectTab("overview");
        }
      : undefined,
  };

  return {
    nav,
    member,
    focus,
    limitsOpen,
    closeLimits: () => store.trigger.limitsClosed(),
    leaveViews: () => store.trigger.tabRequested(),
    closeMember: () => {
      store.trigger.memberClosed();
      const target = opener.current;
      opener.current = null;
      // The tab shows again on the next frame.
      requestAnimationFrame(() => target?.focus({ preventScroll: true }));
    },
  };
}
