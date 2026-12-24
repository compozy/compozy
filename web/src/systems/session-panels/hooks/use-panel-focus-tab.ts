import { useEffect, useEffectEvent } from "react";

import type { PanelSessionStore } from "../stores/panel-session-store";

/**
 * Follows the program's `focus` in the drawn tree. Each new focus on a tab that exists calls
 * `onFocus` once; the operator stays free to switch tabs until the program moves its focus.
 */
export function usePanelFocusTab(
  store: PanelSessionStore,
  onFocus: (tab: string, item: number) => void
) {
  const focus = useEffectEvent(onFocus);

  useEffect(() => {
    let handled: string | null = null;
    const subscription = store.subscribe(snapshot => {
      const tree = snapshot.context.snapshot?.tree;
      const tab = tree?.focus?.tab;
      const ref = tree?.focus?.ref;
      const available = (tree?.tabs ?? []).some(entry => entry.id === tab);
      const key = available && tab && ref ? `${tab}:${ref}` : null;
      if (key === handled) return;
      handled = key;
      if (tab && ref && key !== null) focus(tab, ref);
    });
    return () => subscription.unsubscribe();
  }, [store]);
}
