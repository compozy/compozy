import { cn, Eyebrow, LaneTabs, StateGlyph } from "@compozy/ui";
import { AlertCircle, ChevronRight, Info } from "@compozy/ui/icons";
import { useState } from "react";

import { panelSignalTone } from "../../lib/panel-format";
import type { PanelBlock, PanelTab } from "../../types";
import { GraphTabs } from "./graph-tabs";
import { PanelActionButton } from "./panel-action-button";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

/** `tabs` inside the tree: local tab state; the panel's root tabs belong to the frame. */
export function TabsBlock({ block }: { block: PanelBlock }) {
  const tabs = block.tabs ?? [];
  const graphTab = tabs.find(
    tab => tab.blocks.length === 1 && tab.blocks[0]?.type === "graph" && tab.blocks[0].table_label
  );
  if (
    graphTab &&
    tabs.some(tab => tab.blocks.some(child => child.type === "timeline" && child.replay))
  ) {
    return <GraphTabs graphTab={graphTab} label={block.label} tabs={tabs} />;
  }
  return <SectionTabs label={block.label} tabs={tabs} />;
}

function SectionTabs({ label, tabs }: { label?: string; tabs: readonly PanelTab[] }) {
  const { renderBlocks } = usePanelBlockHost();
  const [activeId, setActiveId] = useState(tabs[0]?.id ?? "");
  const current = tabs.find(tab => tab.id === activeId) ?? tabs[0];
  if (!current) return null;
  return (
    <div className="flex min-w-0 flex-col" data-slot="panel-tabs-block">
      <div className="border-b border-line">
        <LaneTabs
          ariaLabel={label ?? "Sections"}
          items={tabs.map(tab => ({
            value: tab.id,
            label: tab.title,
            count: tab.badge ?? undefined,
          }))}
          listClassName="w-full overflow-x-auto"
          onChange={setActiveId}
          value={current.id}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-3 pt-3" role="tabpanel">
        {renderBlocks(current.blocks)}
      </div>
    </div>
  );
}

/** `section`: a flat hairline section with an optional collapsible title. */
export function SectionBlock({ block }: { block: PanelBlock }) {
  const { renderBlocks } = usePanelBlockHost();
  const [collapsed, setCollapsed] = useState(Boolean(block.collapsed));
  return (
    <section
      className="flex min-w-0 flex-col gap-1.5 border-t border-line-soft pt-2.5 first:border-t-0 first:pt-0"
      data-slot="panel-section-block"
    >
      {block.title ? (
        <button
          aria-expanded={!collapsed}
          className="group flex w-full items-center gap-1.5 rounded-sm text-left outline-none focus-visible:shadow-focus-ring"
          onClick={() => setCollapsed(previous => !previous)}
          type="button"
        >
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-subtle transition-transform duration-fast ease-out motion-reduce:transition-none",
              !collapsed && "rotate-90"
            )}
          />
          <Eyebrow className="text-muted-foreground group-hover:text-fg">{block.title}</Eyebrow>
          {block.subtitle ? (
            <span className="ml-auto text-micro text-subtle">{block.subtitle}</span>
          ) : null}
        </button>
      ) : null}
      {collapsed ? null : (
        <div className="flex min-w-0 flex-col gap-2">{renderBlocks(block.blocks)}</div>
      )}
    </section>
  );
}

/** `banner`: a flat row on the canvas with a tone glyph, wrapping text and its actions. */
export function BannerBlock({ block }: { block: PanelBlock }) {
  const tone = panelSignalTone(block.tone);
  const actions = block.actions ?? [];
  return (
    <div
      className="flex items-start gap-2 border-b border-line py-1.5 text-small-body text-fg"
      data-slot="panel-banner-block"
      data-tone={tone}
      role={tone === "danger" ? "alert" : "status"}
    >
      <span className="mt-0.5 shrink-0">
        {tone === "danger" ? (
          <AlertCircle aria-hidden="true" className="size-3.5 text-destructive" />
        ) : tone === "attention" ? (
          <StateGlyph size="sm" state="attention" still />
        ) : (
          <Info aria-hidden="true" className="size-3.5 text-subtle" />
        )}
      </span>
      <p className="m-0 min-w-0 flex-1 leading-snug">{block.text}</p>
      {actions.length > 0 ? (
        <div className="flex shrink-0 items-center gap-1.5">
          {actions.map(action => (
            <PanelActionButton action={action} key={action.id} />
          ))}
        </div>
      ) : null}
    </div>
  );
}

/** `split`: stacks in a narrow panel and turns into two columns as the panel widens. */
export function SplitBlock({ block }: { block: PanelBlock }) {
  const { renderBlocks } = usePanelBlockHost();
  return (
    <div className="@container/panel-split min-w-0" data-slot="panel-split-block">
      <div className="grid min-w-0 grid-cols-1 gap-3 @min-[38rem]/panel-split:grid-cols-2 @min-[38rem]/panel-split:items-start">
        <div className="flex min-w-0 flex-col gap-2">{renderBlocks(block.primary)}</div>
        <div className="flex min-w-0 flex-col gap-2 border-t border-line-soft pt-3 @min-[38rem]/panel-split:border-t-0 @min-[38rem]/panel-split:border-l @min-[38rem]/panel-split:pt-0 @min-[38rem]/panel-split:pl-3">
          {renderBlocks(block.secondary)}
        </div>
      </div>
    </div>
  );
}
