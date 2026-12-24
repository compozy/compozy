/**
 * Pure mechanics behind the palette's nested views (Business Rule 32).
 *
 * The stack is the whole navigation model: an empty stack is the root palette,
 * and every pushed frame is one level deeper. Keeping push/pop/breadcrumb and
 * selection resolution as plain functions means the semantics are provable at
 * any depth, independent of how many views happen to be registered — v1 ships
 * one, and the mechanism is the feature.
 */
import type { PaletteViewId } from "./palette-view-registry";

/** The search that a view continues. It stays in memory with the open palette. */
export interface PaletteViewSearch {
  readonly query: string;
  /** The text already goes to every project. */
  readonly searchAllProjects: boolean;
}

export interface PaletteViewFrame {
  readonly viewId: PaletteViewId;
  /** Absent when the view starts with an empty field. */
  readonly search?: PaletteViewSearch;
}

export const PALETTE_VIEW_STACK_ROOT: readonly PaletteViewFrame[] = [];

export function pushPaletteViewFrame(
  stack: readonly PaletteViewFrame[],
  viewId: PaletteViewId,
  search?: PaletteViewSearch
): readonly PaletteViewFrame[] {
  return [...stack, search === undefined ? { viewId } : { viewId, search }];
}

export function popPaletteViewFrame(
  stack: readonly PaletteViewFrame[]
): readonly PaletteViewFrame[] {
  return stack.length === 0 ? stack : stack.slice(0, -1);
}

/** The level the palette is currently showing; `null` is the root. */
export function activePaletteViewId(stack: readonly PaletteViewFrame[]): PaletteViewId | null {
  return stack.at(-1)?.viewId ?? null;
}

/**
 * How many crumbs the breadcrumb may occupy, the `…` included. Ancestors past
 * the leaf and its parent collapse into that one slot, so a deep stack still
 * reads as a path instead of wrapping the input row.
 */
export const PALETTE_BREADCRUMB_MAX_SLOTS = 3;

const PALETTE_BREADCRUMB_VISIBLE = PALETTE_BREADCRUMB_MAX_SLOTS - 1;

export interface PaletteBreadcrumb {
  /** True when ancestors were collapsed into a leading `…`. */
  readonly truncated: boolean;
  readonly visible: readonly string[];
}

/** Left-truncating breadcrumb: the leaf and its parent always survive. */
export function paletteBreadcrumb(labels: readonly string[]): PaletteBreadcrumb {
  return {
    truncated: labels.length > PALETTE_BREADCRUMB_VISIBLE,
    visible: labels.slice(-PALETTE_BREADCRUMB_VISIBLE),
  };
}
