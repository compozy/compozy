import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { shallowEqual } from "@xstate/store";
import {
  useSyncExternalStore,
  type FocusEvent,
  type PointerEvent,
  type SyntheticEvent,
} from "react";

import { notifyUser } from "@/lib/user-feedback";
import { ensureWindowSlotStore } from "../lib/window-slot-registry";
import { useDesktop } from "./use-desktop";
import { useOsShell } from "./use-os-shell";
import { useWindowBinding } from "./use-window-binding";
import { useWindowLiveDataEnabled } from "./use-window-live-data-enabled";

/**
 * Whether the event happened in the pane's own DOM. React propagates events through portals to
 * their React ancestors, so focus or a pointer in an overlay portaled outside the pane (to the
 * shell, as a hidden editor's unsaved-changes question is) still reaches the pane's handlers;
 * that is not the operator choosing this window.
 */
function inPane(event: SyntheticEvent<HTMLElement>): boolean {
  return event.target instanceof Node && event.currentTarget.contains(event.target);
}

/** The pane's shell handles, surface metadata, live-data gate, and data binding. */
export function useOsWindowMember(windowId: string) {
  const { coordinator, manager } = useOsShell();
  const win = useDesktop(state => {
    const window = state.windows[windowId];
    if (!window) return undefined;
    return {
      app: window.app,
      pathname: window.route.pathname,
      instanceKey: window.instanceKey,
      tabId: window.tabId,
      shown: window.shown,
      inSplit: window.inSplit,
      canHideTerminal: window.app === "terminal" && (!window.pinned || window.inSplit),
    };
  }, shallowEqual);
  const focused = useDesktop(state => state.focusedId === windowId);
  const liveDataEnabled = useWindowLiveDataEnabled(windowId);
  const windowBinding = useWindowBinding(windowId);
  const slotStore = ensureWindowSlotStore(windowId);
  // A recovery launcher retains the missing terminal's route until the new shell opens.
  const readDisplayedId = () => slotStore.getSnapshot()?.instanceKey;
  const displayedId = useSyncExternalStore(slotStore.subscribe, readDisplayedId, readDisplayedId);
  const canHide = win?.canHideTerminal && displayedId && displayedId === win.instanceKey;

  const hideTerminal = async () => {
    const current = manager.getState().windows[windowId];
    if (
      current?.app !== "terminal" ||
      current.instanceKey !== displayedId ||
      readDisplayedId() !== displayedId
    )
      return;
    const hidden = await coordinator.userClose(windowId, true).catch(() => false);
    if (!hidden && manager.getState().windows[windowId]?.instanceKey === displayedId) {
      notifyUser({
        tone: "error",
        message: m.shell_hide_terminal_failed({}, { locale: getLocale() }),
      });
    }
  };

  const activate = (target: EventTarget | null) => {
    if (manager.getState().focusedId === windowId) return;
    const element = target instanceof Element ? target : null;
    void coordinator.userFocus(windowId, { viaLink: Boolean(element?.closest("a[href]")) });
  };

  return {
    coordinator,
    win,
    slotStore,
    focused,
    liveDataEnabled,
    windowBinding,
    handleFocusCapture: (event: FocusEvent<HTMLElement>) => {
      if (inPane(event)) activate(event.target);
    },
    handlePointerDownCapture: (event: PointerEvent<HTMLElement>) => {
      if (!inPane(event)) return;
      if (manager.getState().windowManagerConfig?.focusPolicy === "click_directional") {
        activate(event.target);
      }
    },
    handlePointerEnter: (event: PointerEvent<HTMLElement>) => {
      if (!inPane(event)) return;
      const { focusedId, windowManagerConfig, windows } = manager.getState();
      // Re-entering the focused pane must not supersede a pending drawer navigation.
      const alreadyActive = focusedId === windowId && windows[windowId]?.shown;
      if (windowManagerConfig?.focusFollowsPointer && !alreadyActive) {
        void coordinator.userFocus(windowId);
      }
    },
    close: () => void coordinator.userClose(windowId),
    hideTerminal: canHide ? () => void hideTerminal() : undefined,
    unsplit: () => manager.unsplitWindow(windowId),
  };
}
