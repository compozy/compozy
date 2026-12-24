import type { FlowColumn, FlowGraph, FlowNode } from "./token-flow-model";

const SIDE_W = 164;
const MODEL_W = 188;
const COMPACT_SIDE_W = 64;
const COMPACT_MODEL_W = 128;
/** Below this width the side cards show only the mark and the number. */
const COMPACT_BELOW = 540;
const MIN_W = 264;
const PAD = 6;
const GAP = 8;
/** Room above and below the bands on the edge of a card. */
const PORT_PAD = 12;
/** A band starts this far under its card. */
const TUCK = 10;
/** All bands together take this share of the height. */
const FLOW_ROOM = 0.5;
/** Room for the large cards to grow. */
const GROW = 72;
/** A side column with more cards than this shows each card on one line. */
const SLIM_ABOVE = 7;

export interface FlowBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface FlowBand {
  key: string;
  x0: number;
  x1: number;
  y0: number;
  y1: number;
  thickness: number;
}

export interface FlowLayout {
  width: number;
  height: number;
  compact: boolean;
  /** Columns whose cards have one line. */
  slim: ReadonlySet<FlowColumn>;
  boxes: ReadonlyMap<string, FlowBox>;
  bands: readonly FlowBand[];
}

interface CardSize {
  min: number;
  max: number;
}

function cardSize(column: FlowColumn, compact: boolean, slim: boolean): CardSize {
  if (slim) return { min: 28, max: 28 };
  if (compact) return column === 1 ? { min: 52, max: 92 } : { min: 48, max: 80 };
  return column === 1 ? { min: 72, max: 132 } : { min: 64, max: 96 };
}

interface Column {
  nodes: readonly FlowNode[];
  size: CardSize;
}

function columnHeights({ nodes, size }: Column, total: number, scale: number): number[] {
  return nodes.map(node =>
    Math.max(size.min, Math.min(size.max, (node.tokens / total) * scale + PORT_PAD))
  );
}

function stackHeight(heights: readonly number[]): number {
  return heights.reduce((sum, height) => sum + height, 0) + GAP * Math.max(0, heights.length - 1);
}

/** The largest scale at which the bands fit on their cards and each column fits in the height. */
function fitScale(columns: readonly Column[], total: number, inner: number): number {
  let scale = inner * FLOW_ROOM;
  for (const { nodes, size } of columns) {
    for (const node of nodes) {
      scale = Math.min(scale, (size.max - PORT_PAD) / (node.tokens / total));
    }
  }
  const fits = (value: number) =>
    columns.every(column => stackHeight(columnHeights(column, total, value)) <= inner + 0.01);
  if (fits(scale)) return scale;
  let low = 0;
  let high = scale;
  for (let turn = 0; turn < 24; turn += 1) {
    const middle = (low + high) / 2;
    if (fits(middle)) low = middle;
    else high = middle;
  }
  return low;
}

function placeBands(
  graph: FlowGraph,
  boxes: ReadonlyMap<string, FlowBox>,
  scale: number
): FlowBand[] {
  const middleOf = (key: string) => {
    const box = boxes.get(key);
    return box ? box.y + box.height / 2 : 0;
  };
  const thickness = (tokens: number) => (tokens / graph.total) * scale;
  /** Stacks the bands of a card edge in the order of the cards at the other end. */
  const ports = (side: "from" | "to") => {
    const other = side === "from" ? "to" : "from";
    const next = new Map(
      graph.nodes.map(node => [node.key, middleOf(node.key) - thickness(node.tokens) / 2])
    );
    const starts = new Map<string, number>();
    for (const link of [...graph.links].sort((a, b) => middleOf(a[other]) - middleOf(b[other]))) {
      const y = next.get(link[side]) ?? 0;
      starts.set(link.key, y);
      next.set(link[side], y + thickness(link.tokens));
    }
    return starts;
  };
  const leaves = ports("from");
  const lands = ports("to");
  return graph.links.flatMap(link => {
    const from = boxes.get(link.from);
    const to = boxes.get(link.to);
    if (!from || !to) return [];
    return [
      {
        key: link.key,
        x0: from.x + from.width - TUCK,
        x1: to.x + TUCK,
        y0: leaves.get(link.key) ?? 0,
        y1: lands.get(link.key) ?? 0,
        thickness: thickness(link.tokens),
      },
    ];
  });
}

/** Places the cards and the bands. A graph without tokens has no layout, so check it first. */
export function layoutTokenFlow(
  graph: FlowGraph,
  availableWidth: number,
  minHeight: number
): FlowLayout {
  const width = Math.max(MIN_W, availableWidth);
  const compact = width < COMPACT_BELOW;
  const slim = new Set<FlowColumn>();
  const columns = ([0, 1, 2] as const).map((column): Column => {
    const nodes = graph.nodes.filter(node => node.column === column);
    const isSlim = column !== 1 && nodes.length > SLIM_ABOVE;
    if (isSlim) slim.add(column);
    return { nodes, size: cardSize(column, compact, isSlim) };
  });
  const tallest = Math.max(
    minHeight,
    ...columns.map(({ nodes, size }) => stackHeight(nodes.map(() => size.min)) + PAD * 2 + GROW)
  );
  const inner = tallest - PAD * 2;
  const scale = fitScale(columns, graph.total, inner);
  const heights = columns.map(column => columnHeights(column, graph.total, scale));
  const content = Math.max(...heights.map(stackHeight));

  const sideW = compact ? COMPACT_SIDE_W : SIDE_W;
  const modelW = compact ? COMPACT_MODEL_W : MODEL_W;
  const lefts = [0, Math.round((width - modelW) / 2), width - sideW];
  const boxes = new Map<string, FlowBox>();
  for (const [column, { nodes }] of columns.entries()) {
    const own = heights[column] ?? [];
    let y = PAD + (content - stackHeight(own)) / 2;
    for (const [index, node] of nodes.entries()) {
      const height = own[index] ?? 0;
      boxes.set(node.key, {
        x: lefts[column] ?? 0,
        y,
        width: column === 1 ? modelW : sideW,
        height,
      });
      y += height + GAP;
    }
  }
  return {
    width,
    height: Math.ceil(content + PAD * 2),
    compact,
    slim,
    boxes,
    bands: placeBands(graph, boxes, scale),
  };
}

/** The outline of a band. `part` draws only the upper share of it. */
export function bandPath({ x0, x1, y0, y1, thickness }: FlowBand, part = 1): string {
  const width = thickness * part;
  const bend = (x1 - x0) / 2;
  return `M${x0} ${y0}C${x0 + bend} ${y0} ${x1 - bend} ${y1} ${x1} ${y1}L${x1} ${y1 + width}C${x1 - bend} ${y1 + width} ${x0 + bend} ${y0 + width} ${x0} ${y0 + width}Z`;
}

function nearest(
  nodes: readonly FlowNode[],
  boxes: ReadonlyMap<string, FlowBox>,
  y: number
): FlowNode | undefined {
  let best: { node: FlowNode; distance: number } | undefined;
  for (const node of nodes) {
    const box = boxes.get(node.key);
    const distance = box ? Math.abs(box.y + box.height / 2 - y) : Infinity;
    if (!best || distance < best.distance) best = { node, distance };
  }
  return best?.node;
}

/** Up and down walk a column. Left and right go to the nearest card of the next column. */
export function nextFlowNode(
  graph: FlowGraph,
  { boxes }: FlowLayout,
  currentKey: string,
  key: string
): FlowNode | undefined {
  const current = graph.nodes.find(node => node.key === currentKey);
  if (!current) return undefined;
  if (key === "Home") return graph.nodes[0];
  if (key === "End") return graph.nodes[graph.nodes.length - 1];
  if (key === "ArrowUp" || key === "ArrowDown") {
    const own = graph.nodes.filter(node => node.column === current.column);
    return own[own.indexOf(current) + (key === "ArrowDown" ? 1 : -1)];
  }
  if (key !== "ArrowLeft" && key !== "ArrowRight") return undefined;
  const column = current.column + (key === "ArrowRight" ? 1 : -1);
  const box = boxes.get(current.key);
  return nearest(
    graph.nodes.filter(node => node.column === column),
    boxes,
    box ? box.y + box.height / 2 : 0
  );
}
