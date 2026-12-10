/**
 * `ComponentBlockView` — the single shared renderer for `TranscriptBlock v1 (expanded)` across
 * every screen (00–06).
 *
 * Hierarchy & density (`visualization-map-v2.md` §4):
 * - Card padding 16 px (`py-4 px-4`), section gap 16 px (`gap-4`), capped at 640 px.
 * - Header: 20 px source mark (`size-5`), 14 px/500 (`text-item-title font-medium`) title,
 *   muted one-line scope sentence under it, status badge right (wrapping cleanly `< 380 px`).
 * - Nested cards render as hairline-divided sections — never a second `shadow-card` inside a `Card`.
 * - Coordinates sibling `sources` ↔ `markdown` (`[n]` markers) and `draft` ↔ `actions` contexts.
 */
import type { ReactNode } from "react";

import { Card, CardContent, HoverCard, HoverCardTrigger, cn } from "@compozy/ui";

import { ActionsNodeView } from "./actions-node";
import { ComponentBlockHeader } from "./component-block-header";
import { COMPONENT_BLOCK_CSS } from "./component-block-styles";
import { ExtensionMark, TranscriptTokenIcon } from "./extension-mark";
import {
  BadgeNodeView,
  ImageNodeView,
  MarkdownNodeView,
  MetadataNodeView,
  ProgressNodeView,
  StatNodeView,
  StatStripView,
  TextNodeView,
} from "./node-primitives";
import { ProvenanceFooter, ProvenanceHoverCardContent } from "./provenance-footer";
import { TableNodeView } from "./table-node";
import type {
  CardNode,
  ComponentActionFeedback,
  ComponentLiveState,
  ComponentProvenance,
  ExtensionLifecycleStatus,
  SourceItem,
  StatNode,
  TranscriptAction,
  TranscriptBlock,
  TranscriptNode,
} from "./types";
import { BreakdownNodeView } from "./viz/breakdown-node";
import { ChartNodeView } from "./viz/chart-node";
import { ChoiceNodeView } from "./viz/choice-node";
import { DraftBodyProvider, DraftNodeView } from "./viz/draft-node";
import { GalleryNodeView } from "./viz/gallery-node";
import { ListNodeView } from "./viz/list-node";
import { SourcesNodeView, SourcesProvider } from "./viz/sources-node";
import { TimelineNodeView } from "./viz/timeline-node";

export {
  ComponentBlockFailureNotice,
  ComponentBlockFenceUnavailableNotice,
  ComponentBlockLimitFallback,
  ComponentBlockSkeleton,
  type ComponentBlockFailureNoticeProps,
} from "./component-block-states";

const STACK_GAP_CLASS = {
  sm: "gap-2",
  md: "gap-3.5",
  lg: "gap-4",
} as const;

const GRID_COLUMNS_CLASS: Record<2 | 3 | 4, string> = {
  2: "grid-cols-1 @[420px]/card:grid-cols-2",
  3: "grid-cols-1 @[420px]/card:grid-cols-3",
  4: "grid-cols-1 @[420px]/card:grid-cols-2 @[540px]/card:grid-cols-4",
};

function isAllStatNodes(nodes: readonly TranscriptNode[]): nodes is readonly StatNode[] {
  return nodes.length > 0 && nodes.every(node => node.type === "stat");
}

function collectSources(node: TranscriptNode): readonly SourceItem[] | null {
  if (node.type === "sources") return node.props.items;
  if ("children" in node && node.children) {
    for (const child of node.children) {
      const found = collectSources(child);
      if (found && found.length > 0) return found;
    }
  }
  return null;
}

function containsDraft(node: TranscriptNode): boolean {
  if (node.type === "draft") return true;
  if ("children" in node && node.children) {
    return node.children.some(containsDraft);
  }
  return false;
}

interface RenderContext {
  extensionStatus: ExtensionLifecycleStatus;
  actionFeedback?: ComponentActionFeedback;
  onAction?: (action: TranscriptAction) => boolean | void;
}

function renderNode(node: TranscriptNode, ctx: RenderContext, key: string): ReactNode {
  switch (node.type) {
    case "card":
      return <NestedCardSection ctx={ctx} key={key} node={node} />;
    case "stack": {
      const children = node.children ?? [];
      if (children.length === 0) return null;
      const direction = node.props.direction ?? "vertical";
      const gap = STACK_GAP_CLASS[node.props.gap ?? "md"];
      if (direction === "horizontal" && isAllStatNodes(children)) {
        return <StatStripView columns={node.props.columns} key={key} stats={children} />;
      }
      const columns = node.props.columns;
      if (columns !== undefined && columns !== 1) {
        return (
          <div
            className={cn("grid min-w-0", GRID_COLUMNS_CLASS[columns], gap)}
            data-slot="component-block-grid"
            key={key}
          >
            {children.map((child, index) => renderNode(child, ctx, child.id ?? `${key}-${index}`))}
          </div>
        );
      }
      return (
        <div
          className={cn(
            "flex min-w-0",
            direction === "horizontal" ? "flex-row flex-wrap items-center" : "flex-col",
            gap
          )}
          data-slot="component-block-stack"
          key={key}
        >
          {children.map((child, index) => renderNode(child, ctx, child.id ?? `${key}-${index}`))}
        </div>
      );
    }
    case "text":
      return <TextNodeView key={key} {...node.props} />;
    case "markdown":
      return <MarkdownNodeView key={key} {...node.props} />;
    case "badge":
      return <BadgeNodeView key={key} {...node.props} />;
    case "metadata":
      return <MetadataNodeView key={key} {...node.props} />;
    case "table":
      return <TableNodeView key={key} {...node.props} />;
    case "stat":
      return <StatNodeView key={key} {...node.props} />;
    case "progress":
      return <ProgressNodeView key={key} {...node.props} />;
    case "image":
      return <ImageNodeView key={key} {...node.props} />;
    case "actions":
      return (
        <ActionsNodeView
          extensionStatus={ctx.extensionStatus}
          feedback={ctx.actionFeedback}
          items={node.props.items}
          key={key}
          onAction={ctx.onAction}
        />
      );
    case "chart":
      return <ChartNodeView key={key} {...node.props} />;
    case "breakdown":
      return <BreakdownNodeView key={key} {...node.props} />;
    case "list":
      return <ListNodeView key={key} {...node.props} />;
    case "timeline":
      return <TimelineNodeView key={key} {...node.props} />;
    case "gallery":
      return <GalleryNodeView key={key} {...node.props} />;
    case "draft":
      return <DraftNodeView key={key} {...node.props} />;
    case "sources":
      return <SourcesNodeView key={key} {...node.props} />;
    case "choice":
      return <ChoiceNodeView key={key} onAction={ctx.onAction} {...node.props} />;
  }
}

function NestedCardSection({
  node,
  ctx,
  provenance,
}: {
  node: CardNode;
  ctx: RenderContext;
  provenance?: ComponentProvenance;
}) {
  const children = node.children ?? [];
  const markGlyph = node.props.icon ? (
    <TranscriptTokenIcon className="size-4" token={node.props.icon} />
  ) : provenance ? (
    <ExtensionMark
      extensionId={provenance.extensionId}
      extensionTitle={provenance.extensionTitle}
      size="xs"
    />
  ) : null;

  return (
    <section
      className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-3.5"
      data-slot="component-block-nested-card"
    >
      <div className="flex min-w-0 flex-col gap-1.5 @[360px]/card:flex-row @[360px]/card:items-start @[360px]/card:gap-2.5">
        <div className="flex min-w-0 flex-1 items-start gap-2.5">
          {markGlyph ? (
            provenance && provenance.status !== "removed" ? (
              <HoverCard>
                <HoverCardTrigger
                  render={
                    <span
                      aria-label={`From ${provenance.extensionTitle}`}
                      className="mt-0.5 flex size-5 shrink-0 cursor-default items-center justify-center rounded-xs text-muted-foreground transition-colors duration-fast hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
                      tabIndex={0}
                      title={`From ${provenance.extensionTitle}`}
                    />
                  }
                >
                  {markGlyph}
                </HoverCardTrigger>
                <ProvenanceHoverCardContent provenance={provenance} />
              </HoverCard>
            ) : (
              <span
                className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-muted-foreground"
                title={provenance ? `From ${provenance.extensionTitle}` : undefined}
              >
                {markGlyph}
              </span>
            )
          ) : null}
          <div className="min-w-0 flex-1">
            {node.props.title ? (
              <div className="text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
                {node.props.title}
              </div>
            ) : null}
            {node.props.subtitle ? (
              <div className="text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
                {node.props.subtitle}
              </div>
            ) : null}
          </div>
        </div>
        {node.props.badge ? (
          <div
            className={cn("min-w-0 max-w-full shrink-0", markGlyph && "pl-7.5 @[360px]/card:pl-0")}
          >
            <BadgeNodeView label={node.props.badge.label} tone={node.props.badge.tone} />
          </div>
        ) : null}
      </div>
      {children.map((child, index) => renderNode(child, ctx, child.id ?? `nested-${index}`))}
    </section>
  );
}

function StreamingCaret() {
  return (
    <div
      aria-label="Streaming component"
      className="flex items-center gap-1.5 pt-0.5"
      data-slot="component-block-streaming-caret"
      role="status"
    >
      <span
        aria-hidden="true"
        className="tcb-stream-caret inline-block h-3.5 w-0.5 rounded-full bg-muted-foreground"
      />
    </div>
  );
}

export interface ComponentBlockViewProps {
  block: TranscriptBlock;
  provenance?: ComponentProvenance;
  live?: ComponentLiveState;
  actionFeedback?: ComponentActionFeedback;
  onAction?: (action: TranscriptAction) => boolean | void;
  nested?: boolean;
  streamingCaret?: boolean;
  extraChildren?: ReactNode;
  className?: string;
}

/** Wraps a block body in the sibling `sources` ↔ `markdown` and `draft` ↔ `actions` contexts. */
function BlockContexts({ root, children }: { root: TranscriptNode; children: ReactNode }) {
  const sources = collectSources(root);
  let wrapped = children;
  if (sources) wrapped = <SourcesProvider items={sources}>{wrapped}</SourcesProvider>;
  if (containsDraft(root)) wrapped = <DraftBodyProvider>{wrapped}</DraftBodyProvider>;
  return <>{wrapped}</>;
}

function BlockShell({ className, children }: { className: string; children: ReactNode }) {
  return (
    <div className={className}>
      <style href="transcript-component-block" precedence="default">
        {COMPONENT_BLOCK_CSS}
      </style>
      {children}
    </div>
  );
}

const CARD_SHELL_CLASS = "@container/card w-full max-w-[640px] min-w-0";

function cardHasHeader(
  props: CardNode["props"],
  live: ComponentLiveState,
  provenance?: ComponentProvenance
): boolean {
  return Boolean(
    props.title ||
    props.subtitle ||
    props.icon ||
    props.badge ||
    live.status === "connected" ||
    live.status === "paused" ||
    provenance?.sourceToolName
  );
}

/** With `extraChildren`, a trailing `actions` node renders after them so actions stay last. */
function splitTrailingActions(
  children: readonly TranscriptNode[],
  hasExtraChildren: boolean
): { body: readonly TranscriptNode[]; trailing: TranscriptNode | null } {
  const last = children[children.length - 1];
  if (hasExtraChildren && last?.type === "actions") {
    return { body: children.slice(0, -1), trailing: last };
  }
  return { body: children, trailing: null };
}

interface BlockBodyProps {
  ctx: RenderContext;
  provenance?: ComponentProvenance;
  live: ComponentLiveState;
  streamingCaret: boolean;
  extraChildren?: ReactNode;
  className?: string;
}

/** A block whose root is not a `card`: the root renders as the only body node. */
function RootBlockCard({
  root,
  ctx,
  provenance,
  live,
  streamingCaret,
  extraChildren,
  className,
}: BlockBodyProps & { root: TranscriptNode }) {
  return (
    <BlockShell className={cn(CARD_SHELL_CLASS, className)}>
      <Card className="gap-4 py-4" data-slot="component-block">
        <CardContent className="flex flex-col gap-4 px-4">
          <BlockContexts root={root}>
            {renderNode(root, ctx, root.id ?? "root")}
            {extraChildren}
            {streamingCaret ? <StreamingCaret /> : null}
          </BlockContexts>
        </CardContent>
        {provenance ? <ProvenanceFooter live={live} provenance={provenance} /> : null}
      </Card>
    </BlockShell>
  );
}

/** A block whose root is a `card`: header from the card props, children as body nodes. */
function CardBlock({
  root,
  ctx,
  provenance,
  live,
  streamingCaret,
  extraChildren,
  className,
}: BlockBodyProps & { root: CardNode }) {
  const children = root.children ?? [];
  const { body, trailing } = splitTrailingActions(children, Boolean(extraChildren));
  const hasBody = children.length > 0 || Boolean(extraChildren) || streamingCaret;

  return (
    <BlockShell className={cn(CARD_SHELL_CLASS, className)}>
      <Card className="gap-4 py-4" data-slot="component-block">
        {cardHasHeader(root.props, live, provenance) ? (
          <ComponentBlockHeader live={live} props={root.props} provenance={provenance} />
        ) : null}
        {hasBody ? (
          <CardContent className="flex flex-col gap-4 px-4">
            <BlockContexts root={root}>
              {body.map((child, index) => renderNode(child, ctx, child.id ?? `node-${index}`))}
              {extraChildren}
              {trailing ? renderNode(trailing, ctx, trailing.id ?? "trailing-actions") : null}
              {streamingCaret ? <StreamingCaret /> : null}
            </BlockContexts>
          </CardContent>
        ) : null}
        {provenance ? <ProvenanceFooter live={live} provenance={provenance} /> : null}
      </Card>
    </BlockShell>
  );
}

export function ComponentBlockView({
  block,
  provenance,
  live = { status: "none" },
  actionFeedback,
  onAction,
  nested = false,
  streamingCaret = false,
  extraChildren,
  className,
}: ComponentBlockViewProps) {
  const root = block.root;
  const ctx: RenderContext = {
    extensionStatus: provenance?.status ?? "active",
    actionFeedback,
    onAction,
  };

  if (nested && root.type === "card") {
    return (
      <BlockShell className={cn("min-w-0", className)}>
        <BlockContexts root={root}>
          <NestedCardSection ctx={ctx} node={root} provenance={provenance} />
        </BlockContexts>
      </BlockShell>
    );
  }

  const bodyProps: BlockBodyProps = {
    ctx,
    provenance,
    live,
    streamingCaret,
    extraChildren,
    className,
  };
  if (root.type !== "card") return <RootBlockCard root={root} {...bodyProps} />;
  return <CardBlock root={root} {...bodyProps} />;
}
