/**
 * Generic v1 block tree dispatcher (`_dx.md` §Block catalog (v1), US-029).
 * Takes any `CatalogBlock` tree and routes each node to its pure renderer.
 */
import type { ReactNode } from "react";

import { ActionBlock, MenuBlock } from "./action-block";
import { AttentionBlock } from "./attention-block";
import { BannerBlock } from "./banner-block";
import type { CatalogAction, CatalogBlock } from "./catalog-types";
import { CompareBlock } from "./compare-block";
import { ComposerBlock } from "./composer-block";
import { EmptyBlock } from "./empty-block";
import { FeedBlock } from "./feed-block";
import { FormBlock } from "./form-block";
import { GraphBlock } from "./graph-block";
import { HeaderBlock } from "./header-block";
import { ListBlock } from "./list-block";
import { MediaStripBlock } from "./media-strip-block";
import { MetricGridBlock } from "./metric-grid-block";
import { ProgressBlock } from "./progress-block";
import { SectionBlock } from "./section-block";
import { SplitBlock } from "./split-block";
import { TabsBlock } from "./tabs-block";
import { TextBlock } from "./text-block";
import { TimelineBlock } from "./timeline-block";
import { UnsupportedBlock } from "./unsupported-block";

export interface BlockRendererProps {
  block: CatalogBlock;
  onRunAction?: (action: CatalogAction) => void;
}

interface RenderContext {
  onRunAction?: (action: CatalogAction) => void;
  renderList: (blocks: readonly CatalogBlock[]) => ReactNode;
}

type BlockRenderers = {
  [K in CatalogBlock["type"]]: (
    block: Extract<CatalogBlock, { type: K }>,
    ctx: RenderContext
  ) => ReactNode;
};

/** One renderer per block type keeps the dispatcher free of a 21-case switch. */
const BLOCK_RENDERERS: BlockRenderers = {
  header: (block, ctx) => (
    <HeaderBlock
      actions={block.actions}
      density={block.density}
      error={block.error}
      loading={block.loading}
      menu={block.menu}
      metrics={block.metrics}
      onRunAction={ctx.onRunAction}
      state={block.state}
      subtitle={block.subtitle}
      title={block.title}
    />
  ),
  tabs: (block, ctx) => (
    <TabsBlock defaultTabId={block.defaultTabId} renderBlocks={ctx.renderList} tabs={block.tabs} />
  ),
  section: (block, ctx) => (
    <SectionBlock
      blocks={block.blocks}
      collapsed={block.collapsed}
      error={block.error}
      loading={block.loading}
      renderBlocks={ctx.renderList}
      title={block.title}
    />
  ),
  split: (block, ctx) => (
    <SplitBlock
      primary={block.primary}
      primaryTitle={block.primaryTitle}
      renderBlocks={ctx.renderList}
      secondary={block.secondary}
      secondaryTitle={block.secondaryTitle}
    />
  ),
  banner: (block, ctx) => (
    <BannerBlock
      actions={block.actions}
      onRunAction={ctx.onRunAction}
      text={block.text}
      tone={block.tone}
    />
  ),
  metric_grid: block => (
    <MetricGridBlock
      columns={block.columns}
      error={block.error}
      loading={block.loading}
      metrics={block.metrics}
    />
  ),
  progress: block => (
    <ProgressBlock
      caption={block.caption}
      error={block.error}
      label={block.label}
      loading={block.loading}
      segments={block.segments}
      total={block.total}
    />
  ),
  list: (block, ctx) => (
    <ListBlock
      error={block.error}
      groups={block.groups}
      loading={block.loading}
      onRunAction={ctx.onRunAction}
    />
  ),
  feed: block => (
    <FeedBlock
      composer={block.composer}
      earlierItems={block.earlierItems}
      error={block.error}
      filters={block.filters}
      initialFilter={block.initialFilter}
      initialMarkedNumber={block.initialMarkedNumber}
      initialNewBelow={block.initialNewBelow}
      initialScrolledUp={block.initialScrolledUp}
      items={block.items}
      loading={block.loading}
      search={block.search}
      unreadFrom={block.unreadFrom}
      window={block.window}
    />
  ),
  timeline: block => (
    <TimelineBlock
      error={block.error}
      initialPosition={block.initialPosition}
      lanes={block.lanes}
      loading={block.loading}
      marks={block.marks}
      range={block.range}
      replay={block.replay}
      spans={block.spans}
    />
  ),
  graph: block => (
    <GraphBlock
      compactEdges={block.compactEdges}
      compactNodes={block.compactNodes}
      edges={block.edges}
      error={block.error}
      initialMode={block.initialMode}
      loading={block.loading}
      nodes={block.nodes}
      tableLabel={block.tableLabel}
    />
  ),
  media_strip: block => (
    <MediaStripBlock error={block.error} loading={block.loading} series={block.series} />
  ),
  compare: block => (
    <CompareBlock
      after={block.after}
      before={block.before}
      error={block.error}
      initialPosition={block.initialPosition}
      loading={block.loading}
    />
  ),
  text: block => <TextBlock spans={block.spans} />,
  form: block => (
    <FormBlock
      error={block.error}
      fields={block.fields}
      submit={block.submit}
      submitting={block.submitting}
    />
  ),
  action: (block, ctx) => (
    <ActionBlock
      action={block.action}
      defaultConfirmOpen={block.defaultConfirmOpen}
      description={block.description}
      onRun={ctx.onRunAction}
    />
  ),
  menu: (block, ctx) => (
    <MenuBlock items={block.items} label={block.label} onRun={ctx.onRunAction} />
  ),
  composer: block => (
    <ComposerBlock
      disabled={block.disabled}
      disabledNote={block.disabledNote}
      mentions={block.mentions}
      onSubmit={() => undefined}
      placeholder={block.placeholder}
    />
  ),
  attention: block => (
    <AttentionBlock error={block.error} items={block.items} loading={block.loading} />
  ),
  empty: (block, ctx) => (
    <EmptyBlock
      action={block.action}
      hint={block.hint}
      onRunAction={ctx.onRunAction}
      text={block.text}
    />
  ),
  unsupported: (block, ctx) => (
    <UnsupportedBlock
      fallback={block.fallback}
      reason={block.reason}
      renderBlock={child => <BlockRenderer block={child} onRunAction={ctx.onRunAction} />}
      unknownType={block.unknownType}
    />
  ),
};

function renderBlock<K extends CatalogBlock["type"]>(
  block: Extract<CatalogBlock, { type: K }>,
  ctx: RenderContext
): ReactNode {
  const render = BLOCK_RENDERERS[block.type as K];
  return render(block, ctx);
}

export function BlockRenderer({ block, onRunAction }: BlockRendererProps) {
  const renderList = (blocks: readonly CatalogBlock[]) => (
    <>
      {blocks.map(child => (
        <BlockRenderer block={child} key={child.id} onRunAction={onRunAction} />
      ))}
    </>
  );
  return renderBlock(block, { onRunAction, renderList });
}
