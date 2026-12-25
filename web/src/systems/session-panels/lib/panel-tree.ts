import { type Locale } from "@compozy/i18n";
import { applyJSONPatch } from "@/lib/json-patch";

import type {
  PanelBlock,
  PanelItem,
  PanelRow,
  PanelTab,
  PanelTree,
  PanelViewCollection,
  PanelViewFrame,
} from "../types";

/** The tree the host draws now, with the revision it was served under. */
export interface PanelSnapshot {
  tree: PanelTree;
  revision: string;
}

/**
 * The result of one frame. `applied` carries the next snapshot. `resync` means the frame does not
 * follow the current revision (a gap, a coalesced frame, or a frame the host cannot apply): the
 * host keeps the last good tree and asks the program for a full tree.
 */
export type PanelFrameOutcome =
  | { kind: "applied"; snapshot: PanelSnapshot }
  | { kind: "resync"; reason: string };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** The rich visualization kinds (`_uiux.md` S5); each one carries a fallback to a v1 kind. */
export const PANEL_VISUALIZATION_BLOCKS: ReadonlySet<string> = new Set([
  "stage_track",
  "critical_path",
  "budget_meter",
  "dag",
  "activity_log",
  "lanes",
  "branch_graph",
  "conflict_matrix",
  "findings",
  "checks",
  "run_transit",
]);

/**
 * True when a tab leads with rich visualizations: the host then gives it the story density of
 * `_uiux.md` (wider padding, 28 px between sections). A plain tab keeps the compact rhythm.
 */
export function hasPanelVisualizations(blocks: readonly PanelBlock[] | undefined): boolean {
  return (blocks ?? []).some(block => PANEL_VISUALIZATION_BLOCKS.has(block.type ?? ""));
}

/** Visits every block of the tree once: header, top-level blocks, tabs and nested blocks. */
export function walkPanelBlocks(tree: PanelTree, visit: (block: PanelBlock) => void): void {
  const visitBlocks = (blocks: readonly PanelBlock[] | undefined) => {
    for (const block of blocks ?? []) visitBlock(block);
  };
  const visitRows = (rows: readonly PanelRow[] | undefined) => {
    for (const row of rows ?? []) {
      visitBlocks(row.detail);
      visitRows(row.children);
    }
  };
  const visitBlock = (block: PanelBlock) => {
    visit(block);
    visitBlocks(block.blocks);
    visitBlocks(block.primary);
    visitBlocks(block.secondary);
    for (const tab of block.tabs ?? []) visitBlocks(tab.blocks);
    for (const group of block.groups ?? []) visitRows(group.rows);
  };
  if (tree.header) visitBlock(tree.header);
  visitBlocks(tree.blocks);
  for (const tab of tree.tabs ?? []) visitBlocks(tab.blocks);
}

function sequenceOf(item: PanelItem | PanelRow, index: number, first: number): number {
  if ("number" in item && typeof item.number === "number") return item.number;
  return first + index;
}

/** One collection operation over an ordered window (`internal/sessionpanel/collection.go`). */
function updatedItems<T extends PanelItem | PanelRow>(
  old: readonly T[],
  items: readonly T[],
  collection: PanelViewCollection,
  first: number
): T[] {
  switch (collection.op) {
    case "reset":
      return [...items];
    case "append":
      return [...old, ...items];
    case "prepend":
      return [...items, ...old];
    case "replace_range": {
      const from = collection.first_seq ?? Number.NEGATIVE_INFINITY;
      const to = collection.last_seq ?? Number.POSITIVE_INFINITY;
      let start = old.length;
      let end = old.length;
      for (const [index, item] of old.entries()) {
        const sequence = sequenceOf(item, index, first);
        if (sequence >= from) start = Math.min(start, index);
        if (sequence > to) {
          end = index;
          break;
        }
      }
      return [...old.slice(0, start), ...items, ...old.slice(end)];
    }
    default:
      throw new Error(`Unknown collection operation: ${collection.op}`);
  }
}

function collectionItems<T>(items: readonly unknown[]): T[] {
  return items.map((item, index) => {
    if (!isRecord(item)) throw new Error(`Collection item ${index} is not an object.`);
    return item as T;
  });
}

function blockWithCollection(block: PanelBlock, collection: PanelViewCollection): PanelBlock {
  if (block.type === "feed") {
    const window = block.window ?? { first: 0, last: 0, total: 0, has_earlier: false };
    return {
      ...block,
      items: updatedItems(
        block.items ?? [],
        collectionItems<PanelItem>(collection.items),
        collection,
        window.first
      ),
      window: {
        ...window,
        ...(collection.first_seq != null ? { first: collection.first_seq } : {}),
        ...(collection.last_seq != null ? { last: collection.last_seq } : {}),
      },
    };
  }
  if (block.type === "list") {
    const group = block.groups?.length === 1 ? block.groups[0] : undefined;
    if (!group) throw new Error("A list collection update needs a list with one group.");
    const rows = updatedItems(
      group.rows,
      collectionItems<PanelRow>(collection.items),
      collection,
      0
    );
    return { ...block, groups: [{ ...group, rows }] };
  }
  throw new Error(`Block ${collection.block} is not a feed or a list.`);
}

/** Maps a list and keeps the same array when no element changed. */
function mapShared<T>(items: T[], map: (item: T) => T): T[] {
  let changed = false;
  const next = items.map(item => {
    const mapped = map(item);
    if (mapped !== item) changed = true;
    return mapped;
  });
  return changed ? next : items;
}

/** Replaces `target` in the tree. Only the path to it is copied: the other parts stay shared. */
function withPanelBlock(tree: PanelTree, target: PanelBlock, replacement: PanelBlock): PanelTree {
  const inHolder = <T extends object, K extends keyof T>(holder: T, key: K, next: T[K]): T =>
    next === holder[key] ? holder : { ...holder, [key]: next };
  const inBlocks = <T extends PanelBlock[] | undefined>(blocks: T): T =>
    (blocks ? mapShared(blocks, inBlock) : blocks) as T;
  const inTab = <T extends { blocks?: PanelBlock[] }>(tab: T): T =>
    inHolder(tab, "blocks", inBlocks(tab.blocks));
  const inRow = (row: PanelRow): PanelRow => {
    const detailed = inHolder(row, "detail", inBlocks(row.detail));
    if (!detailed.children) return detailed;
    return inHolder(detailed, "children", mapShared(detailed.children, inRow));
  };
  const inBlock = (block: PanelBlock): PanelBlock => {
    if (block === target) return replacement;
    let next = inHolder(block, "blocks", inBlocks(block.blocks));
    next = inHolder(next, "primary", inBlocks(next.primary));
    next = inHolder(next, "secondary", inBlocks(next.secondary));
    if (next.tabs) next = inHolder(next, "tabs", mapShared(next.tabs, inTab));
    if (!next.groups) return next;
    const groups = mapShared(next.groups, group =>
      group.rows ? inHolder(group, "rows", mapShared(group.rows, inRow)) : group
    );
    return inHolder(next, "groups", groups);
  };
  let next = tree.header ? inHolder(tree, "header", inBlock(tree.header)) : tree;
  next = inHolder(next, "blocks", inBlocks(next.blocks));
  return next.tabs ? inHolder(next, "tabs", mapShared(next.tabs, inTab)) : next;
}

/** Applies one collection frame without a change to `tree`. Exactly one block must carry the id. */
export function applyPanelCollection(tree: PanelTree, collection: PanelViewCollection): PanelTree {
  const matches: PanelBlock[] = [];
  walkPanelBlocks(tree, block => {
    if (block.id === collection.block) matches.push(block);
  });
  const target = matches.length === 1 ? matches[0] : undefined;
  if (!target) throw new Error(`Expected one block with id ${collection.block}.`);
  return withPanelBlock(tree, target, blockWithCollection(target, collection));
}

function patchedTree(tree: PanelTree, frame: PanelViewFrame, locale: Locale): PanelTree {
  const document = applyJSONPatch(tree, frame.patch?.ops ?? [], locale);
  if (!isRecord(document)) throw new Error("The panel patch did not produce a tree.");
  return document as PanelTree;
}

/**
 * Applies one frame to the current snapshot (UT-043). A full tree replaces everything. A patch or
 * a collection applies only on top of the revision it names; any other base is a gap. A frame that
 * the daemon marked `resync` (slow-subscriber coalescing) without a full tree is a gap too.
 */
export function applyPanelFrame(
  current: PanelSnapshot | null,
  frame: PanelViewFrame,
  locale: Locale
): PanelFrameOutcome {
  const full = frame.payload?.panel;
  if (full) return { kind: "applied", snapshot: { tree: full, revision: frame.revision } };
  if (frame.resync) return { kind: "resync", reason: "coalesced" };
  if (!current) return { kind: "resync", reason: "no base tree" };
  try {
    if (frame.patch) {
      if (frame.patch.from !== current.revision) return { kind: "resync", reason: "revision gap" };
      return {
        kind: "applied",
        snapshot: { tree: patchedTree(current.tree, frame, locale), revision: frame.revision },
      };
    }
    if (frame.collection) {
      if (frame.collection.from !== current.revision) {
        return { kind: "resync", reason: "revision gap" };
      }
      return {
        kind: "applied",
        snapshot: {
          tree: applyPanelCollection(current.tree, frame.collection),
          revision: frame.revision,
        },
      };
    }
  } catch (error) {
    return { kind: "resync", reason: error instanceof Error ? error.message : "invalid frame" };
  }
  return { kind: "applied", snapshot: { tree: current.tree, revision: frame.revision } };
}

/** The entry of a root tab in the tab row, in the words of the program. */
export function panelTabItem({ id, title, badge }: PanelTab) {
  return { value: id, label: title, count: badge ?? undefined };
}
