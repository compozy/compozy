/**
 * Generic session panel screen for S4 (`swarm-11-block-catalog`).
 * One cohesive "Release checks" panel across all 14 states: every state keeps the same
 * `HeaderBlock` (full on `header-tabs`, condensed 44 px row elsewhere) and the same
 * panel tabs bar, rendering its blocks as the active tab's content.
 */
import { ClipboardCheck } from "@compozy/ui/icons";

import { BlockRenderer } from "../swarm-shared/catalog/block-renderer";
import {
  RELEASE_HEADER_BLOCK,
  RELEASE_SNAPSHOT,
} from "../swarm-shared/catalog/fixtures-release";
import { ReleaseWindow } from "../swarm-shared/catalog/release-window";
import { goToState } from "../swarm-shared/go-to-state";
import { PanelFrame } from "../swarm-shared/panel-frame";
import {
  buildReleasePanelTabs,
  RELEASE_TAB_PRIMARY_STATE,
  type CatalogPreset,
  type ReleasePanelTabId,
} from "./catalog-presets";

export function CatalogScreen({ preset }: { preset: CatalogPreset }) {
  const scrollBody = preset.scrollBody ?? true;
  const attentionCount = preset.attentionCount ?? RELEASE_SNAPSHOT.needsOperator;
  const unreadLogCount = preset.unreadLogCount ?? RELEASE_SNAPSHOT.unreadLog;
  const tabs = buildReleasePanelTabs(attentionCount, unreadLogCount);
  const headerBlock = {
    ...RELEASE_HEADER_BLOCK,
    density: preset.headerDensity ?? "condensed",
    metrics: RELEASE_HEADER_BLOCK.metrics.map(metric =>
      metric.id === "m-waiting"
        ? { ...metric, value: String(attentionCount), numericValue: attentionCount }
        : metric
    ),
  };

  const handleTabChange = (next: ReleasePanelTabId) => {
    goToState(RELEASE_TAB_PRIMARY_STATE[next]);
  };

  const panel = (
    <PanelFrame
      activeTab={preset.activeTab}
      header={<BlockRenderer block={headerBlock} />}
      icon={<ClipboardCheck aria-hidden="true" className="size-4" />}
      onTabChange={handleTabChange}
      scrollBody={scrollBody}
      tabs={tabs}
      title="Release checks"
    >
      {preset.topBanner ? (
        <div className="shrink-0 px-4">
          <BlockRenderer block={preset.topBanner} />
        </div>
      ) : null}

      {scrollBody ? (
        <div className="flex min-h-0 flex-1 flex-col gap-2.5 px-4 py-2.5">
          {preset.blocks.map(block => (
            <BlockRenderer block={block} key={block.id} />
          ))}
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col">
          {preset.blocks.map(block => (
            <BlockRenderer block={block} key={block.id} />
          ))}
        </div>
      )}
    </PanelFrame>
  );

  return (
    <ReleaseWindow
      attentionCount={attentionCount}
      panel={panel}
      panelTitle="Release checks"
    />
  );
}
