/**
 * Recursive node renderer for `ComponentBlock`. A node type outside the closed `TranscriptBlock
 * v1` vocabulary renders nothing, and its siblings still render.
 */
import { cn } from "../../../lib/utils";
import { BlockIcon } from "./block-icon";
import {
  GRID_COLUMNS_CLASS,
  STACK_GAP_CLASS,
  childNodes,
  isAllStats,
  keyedChildren,
} from "./component-block-tree";
import { ActionsNodeView } from "./nodes/actions-node";
import { BadgeNodeView } from "./nodes/badge-node";
import { BreakdownNodeView } from "./nodes/breakdown-node";
import { ChartNodeView } from "./nodes/chart-node";
import { ChoiceNodeView } from "./nodes/choice-node";
import { DraftNodeView } from "./nodes/draft-node";
import { GalleryNodeView } from "./nodes/gallery-node";
import { ImageNodeView } from "./nodes/image-node";
import { ListNodeView } from "./nodes/list-node";
import { MarkdownNodeView } from "./nodes/markdown-node";
import { MetadataNodeView } from "./nodes/metadata-node";
import { ProgressNodeView } from "./nodes/progress-node";
import { SourcesNodeView } from "./nodes/sources-node";
import { StatNodeView, StatStripView } from "./nodes/stat-node";
import { TableNodeView } from "./nodes/table-node";
import { TextNodeView } from "./nodes/text-node";
import { TimelineNodeView } from "./nodes/timeline-node";
import type { BlockNode, CardNode, StackNode } from "./types";

export function BlockChildren({ nodes, prefix }: { nodes: readonly BlockNode[]; prefix: string }) {
  return (
    <>
      {keyedChildren(nodes, prefix).map(({ key, node }) => (
        <BlockNodeView key={key} node={node} path={key} />
      ))}
    </>
  );
}

/** A card inside a card: a hairline-divided section, never a second raised card. */
function NestedCardSection({ node, path }: { node: CardNode; path: string }) {
  const { title, subtitle, icon, badge } = node.props;
  const hasMark = Boolean(icon);
  return (
    <section
      className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-3.5"
      data-slot="component-block-nested-card"
    >
      {title || subtitle || icon || badge ? (
        <div className="flex min-w-0 flex-col gap-1.5 @[360px]/card:flex-row @[360px]/card:items-start @[360px]/card:gap-2.5">
          <div className="flex min-w-0 flex-1 items-start gap-2.5">
            {hasMark ? (
              <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-muted-foreground">
                <BlockIcon className="size-4" token={icon} />
              </span>
            ) : null}
            <div className="min-w-0 flex-1">
              {title ? (
                <h4 className="text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
                  {title}
                </h4>
              ) : null}
              {subtitle ? (
                <div className="text-meta leading-4 text-muted-foreground [overflow-wrap:anywhere]">
                  {subtitle}
                </div>
              ) : null}
            </div>
          </div>
          {badge ? (
            <div
              className={cn("max-w-full min-w-0 shrink-0", hasMark && "pl-7.5 @[360px]/card:pl-0")}
            >
              <BadgeNodeView label={badge.label} tone={badge.tone} />
            </div>
          ) : null}
        </div>
      ) : null}
      <BlockChildren nodes={childNodes(node)} prefix={path} />
    </section>
  );
}

function StackView({ node, path }: { node: StackNode; path: string }) {
  const children = childNodes(node);
  if (children.length === 0) return null;
  const direction = node.props.direction ?? "vertical";
  const gap = STACK_GAP_CLASS[node.props.gap] ?? STACK_GAP_CLASS.md;
  const columns = node.props.columns;
  if (direction === "horizontal" && isAllStats(children)) {
    return <StatStripView columns={columns} stats={[...children]} />;
  }
  if (columns && GRID_COLUMNS_CLASS[columns]) {
    return (
      <div
        className={cn("grid min-w-0", GRID_COLUMNS_CLASS[columns], gap)}
        data-slot="component-block-grid"
      >
        <BlockChildren nodes={children} prefix={path} />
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
    >
      <BlockChildren nodes={children} prefix={path} />
    </div>
  );
}

type DataNode = Extract<
  BlockNode,
  {
    type:
      | "progress"
      | "image"
      | "chart"
      | "breakdown"
      | "list"
      | "timeline"
      | "gallery"
      | "draft"
      | "sources"
      | "choice";
  }
>;

/** Data and visualization nodes. A type outside the vocabulary renders nothing. */
function DataNodeView({ node }: { node: DataNode }) {
  switch (node.type) {
    case "progress":
      return <ProgressNodeView {...node.props} />;
    case "image":
      return <ImageNodeView {...node.props} />;
    case "chart":
      return <ChartNodeView {...node.props} />;
    case "breakdown":
      return <BreakdownNodeView {...node.props} />;
    case "list":
      return <ListNodeView {...node.props} />;
    case "timeline":
      return <TimelineNodeView {...node.props} />;
    case "gallery":
      return <GalleryNodeView {...node.props} />;
    case "draft":
      return <DraftNodeView {...node.props} />;
    case "sources":
      return <SourcesNodeView {...node.props} />;
    case "choice":
      return <ChoiceNodeView {...node.props} />;
    default:
      return null;
  }
}

/** Layout, text, and record nodes; every other node type goes to `DataNodeView`. */
export function BlockNodeView({ node, path }: { node: BlockNode; path: string }) {
  switch (node.type) {
    case "card":
      return <NestedCardSection node={node} path={path} />;
    case "stack":
      return <StackView node={node} path={path} />;
    case "text":
      return <TextNodeView {...node.props} />;
    case "markdown":
      return <MarkdownNodeView {...node.props} />;
    case "badge":
      return <BadgeNodeView {...node.props} />;
    case "metadata":
      return <MetadataNodeView {...node.props} />;
    case "table":
      return <TableNodeView {...node.props} />;
    case "stat":
      return <StatNodeView {...node.props} />;
    case "actions":
      return <ActionsNodeView items={node.props.items} />;
    default:
      return <DataNodeView node={node} />;
  }
}
