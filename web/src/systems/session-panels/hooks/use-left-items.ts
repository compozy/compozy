import { useState } from "react";

import type { TeamLeftItem } from "../lib/team-run/types";
import { usePanelBlockHost } from "./use-panel-block-host";

export interface LeftItemView extends TeamLeftItem {
  /** The change waits for the panel. The action in the tree is still the old one. */
  busy: boolean;
}

export interface UseLeftItemsResult {
  items: readonly LeftItemView[];
  toggle: (item: LeftItemView) => void;
}

/**
 * The left items with the change of the operator shown at once. A change that fails goes back, and
 * the next tree replaces it.
 */
export function useLeftItems(items: readonly TeamLeftItem[]): UseLeftItemsResult {
  const { runAction } = usePanelBlockHost();
  /** The mark that each changed item had when the operator changed it. */
  const [changed, setChanged] = useState<ReadonlyMap<string, boolean>>(() => new Map());

  const settled = items.filter(
    item => changed.has(item.id) && changed.get(item.id) !== item.handled
  );
  if (settled.length > 0) {
    const next = new Map(changed);
    for (const item of settled) next.delete(item.id);
    setChanged(next);
  }

  const revert = (id: string) =>
    setChanged(previous => {
      const next = new Map(previous);
      next.delete(id);
      return next;
    });

  const toggle = async (item: LeftItemView) => {
    const { action } = item;
    if (!action || item.busy) return;
    setChanged(previous => new Map(previous).set(item.id, item.handled));
    if (!(await runAction(action))) revert(item.id);
  };

  return {
    items: items.map(item => {
      const busy = changed.get(item.id) === item.handled;
      return { ...item, busy, handled: busy ? !item.handled : item.handled };
    }),
    toggle: item => void toggle(item),
  };
}
