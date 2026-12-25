import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, LaneTabs, StateGlyph } from "@compozy/ui";
import { AlertCircle, Info } from "@compozy/ui/icons";
import { use, useState } from "react";

import { PanelSectionContext } from "../../contexts/panel-block-context";
import { panelSignalTone } from "../../lib/panel-format";
import { panelNoticeGlyph } from "../../lib/panel-viz-status";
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
  const locale = useLocale();

  const { renderBlocks } = usePanelBlockHost();
  const [activeId, setActiveId] = useState(tabs[0]?.id ?? "");
  const current = tabs.find(tab => tab.id === activeId) ?? tabs[0];
  if (!current) return null;
  return (
    <div className="flex min-w-0 flex-col" data-slot="panel-tabs-block">
      <div className="border-b border-line">
        <LaneTabs
          ariaLabel={label ?? m.panels_sections({}, { locale })}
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

function BannerMark({ block }: { block: PanelBlock }) {
  if (block.status) {
    const glyph = panelNoticeGlyph(block);
    return <StateGlyph size="sm" state={glyph} still={glyph !== "running"} />;
  }
  const tone = panelSignalTone(block.tone);
  if (tone === "danger") {
    return <AlertCircle aria-hidden="true" className="size-3.5 text-destructive" />;
  }
  if (tone === "attention") return <StateGlyph size="sm" state="attention" still />;
  return <Info aria-hidden="true" className="size-3.5 text-subtle" />;
}

/**
 * `banner`: a flat row on the canvas with a glyph, wrapping text and its actions. A `status`
 * picks the state glyph (a live `running` line). Inside a notice card it is a quiet live line.
 */
export function BannerBlock({ block }: { block: PanelBlock }) {
  const { card } = use(PanelSectionContext);
  const tone = panelSignalTone(block.tone);
  const actions = block.actions ?? [];
  return (
    <div
      className={cn(
        "flex items-start gap-2",
        card ? "text-xs text-fg-2" : "border-b border-line py-1.5 text-small-body text-fg"
      )}
      data-slot="panel-banner-block"
      data-tone={tone}
      role={tone === "danger" ? "alert" : "status"}
    >
      <span className={cn("shrink-0", card ? "mt-px" : "mt-0.5")}>
        <BannerMark block={block} />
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
