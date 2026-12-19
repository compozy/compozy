import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import "@xyflow/react/style.css";

import {
  Button,
  Empty,
  Eyebrow,
  cn,
  PillGroup,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@compozy/ui";
import { ArrowRight, Network } from "@compozy/ui/icons";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import { useEffect, useId, useRef, type CSSProperties, type Ref } from "react";

import { useThemePreference } from "@/systems/theme";

import { usePanelGraphBlock, type PanelGraphView } from "../../hooks/use-panel-graph-block";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { formatGraphWeight } from "../../lib/panel-format";
import {
  panelGraphSheetMentionCount,
  type PanelGraphLayout,
  type PanelGraphSelection,
} from "../../lib/panel-graph-layout";
import type { PanelGraphLink } from "../../lib/panel-graph-links";
import type { PanelBlock, PanelNode } from "../../types";
import { PanelGraphEdgeView, PanelGraphNodeView } from "./graph-elements";
import { GraphMessageSheet } from "./graph-message-sheet";
import { ActivityMember } from "./graph-member";
import { PanelMemberAvatar } from "./panel-member-avatar";

// The Loop editor's token mapping, so both read-only canvases share one look.
const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

const NODE_TYPES: NodeTypes = { panelNode: PanelGraphNodeView };
const EDGE_TYPES: EdgeTypes = { panelEdge: PanelGraphEdgeView };

function nodeTitle(nodes: readonly PanelNode[], id: string): string {
  return nodes.find(node => node.id === id)?.title ?? id;
}

function GraphTable({
  label,
  nodes,
  links,
  selectedKey,
  onSelect,
}: {
  label: string;
  nodes: readonly PanelNode[];
  links: readonly PanelGraphLink[];
  selectedKey: string | null;
  onSelect: (link: PanelGraphLink) => void;
}) {
  const locale = useLocale();

  const max = Math.max(1, ...links.map(link => link.weight));
  return (
    <div className="max-h-[min(46vh,26rem)] overflow-y-auto" data-slot="panel-graph-table">
      <Table className="table-fixed" overflowX="hidden" aria-label={label}>
        <TableHeader>
          <TableRow>
            <TableHead>{m.panels_from({}, { locale })}</TableHead>
            <TableHead>{m.panels_to({}, { locale })}</TableHead>
            <TableHead className="w-1/4 text-right">{m.panels_count({}, { locale })}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {links.map(link => (
            <TableRow
              className="relative focus-within:bg-surface-2"
              data-graph-link={link.key}
              data-state={selectedKey === link.key ? "selected" : undefined}
              key={link.key}
            >
              <TableCell className="font-medium text-fg-strong">
                <button
                  aria-pressed={selectedKey === link.key}
                  className="block max-w-full truncate rounded-xs text-left outline-none after:absolute after:inset-0 focus-visible:shadow-focus-ring"
                  aria-description={m.panels_to_value_count_detail1(
                    { value: nodeTitle(nodes, link.to), detail1: formatGraphWeight(link.weight) },
                    { locale }
                  )}
                  title={`${nodeTitle(nodes, link.from)} → ${nodeTitle(nodes, link.to)}`}
                  onClick={() => onSelect(link)}
                  type="button"
                >
                  {nodeTitle(nodes, link.from)}
                </button>
              </TableCell>
              <TableCell className="text-fg">
                <span className="flex items-center gap-1.5">
                  <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                  <span className="truncate">{nodeTitle(nodes, link.to)}</span>
                </span>
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {formatGraphWeight(link.weight)}
                <span aria-hidden="true" className="mt-1 block h-0.5 rounded-pill bg-surface-2">
                  <span
                    className="ml-auto block h-full rounded-pill bg-brand-strong/85"
                    style={{ width: `${(100 * Math.max(0, link.weight)) / max}%` }}
                  />
                </span>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/** A keyboard route to the busiest directed links even when the canvas is crowded. */
function GraphRoutes({
  partial,
  links,
  nodes,
  selectedKey,
  onSelect,
}: {
  partial: boolean;
  links: readonly PanelGraphLink[];
  nodes: readonly PanelNode[];
  selectedKey: string | null;
  onSelect: (link: PanelGraphLink) => void;
}) {
  const locale = useLocale();

  const ranked = [...links].sort((a, b) => b.weight - a.weight).slice(0, 4);
  const max = Math.max(1, ranked[0]?.weight ?? 0);
  return (
    <section
      aria-label={m.panels_top_links({}, { locale })}
      className="flex min-w-0 flex-col gap-1"
    >
      <Eyebrow>
        {partial
          ? m.panels_top_links_in_this_window({}, { locale })
          : m.panels_top_links({}, { locale })}
      </Eyebrow>
      {ranked.map(link => {
        const from = nodeTitle(nodes, link.from);
        const to = nodeTitle(nodes, link.to);
        const count = formatGraphWeight(link.weight);
        return (
          <button
            type="button"
            key={link.key}
            aria-pressed={selectedKey === link.key}
            aria-label={m.panels_from_to_to_count_unit(
              {
                from,
                to,
                count,
                unit:
                  link.weight === 1
                    ? m.panels_mention({}, { locale })
                    : m.panels_mentions({}, { locale }),
              },
              { locale }
            )}
            className="grid min-w-0 grid-cols-[1fr_auto_1fr_18%_auto] items-center gap-2 rounded-xs py-1.5 text-left text-meta outline-none hover:bg-canvas-soft focus-visible:shadow-focus-ring aria-pressed:bg-surface-2"
            onClick={() => onSelect(link)}
          >
            <span className="flex min-w-0 items-center gap-1.5">
              <PanelMemberAvatar name={from} size={18} />
              <span className="truncate" title={from}>
                {from}
              </span>
            </span>
            <ArrowRight aria-hidden="true" className="size-3.5 text-subtle" />
            <span className="flex min-w-0 items-center gap-1.5">
              <PanelMemberAvatar name={to} size={18} />
              <span className="truncate" title={to}>
                {to}
              </span>
            </span>
            <span aria-hidden="true" className="h-1 rounded-pill bg-surface-2">
              <span
                className={cn(
                  "block h-full rounded-pill",
                  selectedKey === link.key ? "bg-brand-strong" : "bg-brand-strong/75"
                )}
                style={{ width: `${(Math.max(0, link.weight) / max) * 100}%` }}
              />
            </span>
            <span className="min-w-5 text-right font-mono text-micro text-fg-2 tabular-nums">
              {count}
            </span>
          </button>
        );
      })}
    </section>
  );
}

function SelectionLine({
  paired,
  nodes,
  selection,
  links,
  onOpenSession,
}: {
  paired: boolean;
  nodes: readonly PanelNode[];
  selection: PanelGraphSelection;
  links: readonly PanelGraphLink[];
  onOpenSession?: (sessionId: string) => void;
}) {
  const locale = useLocale();

  const { inspectMember } = usePanelBlockHost();
  const link = links.find(entry => entry.key === selection.edgeKey);
  const node = nodes.find(entry => entry.id === selection.nodeId);
  if (!link && !node) return null;
  const sessionId = node?.session_id;
  if (paired && !inspectMember) return null;
  if (inspectMember) {
    const members = link ? nodes.filter(n => n.id === link.from || n.id === link.to) : [node];
    return (
      <div className="flex flex-wrap items-center gap-3 text-meta empty:hidden">
        {members.map(member => (
          <ActivityMember key={member?.id} member={member} />
        ))}
      </div>
    );
  }
  return (
    <div
      className="flex items-center justify-between gap-2 border-t border-line-soft pt-2 text-meta"
      role="status"
    >
      <span className="min-w-0 truncate font-medium text-fg-strong">
        {link ? `${nodeTitle(nodes, link.from)} → ${nodeTitle(nodes, link.to)}` : node?.title}
      </span>
      {link ? (
        <span className="shrink-0 text-micro text-subtle tabular-nums">
          {formatGraphWeight(link.weight)}
        </span>
      ) : sessionId && onOpenSession ? (
        <Button onClick={() => onOpenSession(sessionId)} size="xs" type="button" variant="quiet">
          {m.panels_open_session({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function GraphViewBar({
  view,
  onViewChange,
  nodeCount,
  layout,
}: {
  view: PanelGraphView;
  onViewChange: (view: PanelGraphView) => void;
  nodeCount: number;
  layout: PanelGraphLayout;
}) {
  const locale = useLocale();
  const viewItems: ReadonlyArray<{ value: PanelGraphView; label: string }> = [
    { value: "graph", label: m.panels_graph({}, { locale }) },
    { value: "table", label: m.panels_table({}, { locale }) },
  ];

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <PillGroup
        aria-label={m.panels_graph_view({}, { locale })}
        items={viewItems}
        onChange={onViewChange}
        size="sm"
        value={view}
      />
      <span className="text-micro text-subtle tabular-nums">
        {plural(nodeCount, m.panels_node({}, { locale }), m.panels_nodes({}, { locale }))} ·{" "}
        {plural(
          layout.links.length,
          m.panels_link({}, { locale }),
          m.panels_links_count({}, { locale })
        )}
        {layout.compact ? m.panels_compact({}, { locale }) : ""}
      </span>
    </div>
  );
}

function GraphCanvas({
  label,
  layout,
  canvasWidth,
  measureRef,
  onSelectLink,
  onSelectNode,
  onHoverNode,
  onClear,
}: {
  label: string;
  layout: PanelGraphLayout;
  canvasWidth: number;
  measureRef: Ref<HTMLElement>;
  onSelectLink: (link: PanelGraphLink) => void;
  onSelectNode: (id: string) => void;
  onHoverNode: (id: string | null) => void;
  onClear: () => void;
}) {
  const { resolvedTheme } = useThemePreference();
  const canvasId = useId();
  const radial = layout.nodes[0]?.data.radial === true;
  // React Flow measures the avatar only. Labels extend up to 26px beyond it, and
  // v13 takes numeric padding in whole CSS pixels, not a fraction of the viewport.
  const fitOptions = {
    padding: radial || layout.density === "avatar" ? 32 : 12,
    minZoom: 0.15,
    maxZoom: 1.05,
  };
  const refit = useRef<(() => void) | null>(null);
  useEffect(() => {
    // fitView handles mount. The flow's own resize observer updates dimensions only.
    if (canvasWidth > 0) refit.current?.();
  }, [canvasWidth]);
  const canvasHeight = radial
    ? layout.height
    : Math.max(200, Math.min(layout.compact ? 360 : 280, layout.height + 16));
  return (
    <figure
      aria-label={label}
      className="relative m-0 w-full overflow-hidden border-y border-line-soft bg-canvas"
      onFocus={event => {
        const target = event.target;
        if (target.classList.contains("react-flow__node"))
          onHoverNode(target.getAttribute("data-id"));
      }}
      onBlur={() => onHoverNode(null)}
      onKeyDownCapture={event => {
        if (event.key !== "Enter" && event.key !== " ") return;
        const target = event.target;
        if (!(target instanceof Element)) return;
        const id = target.getAttribute("data-id");
        if (!id) return;
        // React Flow's default keyboard selection does not call its click handlers.
        if (target.classList.contains("react-flow__node")) onSelectNode(id);
        else if (target.classList.contains("react-flow__edge")) {
          const link = layout.links.find(entry => entry.key === id);
          if (link) onSelectLink(link);
        } else return;
        event.preventDefault();
        event.stopPropagation();
      }}
      data-slot="panel-graph-canvas"
      ref={measureRef}
      style={{ ...FLOW_TOKEN_STYLE, height: canvasHeight }}
    >
      <ReactFlow
        id={canvasId}
        deleteKeyCode={null}
        zoomOnScroll={false}
        preventScrolling={false}
        edgeTypes={EDGE_TYPES}
        edges={layout.edges}
        edgesReconnectable={false}
        elementsSelectable
        fitView
        fitViewOptions={fitOptions}
        onInit={flow => {
          refit.current = () => void flow.fitView(fitOptions);
        }}
        forceColorMode={resolvedTheme}
        maxZoom={1.5}
        minZoom={0.15}
        nodeTypes={NODE_TYPES}
        nodes={layout.nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onEdgeClick={(_event, edge) => {
          const link = layout.links.find(entry => entry.key === edge.id);
          if (link) onSelectLink(link);
        }}
        onNodeClick={(_event, node) => onSelectNode(node.id)}
        onNodeMouseEnter={(_event, node) => onHoverNode(node.id)}
        onNodeMouseLeave={() => onHoverNode(null)}
        onPaneClick={onClear}
        proOptions={{ hideAttribution: true }}
      >
        <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>
    </figure>
  );
}

/**
 * `graph`: a read-only canvas of nodes and weighted edges (US-023 AC-3, AC-4). Over 16 nodes it
 * uses the compact layout; when names cannot fit it shows avatars only, with the name on hover.
 * The table alternative lists every edge with the same counts. Selecting a node or an edge sends
 * a `focus` event, so the program can filter other blocks to it.
 */
export function GraphBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const graph = usePanelGraphBlock(block);
  const { feed, layout, nodes, selection } = graph;
  const partial =
    !!block.window && (block.window.first > 1 || block.window.last < block.window.total);

  if (layout.links.length === 0) {
    return (
      <div data-slot="panel-graph-block">
        <Empty
          icon={Network}
          size="compact"
          title={block.text || m.panels_no_links_yet({}, { locale })}
        />
      </div>
    );
  }

  return (
    <div
      className="flex min-w-0 flex-col gap-2"
      data-density={layout.density}
      data-slot="panel-graph-block"
      onKeyDown={graph.onKeyDown}
    >
      {graph.viewOwned ? null : (
        <GraphViewBar
          layout={layout}
          nodeCount={nodes.length}
          onViewChange={graph.setView}
          view={graph.view}
        />
      )}

      {graph.view === "table" ? (
        <GraphTable
          label={graph.label}
          links={layout.links}
          nodes={nodes}
          onSelect={graph.selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : (
        <GraphCanvas
          key={`${layout.density}-${nodes.length}`}
          label={graph.label}
          layout={layout}
          measureRef={graph.measureRef}
          canvasWidth={graph.canvasWidth}
          onClear={graph.clear}
          onHoverNode={graph.hoverNode}
          onSelectLink={graph.selectLink}
          onSelectNode={graph.selectNode}
        />
      )}

      {feed ? (
        <GraphMessageSheet
          nodes={nodes}
          feed={feed}
          mentionCount={panelGraphSheetMentionCount(feed, layout.links)}
          partial={partial}
          onClose={graph.clear}
          onName={name => {
            if (selection.nodeId !== name && nodes.some(node => node.id === name)) {
              graph.selectNode(name);
            }
          }}
        />
      ) : null}
      {graph.viewOwned && graph.view === "graph" ? (
        <GraphRoutes
          partial={partial}
          links={layout.links}
          nodes={nodes}
          onSelect={graph.selectLink}
          selectedKey={selection.edgeKey}
        />
      ) : null}
      {feed ? null : (
        <SelectionLine
          paired={graph.viewOwned}
          links={layout.links}
          nodes={nodes}
          onOpenSession={graph.onOpenSession}
          selection={selection}
        />
      )}
    </div>
  );
}
