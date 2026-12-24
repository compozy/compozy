/** The last blocks of each root tab, because the program sends only the content of the selected one. */
import type { PanelBlock, PanelTree } from "../../types";

export interface HeldTabs {
  /** The swarm of the blocks. Another swarm drops them. */
  owner: string;
  /** The newest tab is the last entry. */
  tabs: ReadonlyMap<string, readonly PanelBlock[]>;
}

export const NO_HELD_TABS: HeldTabs = { owner: "", tabs: new Map() };

/** Holds the content of one connection. A new connection starts from `NO_HELD_TABS`. */
export function holdTabs(held: HeldTabs, tree: PanelTree): HeldTabs {
  if (tree.presentation !== "team") return NO_HELD_TABS;
  const owner = tree.header?.id ?? "";
  const tabs = new Map(held.owner === owner ? held.tabs : []);
  for (const tab of tree.tabs ?? []) {
    if (tab.deferred) continue;
    tabs.delete(tab.id);
    tabs.set(tab.id, tab.blocks);
  }
  return { owner, tabs };
}
