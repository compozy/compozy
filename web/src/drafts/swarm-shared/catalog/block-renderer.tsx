/**
 * Generic v1 block tree dispatcher (`_dx.md` §Block catalog (v1), US-029).
 * Takes any `CatalogBlock` tree and routes each node to its pure renderer.
 */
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

export function BlockRenderer({ block, onRunAction }: BlockRendererProps) {
  const renderList = (blocks: readonly CatalogBlock[]) => (
    <>
      {blocks.map(child => (
        <BlockRenderer block={child} key={child.id} onRunAction={onRunAction} />
      ))}
    </>
  );

  switch (block.type) {
    case "header":
      return (
        <HeaderBlock
          actions={block.actions}
          density={block.density}
          error={block.error}
          loading={block.loading}
          menu={block.menu}
          metrics={block.metrics}
          onRunAction={onRunAction}
          state={block.state}
          subtitle={block.subtitle}
          title={block.title}
        />
      );
    case "tabs":
      return (
        <TabsBlock
          defaultTabId={block.defaultTabId}
          renderBlocks={renderList}
          tabs={block.tabs}
        />
      );
    case "section":
      return (
        <SectionBlock
          blocks={block.blocks}
          collapsed={block.collapsed}
          error={block.error}
          loading={block.loading}
          renderBlocks={renderList}
          title={block.title}
        />
      );
    case "split":
      return (
        <SplitBlock
          primary={block.primary}
          primaryTitle={block.primaryTitle}
          renderBlocks={renderList}
          secondary={block.secondary}
          secondaryTitle={block.secondaryTitle}
        />
      );
    case "banner":
      return (
        <BannerBlock
          actions={block.actions}
          onRunAction={onRunAction}
          text={block.text}
          tone={block.tone}
        />
      );
    case "metric_grid":
      return (
        <MetricGridBlock
          columns={block.columns}
          error={block.error}
          loading={block.loading}
          metrics={block.metrics}
        />
      );
    case "progress":
      return (
        <ProgressBlock
          caption={block.caption}
          error={block.error}
          label={block.label}
          loading={block.loading}
          segments={block.segments}
          total={block.total}
        />
      );
    case "list":
      return (
        <ListBlock
          error={block.error}
          groups={block.groups}
          loading={block.loading}
          onRunAction={onRunAction}
        />
      );
    case "feed":
      return (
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
      );
    case "timeline":
      return (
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
      );
    case "graph":
      return (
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
      );
    case "media_strip":
      return (
        <MediaStripBlock error={block.error} loading={block.loading} series={block.series} />
      );
    case "compare":
      return (
        <CompareBlock
          after={block.after}
          before={block.before}
          error={block.error}
          initialPosition={block.initialPosition}
          loading={block.loading}
        />
      );
    case "text":
      return <TextBlock spans={block.spans} />;
    case "form":
      return (
        <FormBlock
          error={block.error}
          fields={block.fields}
          submit={block.submit}
          submitting={block.submitting}
        />
      );
    case "action":
      return (
        <ActionBlock
          action={block.action}
          defaultConfirmOpen={block.defaultConfirmOpen}
          description={block.description}
          onRun={onRunAction}
        />
      );
    case "menu":
      return <MenuBlock items={block.items} label={block.label} onRun={onRunAction} />;
    case "composer":
      return (
        <ComposerBlock
          disabled={block.disabled}
          disabledNote={block.disabledNote}
          mentions={block.mentions}
          onSubmit={() => undefined}
          placeholder={block.placeholder}
        />
      );
    case "attention":
      return <AttentionBlock error={block.error} items={block.items} loading={block.loading} />;
    case "empty":
      return (
        <EmptyBlock
          action={block.action}
          hint={block.hint}
          onRunAction={onRunAction}
          text={block.text}
        />
      );
    case "unsupported":
      return (
        <UnsupportedBlock
          fallback={block.fallback}
          reason={block.reason}
          renderBlock={child => <BlockRenderer block={child} onRunAction={onRunAction} />}
          unknownType={block.unknownType}
        />
      );
  }
}
