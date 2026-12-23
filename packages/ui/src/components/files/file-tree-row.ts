/** The row element an event came from, or null outside a row. */
export function fileTreeRow(event: Event): HTMLElement | null {
  for (const node of event.composedPath()) {
    if (!(node instanceof HTMLElement)) continue;
    if (node.dataset.type === "item" && node.dataset.itemPath) return node;
  }
  return null;
}

/**
 * The tree path of the row an event came from, or null outside a row. Rows live in Pierre's
 * shadow root, so a host that handles a bubbled event cannot read the row from `event.target`.
 */
export function fileTreeRowPath(event: Event): string | null {
  return fileTreeRow(event)?.dataset.itemPath ?? null;
}
