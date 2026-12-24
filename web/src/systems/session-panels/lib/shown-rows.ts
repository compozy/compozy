const ROW = "[data-row-id]";

function rowId(element: Element): string {
  return element.getAttribute("data-row-id") ?? "";
}

/**
 * Tells which rows below `root` are on the screen. A row is each element with `data-row-id`, and
 * more than one element can have the same ID. It gives `null` when the browser cannot tell.
 */
export function watchShownRows(
  root: Element,
  report: (rows: readonly string[] | null) => void
): () => void {
  if (typeof IntersectionObserver === "undefined") {
    report(null);
    return () => undefined;
  }
  const shown = new Set<Element>();
  const watched = new Set<Element>();
  let last = "";
  const send = () => {
    const rows = [...new Set([...shown].map(rowId))].sort();
    const key = rows.join("\n");
    if (key === last) return;
    last = key;
    report(rows);
  };
  const visibility = new IntersectionObserver(entries => {
    for (const { isIntersecting, target } of entries) {
      if (isIntersecting) shown.add(target);
      else shown.delete(target);
    }
    send();
  });
  const watch = () => {
    const rows = new Set(root.querySelectorAll(ROW));
    for (const row of watched) {
      if (rows.has(row)) continue;
      visibility.unobserve(row);
      watched.delete(row);
      shown.delete(row);
    }
    for (const row of rows) {
      if (watched.has(row)) continue;
      watched.add(row);
      visibility.observe(row);
    }
    send();
  };
  watch();
  const changes = new MutationObserver(watch);
  changes.observe(root, { childList: true, subtree: true });
  return () => {
    visibility.disconnect();
    changes.disconnect();
  };
}
