/**
 * Recursive node renderer for `ComponentBlock`. A node type outside the closed `TranscriptBlock
 * v1` vocabulary renders nothing, and its siblings still render.
 */
import type { ReactNode } from "react";

import { Blocks } from "../../../icons";
import { cn } from "../../../lib/utils";
import { BLOCK_SLOT_TYPE } from "./block-context";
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
import { useBlockSlots } from "./hooks/use-block-context";
import { NestedProvenanceMark } from "./provenance-footer";
import type { BlockNode, CardNode, ComponentProvenance, StackNode } from "./types";

export function BlockChildren({ nodes, prefix }: { nodes: readonly BlockNode[]; prefix: string }) {
  return (
    <>
      {keyedChildren(nodes, prefix).map(({ key, node }) => (
        <BlockNodeView key={key} node={node} path={key} />
      ))}
    </>
  );
}

function nestedMark(
  icon: string | undefined,
  provenance: ComponentProvenance | undefined
): ReactNode {
  const glyph = icon ? (
    <BlockIcon className="size-4" token={icon} />
  ) : provenance ? (
    <span className="inline-flex size-4 [&>svg]:size-full">
      {provenance.mark ?? <Blocks aria-hidden="true" />}
    </span>
  ) : null;
  if (!glyph) return null;
  if (provenance)
    return <NestedProvenanceMark provenance={provenance}>{glyph}</NestedProvenanceMark>;
  return (
    <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center text-muted-foreground">
      {glyph}
    </span>
  );
}

/**
 * A card inside a card: a hairline-divided section, never a second raised card. An extension
 * render nested in an `openui` fence passes its provenance: the mark names the extension.
 */
export function NestedCardSection({
  node,
  path,
  provenance,
}: {
  node: CardNode;
  path: string;
  provenance?: ComponentProvenance;
}) {
  const { title, subtitle, icon, badge } = node.props;
  const mark = nestedMark(icon, provenance);
  const hasMark = Boolean(mark);
  return (
    <section
      className="flex min-w-0 flex-col gap-3 border-t border-line-soft pt-3.5"
      data-slot="component-block-nested-card"
    >
      {title || subtitle || hasMark || badge ? (
        <div className="flex min-w-0 flex-col gap-1.5 @[360px]/card:flex-row @[360px]/card:items-start @[360px]/card:gap-2.5">
          <div className="flex min-w-0 flex-1 items-start gap-2.5">
            {mark}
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

/** A host-filled slot: an extension node of an `openui` fence. */
function BlockSlotView({ slot }: { slot: unknown }) {
  const slots = useBlockSlots();
  if (typeof slot !== "string") return null;
  return slots?.get(slot) ?? null;
}

/** Layout, text, and record nodes; every other node type goes to `DataNodeView`. */
export function BlockNodeView({ node, path }: { node: BlockNode; path: string }) {
  if ((node.type as string) === BLOCK_SLOT_TYPE) {
    return <BlockSlotView slot={(node as { slot?: unknown }).slot} />;
  }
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
