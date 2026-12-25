import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { NodeChangeset, ReactFlowProvider, useReactFlowStoreApi } from "@xyflow/react";
import { MotionConfig } from "motion/react";
import type { MouseEventHandler, ReactElement, ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const setCenter = vi.fn();
const getZoom = vi.fn(() => 1);
const screenToFlowPosition = vi.fn((point: { x: number; y: number }) => point);

interface CapturedReactFlowProps {
  nodes?: EditorNode[];
  edges?: readonly unknown[];
  onNodesChange?: (changes: NodeChangeset<EditorNode>) => void;
  children?: ReactNode;
  deleteKeyCode?: string | string[] | null;
  onDoubleClickCapture?: MouseEventHandler<HTMLDivElement>;
}

let capturedReactFlowProps: CapturedReactFlowProps = {};

vi.mock("@xyflow/react", async importOriginal => {
  const actual = await importOriginal<typeof import("@xyflow/react")>();
  return {
    ...actual,
    Background: () => null,
    ReactFlow: (props: CapturedReactFlowProps) => {
      capturedReactFlowProps = props;
      return (
        <div onDoubleClickCapture={props.onDoubleClickCapture}>
          <div className="react-flow__pane" data-testid="react-flow-pane" />
          {props.children}
        </div>
      );
    },
    useReactFlow: () => ({ ...actual.useReactFlow(), getZoom, screenToFlowPosition, setCenter }),
  };
});

import type { EditorNode } from "../../lib/codec";
import { LoopEditorCanvas } from "../editor/loop-editor-canvas";

function editorNode(id: string, label = id): EditorNode {
  return {
    id,
    type: "loopNode",
    position: { x: 40, y: 80 },
    data: {
      raw: { id, class: "action", kind: "run-agent", label },
      nodeClass: "action",
      kind: "run-agent",
      hasError: false,
    },
  };
}

const noop = () => undefined;

function renderCanvas(canvas: ReactElement) {
  return render(canvas, { wrapper: ReactFlowProvider });
}

function renderViewport(nodes: EditorNode[], selectedNodeId: string | null) {
  return renderHook(() => useReactFlowStoreApi().viewportStore, {
    wrapper: ({ children }) => (
      <ReactFlowProvider initialNodes={nodes} initialWidth={1100} initialHeight={600}>
        {children}
        <LoopEditorCanvas
          edges={[]}
          nodes={nodes}
          onConnect={noop}
          onEdgesChange={noop}
          onNodesChange={noop}
          onSelectNode={noop}
          readOnly={false}
          revealSeq={0}
          selectedNodeId={selectedNodeId}
        />
      </ReactFlowProvider>
    ),
  });
}

describe("LoopEditorCanvas reveal", () => {
  beforeEach(() => {
    setCenter.mockClear();
  });

  it("Should keep other cards and edges stable until the drag commits", () => {
    const nodes = [editorNode("a"), editorNode("b")];
    const onNodesChange = vi.fn();
    renderCanvas(
      <LoopEditorCanvas
        edges={[]}
        nodes={nodes}
        onConnect={noop}
        onEdgesChange={noop}
        onNodesChange={onNodesChange}
        onSelectNode={noop}
        readOnly={false}
        revealSeq={0}
        selectedNodeId={null}
      />
    );
    const stationary = capturedReactFlowProps.nodes?.[1];
    const edges = capturedReactFlowProps.edges;
    const move = (x: number, dragging: boolean) =>
      act(() => {
        capturedReactFlowProps.onNodesChange?.(
          new NodeChangeset<EditorNode>([
            { id: "a", type: "position", position: { x, y: 80 }, dragging },
          ])
        );
      });
    move(75, true);
    expect(capturedReactFlowProps.nodes?.[0].position.x).toBe(75);
    expect(capturedReactFlowProps.nodes?.[1]).toBe(stationary);
    expect(capturedReactFlowProps.edges).toBe(edges);
    expect(onNodesChange).not.toHaveBeenCalled();
    move(90, false);
    expect(onNodesChange).toHaveBeenCalledExactlyOnceWith([
      { id: "a", type: "position", position: { x: 90, y: 80 }, dragging: false },
    ]);
  });

  it("Should not re-center when node data changes after a reveal", () => {
    const first = [editorNode("review")];
    const { rerender } = renderCanvas(
      <LoopEditorCanvas
        edges={[]}
        nodes={first}
        onConnect={noop}
        onEdgesChange={noop}
        onNodesChange={noop}
        onSelectNode={noop}
        readOnly={false}
        revealSeq={1}
        selectedNodeId="review"
      />
    );
    expect(setCenter).toHaveBeenCalledTimes(1);

    rerender(
      <LoopEditorCanvas
        edges={[]}
        nodes={[editorNode("review", "review (renamed)")]}
        onConnect={noop}
        onEdgesChange={noop}
        onNodesChange={noop}
        onSelectNode={noop}
        readOnly={false}
        revealSeq={1}
        selectedNodeId="review"
      />
    );
    expect(setCenter).toHaveBeenCalledTimes(1);
  });

  it("Should reveal a node immediately under reduced motion", () => {
    renderCanvas(
      <MotionConfig reducedMotion="always">
        <LoopEditorCanvas
          edges={[]}
          nodes={[editorNode("review")]}
          onConnect={noop}
          onEdgesChange={noop}
          onNodesChange={noop}
          onSelectNode={noop}
          readOnly={false}
          revealSeq={1}
          selectedNodeId="review"
        />
      </MotionConfig>
    );
    expect(setCenter).toHaveBeenCalledWith(134, 128, { duration: 0, zoom: 1 });
  });

  it("Should recover a displaced node at the current zoom only when the last node leaves view", () => {
    const nodes = [
      { ...editorNode("hidden"), hidden: true, measured: { width: 188, height: 96 } },
      {
        ...editorNode("review"),
        position: { x: 780, y: 280 },
        measured: { width: 188, height: 96 },
      },
    ];
    const { result, unmount } = renderViewport(nodes, null);
    const viewport = result.current;
    // A deliberate pan to blank space must survive a resize.
    act(() => viewport.setState({ transform: [1200, -50, 0.75] }));
    act(() => viewport.setState({ width: 900 }));
    // Review starts at screen x=685. Even a sliver of it is enough to preserve the pan.
    act(() => viewport.setState({ transform: [100, -50, 0.75] }));
    act(() => viewport.setState({ width: 700 }));
    expect(setCenter).not.toHaveBeenCalled();

    act(() => viewport.setState({ width: 640 }));
    expect(setCenter).toHaveBeenCalledExactlyOnceWith(874, 328, { zoom: 0.75 });

    // Opening a rail below the graph can remove the last visible node vertically.
    act(() => viewport.setState({ width: 1100 }));
    act(() => viewport.setState({ height: 180 }));
    expect(setCenter).toHaveBeenCalledTimes(1);
    act(() => viewport.setState({ height: 140 }));
    expect(setCenter).toHaveBeenCalledTimes(2);

    unmount();
    viewport.setState({ height: 600 });
    viewport.setState({ width: 360 });
    expect(setCenter).toHaveBeenCalledTimes(2);
  });

  it("Should recover a displaced selection when only an edge of another node survives", () => {
    const nodes = [
      {
        ...editorNode("backlog"),
        position: { x: 40, y: 1060 },
        measured: { width: 188, height: 96 },
      },
      {
        ...editorNode("review"),
        position: { x: 1800, y: 280 },
        measured: { width: 188, height: 96 },
      },
    ];
    const { result } = renderViewport(nodes, "review");
    const viewport = result.current;
    act(() => viewport.setState({ transform: [0, 0, 0.4] }));
    // Backlog remains fully visible, so losing review alone preserves the pan.
    act(() => viewport.setState({ width: 640 }));
    expect(setCenter).not.toHaveBeenCalled();
    // Shrinking again with review already offscreen must not recall it.
    act(() => viewport.setState({ height: 440 }));
    expect(setCenter).not.toHaveBeenCalled();

    act(() => viewport.setState({ width: 1100 }));
    // The selected node begins at x=720. Preserve it even when partially visible.
    act(() => viewport.setState({ width: 740 }));
    expect(setCenter).not.toHaveBeenCalled();
    // Only the top 16px of backlog now intersect the viewport.
    act(() => viewport.setState({ width: 640 }));
    expect(setCenter).toHaveBeenCalledExactlyOnceWith(1894, 328, { zoom: 0.4 });
  });

  it("Should recover the selection when the only visible node is clipped below its center", () => {
    const nodes = [
      {
        ...editorNode("backlog"),
        position: { x: 808, y: 28 },
        measured: { width: 188, height: 74 },
      },
      {
        ...editorNode("apply-migration"),
        position: { x: 1328, y: 152 },
        measured: { width: 188, height: 40 },
      },
    ];
    const { result } = renderViewport(nodes, "apply-migration");
    // At 1100px the inspector sits beside the canvas. At 640px it moves below.
    act(() => result.current.setState({ width: 780, height: 744, transform: [-22.8, 296.4, 0.4] }));
    expect(setCenter).not.toHaveBeenCalled();
    // Backlog's center is at y=322.4, but its bottom is at y=337.2.
    act(() => result.current.setState({ width: 640, height: 328 }));
    expect(setCenter).toHaveBeenCalledExactlyOnceWith(1422, 172, { zoom: 0.4 });
  });

  it("Should preserve the pan when a wide node fills the pane and fits vertically", () => {
    const nodes = [
      {
        ...editorNode("backlog"),
        position: { x: -50, y: 80 },
        measured: { width: 400, height: 96 },
      },
      {
        ...editorNode("review"),
        position: { x: 780, y: 280 },
        measured: { width: 188, height: 96 },
      },
    ];
    const { result } = renderViewport(nodes, "review");
    act(() => result.current.setState({ width: 300, height: 200 }));
    expect(setCenter).not.toHaveBeenCalled();
  });

  it("Should open quick-add from a captured double-click on the empty pane", () => {
    const onQuickAdd = vi.fn();
    renderCanvas(
      <LoopEditorCanvas
        edges={[]}
        nodes={[editorNode("review")]}
        onConnect={noop}
        onEdgesChange={noop}
        onNodesChange={noop}
        onQuickAdd={onQuickAdd}
        onSelectNode={noop}
        readOnly={false}
        revealSeq={0}
        selectedNodeId={null}
      />
    );

    fireEvent.doubleClick(screen.getByTestId("react-flow-pane"), {
      clientX: 400,
      clientY: 300,
    });

    expect(onQuickAdd).toHaveBeenCalledWith({ x: 306, y: 252 });
  });

  it("Should bind both deletion keys only for editable definitions", () => {
    const props = {
      edges: [],
      nodes: [editorNode("review")],
      onConnect: noop,
      onEdgesChange: noop,
      onNodesChange: noop,
      onSelectNode: noop,
      revealSeq: 0,
      selectedNodeId: null,
    };
    const { rerender } = renderCanvas(<LoopEditorCanvas {...props} readOnly={false} />);
    expect(capturedReactFlowProps.deleteKeyCode).toEqual(["Backspace", "Delete"]);

    rerender(<LoopEditorCanvas {...props} readOnly />);
    expect(capturedReactFlowProps.deleteKeyCode).toBeNull();
  });
});
