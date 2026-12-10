/**
 * `tabs` block renderer (`_dx.md` §Block catalog (v1)).
 * Composes `@compozy/ui` `LaneTabs` with optional counts/badges and keyboard arrow navigation.
 */
import { useState, type ReactNode } from "react";

import { LaneTabs, type LaneTabsItem } from "@compozy/ui";

import type { CatalogBlock } from "./catalog-types";

export interface TabsBlockTab {
  id: string;
  title: string;
  badge?: number;
  blocks: readonly CatalogBlock[];
}

export interface TabsBlockProps {
  tabs: readonly TabsBlockTab[];
  defaultTabId?: string;
  renderBlocks: (blocks: readonly CatalogBlock[]) => ReactNode;
}

export function TabsBlock({ tabs, defaultTabId, renderBlocks }: TabsBlockProps) {
  const fallbackId = tabs[0]?.id ?? "";
  const [activeId, setActiveId] = useState(defaultTabId ?? fallbackId);
  const currentTab = tabs.find(tab => tab.id === activeId) ?? tabs[0];

  const items: LaneTabsItem<string>[] = tabs.map(tab => ({
    value: tab.id,
    label: tab.title,
    count: tab.badge,
  }));

  if (tabs.length === 0) return null;

  return (
    <div className="flex min-h-0 flex-col" data-slot="catalog-tabs-block">
      <div className="shrink-0 border-b border-line px-3">
        <LaneTabs
          ariaLabel="Panel sections"
          items={items}
          listClassName="w-full overflow-x-auto"
          onChange={setActiveId}
          value={currentTab?.id ?? fallbackId}
        />
      </div>
      {currentTab ? (
        <div className="flex min-h-0 flex-col gap-4 px-4 py-4" role="tabpanel">
          {renderBlocks(currentTab.blocks)}
        </div>
      ) : null}
    </div>
  );
}
