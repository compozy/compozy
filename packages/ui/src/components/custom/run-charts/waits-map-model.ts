import type { ReactNode } from "react";

export interface WaitsMapNode {
  id: string;
  title: string;
  /** Face of the node, about 20 px wide. */
  mark?: ReactNode;
  /** Strong first words of the text, for example how long it waits. */
  lead?: string;
  text: string;
}

export interface WaitsMapLink {
  /** The node that waits. */
  from: string;
  /** The node that it waits for. */
  to: string;
}

export interface PlacedNode {
  node: WaitsMapNode;
  column: number;
  row: number;
  /** Titles of the nodes that this one waits for. */
  waitsFor: readonly string[];
  /** The node is in a loop, so it cannot continue alone. */
  blocked: boolean;
}

export interface PlacedLink {
  id: string;
  from: string;
  to: string;
  /** Both ends wait for each other, so one line has two arrows. */
  mutual: boolean;
  blocked: boolean;
}

export interface WaitsLayout {
  nodes: readonly PlacedNode[];
  links: readonly PlacedLink[];
  columns: number;
  rows: number;
  waiting: number;
}

function reaches(targets: ReadonlyMap<string, Set<string>>, from: string, goal: string): boolean {
  const seen = new Set<string>();
  const open = [from];
  for (let id = open.pop(); id !== undefined; id = open.pop()) {
    if (id === goal) return true;
    if (seen.has(id)) continue;
    seen.add(id);
    open.push(...(targets.get(id) ?? []));
  }
  return false;
}

function collectTargets(
  nodes: ReadonlyMap<string, WaitsMapNode>,
  links: readonly WaitsMapLink[]
): Map<string, Set<string>> {
  const targets = new Map<string, Set<string>>();
  for (const { from, to } of links) {
    if (from === to || !nodes.has(from) || !nodes.has(to)) continue;
    const own = targets.get(from);
    if (own) own.add(to);
    else targets.set(from, new Set([to]));
  }
  return targets;
}

/** In a pair that waits for each other, the end that more nodes need takes the place on the right. */
function isPairEnd(
  id: string,
  other: string,
  targets: ReadonlyMap<string, Set<string>>,
  needed: ReadonlyMap<string, number>
): boolean {
  if (!targets.get(other)?.has(id)) return false;
  const own = needed.get(id) ?? 0;
  const theirs = needed.get(other) ?? 0;
  return own === theirs ? id > other : own < theirs;
}

function measureDepths(
  ids: Iterable<string>,
  targets: ReadonlyMap<string, Set<string>>,
  needed: ReadonlyMap<string, number>
): Map<string, number> {
  const depths = new Map<string, number>();
  const visit = (id: string, path: ReadonlySet<string>): number => {
    const known = depths.get(id);
    if (known !== undefined) return known;
    const next = new Set(path).add(id);
    let depth = 0;
    for (const target of targets.get(id) ?? []) {
      if (next.has(target) || isPairEnd(id, target, targets, needed)) continue;
      depth = Math.max(depth, visit(target, next) + 1);
    }
    depths.set(id, depth);
    return depth;
  };
  for (const id of ids) visit(id, new Set());
  return depths;
}

/**
 * Puts each node to the left of the one it needs, so a chain reads from left to right and ends at
 * the node that holds the others.
 */
export function buildWaitsLayout(
  nodes: readonly WaitsMapNode[],
  links: readonly WaitsMapLink[]
): WaitsLayout {
  const byId = new Map(nodes.map(node => [node.id, node]));
  const targets = collectTargets(byId, links);
  const needed = new Map<string, number>();
  const involved = new Set<string>();
  for (const [from, own] of targets) {
    involved.add(from);
    for (const to of own) {
      involved.add(to);
      needed.set(to, (needed.get(to) ?? 0) + 1);
    }
  }
  const depths = measureDepths(involved, targets, needed);
  const deepest = Math.max(0, ...depths.values());

  const placedLinks: PlacedLink[] = [];
  const blocked = new Set<string>();
  for (const [from, own] of targets) {
    for (const to of own) {
      const loop = reaches(targets, to, from);
      if (loop) blocked.add(from);
      const mutual = targets.get(to)?.has(from) === true;
      if (mutual && isPairEnd(from, to, targets, needed)) continue;
      placedLinks.push({ id: `${from}>${to}`, from, to, mutual, blocked: loop });
    }
  }

  const used = new Map<number, number>();
  const placed: PlacedNode[] = [];
  for (const node of byId.values()) {
    if (!involved.has(node.id)) continue;
    const column = deepest - (depths.get(node.id) ?? 0);
    const row = used.get(column) ?? 0;
    used.set(column, row + 1);
    placed.push({
      node,
      column,
      row,
      waitsFor: Array.from(targets.get(node.id) ?? [], id => byId.get(id)?.title ?? id),
      blocked: blocked.has(node.id),
    });
  }
  placed.sort((a, b) => a.column - b.column || a.row - b.row);
  return {
    nodes: placed,
    links: placedLinks,
    columns: deepest + 1,
    rows: Math.max(1, ...used.values()),
    waiting: targets.size,
  };
}

const CARD_H = 76;
/** Height of a card when a name of the map needs a second line. */
const TALL_CARD_H = 96;
const ROW_GAP = 14;
const LINK_W = 56;
const MAX_CARD_W = 220;
const MIN_CARD_W = 112;
const STACK_BELOW = 440;
/** Room under the cards for a line that runs back to the left. */
const RETURN_H = 22;
/** Width of a usual letter of a name in the interface fonts. The letters m and w take half more. */
const LETTER_W = 8;
/** The padding and the mark beside a name. */
const NAME_INSET = 52;

export interface WaitsGeometry {
  stacked: boolean;
  cardWidth: number;
  cardHeight: number;
  height: number;
  boxes: ReadonlyMap<string, { left: number; top: number }>;
  paths: readonly (PlacedLink & { d: string })[];
}

/** All cards of a map have one height, so its rows and lines stay straight. */
function cardHeightFor(titles: readonly string[], cardWidth: number): number {
  const wraps = titles.some(title => title.length * LETTER_W > cardWidth - NAME_INSET);
  return wraps ? TALL_CARD_H : CARD_H;
}

function fitsTwoLines(title: string, cardWidth: number): boolean {
  const wide = title.match(/[mw]/gi)?.length ?? 0;
  return (title.length + wide / 2) * LETTER_W <= 2 * (cardWidth - NAME_INSET);
}

/**
 * Pixel positions for a width. A map that is too narrow for its columns, or for two lines of its
 * longest name, becomes a list.
 */
export function measureWaits(layout: WaitsLayout, width: number): WaitsGeometry {
  const gaps = LINK_W * (layout.columns - 1);
  const cardWidth = Math.min(MAX_CARD_W, Math.floor((width - gaps) / layout.columns));
  const titles = layout.nodes.map(({ node }) => node.title);
  if (
    width < STACK_BELOW ||
    cardWidth < MIN_CARD_W ||
    !titles.every(title => fitsTwoLines(title, cardWidth))
  ) {
    const cardHeight = cardHeightFor(titles, width);
    return { stacked: true, cardWidth: width, cardHeight, height: 0, boxes: new Map(), paths: [] };
  }
  const cardHeight = cardHeightFor(titles, cardWidth);
  const rowHeight = cardHeight + ROW_GAP;
  const inColumn = new Map<number, number>();
  for (const { column } of layout.nodes) inColumn.set(column, (inColumn.get(column) ?? 0) + 1);
  const boxes = new Map(
    layout.nodes.map(({ node, column, row }) => {
      const free = layout.rows - (inColumn.get(column) ?? 0);
      return [
        node.id,
        { left: column * (cardWidth + LINK_W), top: (free * rowHeight) / 2 + row * rowHeight },
      ];
    })
  );
  let returns = false;
  const paths = layout.links.flatMap(link => {
    const from = boxes.get(link.from);
    const to = boxes.get(link.to);
    if (!from || !to) return [];
    if (from.left >= to.left) {
      returns = true;
      const x1 = from.left + cardWidth / 2;
      const x2 = to.left + cardWidth / 2;
      const y1 = from.top + cardHeight + 3;
      const y2 = to.top + cardHeight + 5;
      const low = Math.max(y1, y2) + RETURN_H;
      return [{ ...link, d: `M${x1},${y1}C${x1},${low} ${x2},${low} ${x2},${y2}` }];
    }
    const x1 = from.left + cardWidth + 4;
    const x2 = to.left - 5;
    const y1 = from.top + cardHeight / 2;
    const y2 = to.top + cardHeight / 2;
    const middle = (x1 + x2) / 2;
    return [{ ...link, d: `M${x1},${y1}C${middle},${y1} ${middle},${y2} ${x2},${y2}` }];
  });
  const height = layout.rows * rowHeight - ROW_GAP + (returns ? RETURN_H : 0);
  return { stacked: false, cardWidth, cardHeight, height, boxes, paths };
}
