import { PillGroup } from "@compozy/ui";
import { ChartBar, Network, List } from "@compozy/ui/icons";
import { useState } from "react";

import { PanelGraphViewContext } from "../../contexts/panel-block-context";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import type { PanelTab } from "../../types";

function graphSummary(tab: PanelTab, table: boolean) {
  const graph = tab.blocks[0];
  const edges = graph?.edges ?? [];
  if (edges.length === 0) return "";
  const nodes = graph?.nodes?.length ?? 0;
  const count = table ? edges.reduce((total, edge) => total + edge.weight, 0) : edges.length;
  const noun = table ? "mention" : "link";
  const participants = nodes === 1 ? "participant" : "participants";
  return `${nodes} ${participants} · ${count} ${noun}${count === 1 ? "" : "s"}`;
}

/** A replay timeline and its graph share one view switch. Graph and Table share the graph state. */
export function GraphTabs({
  graphTab,
  label,
  tabs,
}: {
  graphTab: PanelTab;
  label?: string;
  tabs: readonly PanelTab[];
}) {
  const host = usePanelBlockHost();
  const [view, setView] = useState(`tab:${tabs[0]?.id}`);
  const table = view === "table";
  const graphView = table ? "table" : "graph";
  const active = table ? graphTab : (tabs.find(tab => `tab:${tab.id}` === view) ?? tabs[0]);
  if (!active) return null;
  const items = tabs.flatMap(tab => {
    const Icon = tab === graphTab ? Network : ChartBar;
    const item = {
      value: `tab:${tab.id}`,
      label: (
        <>
          <Icon aria-hidden="true" className="hidden @min-[25rem]/views:block" />
          {tab.title}
        </>
      ),
    };
    return tab === graphTab
      ? [
          item,
          {
            value: "table",
            label: (
              <>
                <List aria-hidden="true" className="hidden @min-[25rem]/views:block" />
                Table
              </>
            ),
          },
        ]
      : [item];
  });
  const timeline = active.blocks.find(block => block.type === "timeline");
  const summary = active === graphTab ? graphSummary(graphTab, table) : timelineSummary(timeline);

  return (
    <div className="@container/views flex min-w-0 flex-col" data-slot="panel-tabs-block">
      <div className="flex min-h-10 shrink-0 flex-wrap-reverse items-center justify-between gap-x-2 gap-y-1 border-b border-line-soft pb-2">
        <span
          className="min-w-0 truncate text-micro text-muted-foreground tabular-nums"
          title={summary}
        >
          {summary}
        </span>
        <PillGroup
          aria-label={label ?? "Views"}
          className="max-w-full shrink-0 overflow-x-auto p-0.5"
          items={items}
          onChange={setView}
          size="sm"
          value={table ? "table" : `tab:${active.id}`}
        />
      </div>
      <PanelGraphViewContext value={graphView}>
        <div className="flex min-w-0 flex-col gap-3 pt-3">{host.renderBlocks(active.blocks)}</div>
      </PanelGraphViewContext>
    </div>
  );
}

function timelineSummary(timeline: PanelTab["blocks"][number] | undefined) {
  const count = timeline?.lanes?.length ?? 0;
  const historical = timeline?.window && timeline.window.last < timeline.window.total;
  const motion = historical ? "History" : timeline?.playhead == null ? "Live" : "Replay";
  return `${motion} · ${count} ${count === 1 ? "member" : "members"}`;
}
