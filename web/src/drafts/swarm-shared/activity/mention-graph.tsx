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
import { useRef, useState, type KeyboardEvent } from "react";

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
import { selectEdgeMessages } from "./matrix-model";
import {
  MentionGraphControls,
  MentionGraphEdge,
  MentionGraphNode,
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
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);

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
    onSelectNode: id => {
      onSelectEdgeId(null);
      setSelectedNodeId(prev => (prev === id ? null : id));
    },
  });

  if (layout.nodes.length === 0) {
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

  const selectedFlowEdge = selectedEdgeId
    ? layout.edges.find(edge => edge.id === selectedEdgeId)
    : undefined;
  const selectedFlowNode =
    !selectedFlowEdge && selectedNodeId
      ? layout.nodes.find(node => node.id === selectedNodeId)
      : undefined;

  let selection: SelectedPairDescriptor | null = null;
  let pairMessages: SwarmMessage[] = [];
  if (selectedFlowEdge?.data) {
    selection = {
      kind: "edge",
      from: selectedFlowEdge.data.from,
      to: selectedFlowEdge.data.to,
      count: selectedFlowEdge.data.weight,
      messageSeqs: selectedFlowEdge.data.messageSeqs,
    };
    pairMessages = selectEdgeMessages(messages, selectedFlowEdge.data);
  } else if (selectedFlowNode) {
    selection = {
      kind: "node",
      from: selectedFlowNode.data.name,
      count: selectedFlowNode.data.totalMentions,
    };
    pairMessages = selectMessagesByMember(messages, selectedFlowNode.data.name).filter(
      msg => Date.parse(msg.time) <= playheadMs
    );
  }

  const targetViewport = computeGraphViewport({
    bounds: layout.bounds,
    viewportWidth: canvasSize.width,
    viewportHeight: canvasSize.height,
    avatarOnly: layout.avatarOnly,
  });
  const layoutKey = `${layout.avatarOnly ? "a" : layout.compact ? "c" : "r"}-${layout.nodes.length}-${layout.edges.length}-${showRetired ? "ret" : "live"}-${canvasSize.width}x${canvasSize.height}`;

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape") return;
    if (!selectedEdgeId && !selectedNodeId) return;
    event.stopPropagation();
    onSelectEdgeId(null);
    setSelectedNodeId(null);
  };

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-avatar-only={layout.avatarOnly ? "true" : undefined}
      data-compact={layout.compact ? "true" : undefined}
      data-slot="swarm-mention-graph"
      onKeyDown={handleKeyDown}
    >
      <div
        className="relative min-h-56 w-full flex-1"
        data-testid="mention-graph-box"
        ref={canvasBoxRef}
      >
        <ReactFlowProvider>
          <ReactFlow<MentionFlowNode, MentionFlowEdge>
            colorMode={canvasTheme}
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
            onEdgeClick={(_event, edge) => {
              setSelectedNodeId(null);
              onSelectEdgeId(selectedEdgeId === edge.id ? null : edge.id);
            }}
            onNodeClick={(_event, node) => {
              onSelectEdgeId(null);
              setSelectedNodeId(prev => (prev === node.id ? null : node.id));
            }}
            onNodeMouseEnter={(_event, node) => setHoveredNodeId(node.id)}
            onNodeMouseLeave={() => setHoveredNodeId(null)}
            onPaneClick={() => {
              onSelectEdgeId(null);
              setSelectedNodeId(null);
            }}
            panOnDrag
            proOptions={{ hideAttribution: true }}
            style={FLOW_TOKEN_STYLE}
          >
            <Background
              className="opacity-60"
              gap={22}
              size={1}
              variant={BackgroundVariant.Dots}
            />
            <MentionGraphViewport layoutKey={layoutKey} viewport={targetViewport} />
            <MentionGraphControls defaultViewport={targetViewport} reducedMotion={reducedMotion} />
          </ReactFlow>
        </ReactFlowProvider>
      </div>

      {selection ? (
        <PairMessagesSheet
          messages={pairMessages}
          onClose={() => {
            onSelectEdgeId(null);
            setSelectedNodeId(null);
          }}
          selection={selection}
        />
      ) : null}
    </div>
  );
}
