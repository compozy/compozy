import { type RefObject, useEffect, useRef } from "react";

import {
  clearDrawerFindNeedles,
  syncDrawerFindNeedles,
} from "../session-navigation-agent-messages";
import type { NavigationLiveState } from "../session-navigation-jump";

export interface DrawerFindSync {
  /** Records the hidden item Find just landed on, or `null` when Find landed in the transcript. */
  setActiveItemKey: (itemKey: string | null) => void;
  /** Clears the parked item and removes any Find needles from the open messages drawer. */
  clear: () => void;
}

/**
 * Keeps the open messages drawer's search words synchronized with Find while Find is parked on a
 * hidden agent message, and clears them when Find closes or unmounts.
 */
export function useDrawerFindSync(
  latest: RefObject<NavigationLiveState>,
  findOpen: boolean,
  needles: readonly string[]
): DrawerFindSync {
  const activeItemKeyRef = useRef<string | null>(null);

  useEffect(() => {
    if (!findOpen) {
      activeItemKeyRef.current = null;
      clearDrawerFindNeedles(latest.current.drawerStore);
      return;
    }
    const itemKey = activeItemKeyRef.current;
    if (!itemKey) return;
    syncDrawerFindNeedles(latest.current.drawerStore, itemKey, needles);
  }, [findOpen, latest, needles]);

  useEffect(
    () => () => {
      activeItemKeyRef.current = null;
      clearDrawerFindNeedles(latest.current.drawerStore);
    },
    [latest]
  );

  return {
    setActiveItemKey: itemKey => {
      activeItemKeyRef.current = itemKey;
    },
    clear: () => {
      activeItemKeyRef.current = null;
      clearDrawerFindNeedles(latest.current.drawerStore);
    },
  };
}
