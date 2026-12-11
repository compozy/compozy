/**
 * Read-only Mention Graph (`@xyflow/react` + `@dagrejs/dagre`) for S10 Activity.
 * Top-to-bottom layout filling the available panel height (`flex-1`), centered cleanly with
 * uniform padding, muted-token contrast dimming (readable in both themes), and automatic
 * 24 px-on-screen avatar-only fitting for dense graphs (> 16 live members) on narrow panels.
 */
import "@xyflow/react/dist/style.css";

import { Network } from "@compozy/ui/icons";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  ReactFlowProvider,
  type EdgeTypes,
  type NodeTypes,
} from "@xyflow/react";
import { useRef, type KeyboardEvent } from "react";

import { Empty } from "@compozy/ui";

import { useCanvasTheme } from "../../always-on-agents-shared/use-canvas-theme";
import { selectMessagesByMember } from "../fixtures/selectors";
import type { SwarmMentionEdge, SwarmMessage, SwarmSnapshot } from "../model";
import {
  FLOW_TOKEN_STYLE,
  buildMentionGraphLayout,
  computeGraphViewport,
  type MentionFlowEdge,
  type MentionFlowNode,
} from "./graph-model";
import { useElementSize } from "./hooks/use-element-width";
import { useGraphNodeSelection } from "./hooks/use-graph-node-selection";
import { selectEdgeMessages } from "./matrix-model";
import { MentionGraphNode } from "./mention-graph-node";
import {
  MentionGraphControls,
  MentionGraphEdge,
  MentionGraphViewport,
} from "./mention-graph-parts";
import { PairMessagesSheet, type SelectedPairDescriptor } from "./pair-messages-sheet";

const MENTION_NODE_TYPES: NodeTypes = { mentionNode: MentionGraphNode };
const MENTION_EDGE_TYPES: EdgeTypes = { mentionEdge: MentionGraphEdge };

export interface MentionGraphProps {
  swarm: SwarmSnapshot;
  mentionEdges: readonly SwarmMentionEdge[];
  messages: readonly SwarmMessage[];
  playheadMs: number;
  showRetired: boolean;
  selectedEdgeId: string | null;
  onSelectEdgeId: (id: string | null) => void;
  reducedMotion: boolean;
}

type MentionGraphLayout = ReturnType<typeof buildMentionGraphLayout>;

/** Empty state before any member mentions another. */
function MentionGraphEmpty() {
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center p-6"
      data-testid="activity-graph-empty"
    >
      <Empty
        description="Mentions appear here as members reference each other in Messages."
        icon={Network}
        size="compact"
        title="Nobody has mentioned anyone yet."
      />
    </div>
  );
}

/** The sheet's subject: the selected edge pair, else the selected member's messages so far. */
function graphSelection(
  layout: MentionGraphLayout,
  ids: { edgeId: string | null; nodeId: string | null },
  messages: readonly SwarmMessage[],
  playheadMs: number
): { selection: SelectedPairDescriptor | null; pairMessages: SwarmMessage[] } {
  const edge = ids.edgeId ? layout.edges.find(item => item.id === ids.edgeId) : undefined;
  if (edge?.data) {
    return {
      selection: {
        kind: "edge",
        from: edge.data.from,
        to: edge.data.to,
        count: edge.data.weight,
        messageSeqs: edge.data.messageSeqs,
      },
      pairMessages: selectEdgeMessages(messages, edge.data),
    };
  }
  const node = !edge && ids.nodeId ? layout.nodes.find(item => item.id === ids.nodeId) : undefined;
  if (!node) return { selection: null, pairMessages: [] };
  return {
    selection: { kind: "node", from: node.data.name, count: node.data.totalMentions },
    pairMessages: selectMessagesByMember(messages, node.data.name).filter(
      msg => Date.parse(msg.time) <= playheadMs
    ),
  };
}

function layoutModeKey(layout: MentionGraphLayout): string {
  if (layout.avatarOnly) return "a";
  return layout.compact ? "c" : "r";
}

/** Changes whenever the fitted viewport must be recomputed. */
function graphLayoutKey(
  layout: MentionGraphLayout,
  showRetired: boolean,
  size: { width: number; height: number }
): string {
  return `${layoutModeKey(layout)}-${layout.nodes.length}-${layout.edges.length}-${showRetired ? "ret" : "live"}-${size.width}x${size.height}`;
}

export function MentionGraph({
  swarm,
  mentionEdges,
  messages,
  playheadMs,
  showRetired,
  selectedEdgeId,
  onSelectEdgeId,
  reducedMotion,
}: MentionGraphProps) {
  const canvasTheme = useCanvasTheme();
  const canvasBoxRef = useRef<HTMLDivElement>(null);
  const canvasSize = useElementSize(canvasBoxRef, { width: 480, height: 420 });
  const {
    hoveredNodeId,
    setHoveredNodeId,
    selectedNodeId,
    setSelectedNodeId,
    toggleNode,
    clearSelection,
  } = useGraphNodeSelection(onSelectEdgeId);

  const focusedNodeId = selectedEdgeId ? null : (selectedNodeId ?? hoveredNodeId);
  const layout = buildMentionGraphLayout({
    swarm,
    edges: mentionEdges,
    messages,
    playheadMs,
    showRetired,
    focusedNodeId,
    selectedEdgeId,
    reducedMotion,
    viewportWidth: canvasSize.width,
    onFocusNode: setHoveredNodeId,
    onSelectNode: toggleNode,
  });

  if (layout.nodes.length === 0) return <MentionGraphEmpty />;

  const { selection, pairMessages } = graphSelection(
    layout,
    { edgeId: selectedEdgeId, nodeId: selectedNodeId },
    messages,
    playheadMs
  );

  const targetViewport = computeGraphViewport({
    bounds: layout.bounds,
    viewportWidth: canvasSize.width,
    viewportHeight: canvasSize.height,
    avatarOnly: layout.avatarOnly,
  });
  const layoutKey = graphLayoutKey(layout, showRetired, canvasSize);

  // Escape inside the canvas clears the node or edge selection.
  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape") return;
    if (!selectedEdgeId && !selectedNodeId) return;
    event.stopPropagation();
    clearSelection();
  };

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-avatar-only={layout.avatarOnly ? "true" : undefined}
      data-compact={layout.compact ? "true" : undefined}
      data-slot="swarm-mention-graph"
    >
      <div
        className="relative min-h-56 w-full flex-1"
        data-testid="mention-graph-box"
        ref={canvasBoxRef}
      >
        <ReactFlowProvider>
          <ReactFlow<MentionFlowNode, MentionFlowEdge>
            forceColorMode={canvasTheme}
            data-testid="mention-graph-canvas"
            defaultViewport={targetViewport}
            deleteKeyCode={null}
            edgeTypes={MENTION_EDGE_TYPES}
            edges={layout.edges}
            edgesReconnectable={false}
            elementsSelectable
            maxZoom={1.6}
            minZoom={0.45}
            nodeTypes={MENTION_NODE_TYPES}
            nodes={layout.nodes}
            nodesConnectable={false}
            nodesDraggable={false}
            onKeyDown={handleKeyDown}
            onEdgeClick={(_event, edge) => {
              setSelectedNodeId(null);
              onSelectEdgeId(selectedEdgeId === edge.id ? null : edge.id);
            }}
            onNodeClick={(_event, node) => toggleNode(node.id)}
            onNodeMouseEnter={(_event, node) => setHoveredNodeId(node.id)}
            onNodeMouseLeave={() => setHoveredNodeId(null)}
            onPaneClick={clearSelection}
            panOnDrag
            proOptions={{ hideAttribution: true }}
            style={FLOW_TOKEN_STYLE}
          >
            <Background className="opacity-60" gap={22} size={1} variant={BackgroundVariant.Dots} />
            <MentionGraphViewport layoutKey={layoutKey} viewport={targetViewport} />
            <MentionGraphControls defaultViewport={targetViewport} reducedMotion={reducedMotion} />
          </ReactFlow>
        </ReactFlowProvider>
      </div>

      {selection ? (
        <PairMessagesSheet messages={pairMessages} onClose={clearSelection} selection={selection} />
      ) : null}
    </div>
  );
}
