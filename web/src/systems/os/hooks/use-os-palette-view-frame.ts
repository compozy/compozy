import { useLayoutEffect, useRef, useState } from "react";

import { resolveCommandSelection } from "@compozy/ui";

import type { PaletteViewContent } from "../lib/palette-view-registry";

function sameRowOrder(left: readonly string[], right: readonly string[]): boolean {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

/** Gives the focus back to the field when a stacked view is on screen again. */
function useFrameFocus() {
  const frameRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => {
    const frame = frameRef.current;
    const input = inputRef.current;
    if (!frame || !input) return;
    const hiddenAncestor = () => frame.closest("[hidden]") !== null;
    let wasHidden = hiddenAncestor();
    const restore = () => {
      const hidden = hiddenAncestor();
      if (wasHidden && !hidden) input.focus();
      if (!wasHidden && hidden && document.activeElement === input) input.blur();
      wasHidden = hidden;
    };
    const observer = new MutationObserver(restore);
    let node: HTMLElement | null = frame;
    while (node) {
      observer.observe(node, { attributes: true, attributeFilter: ["hidden"] });
      node = node.parentElement;
    }
    return () => observer.disconnect();
  }, []);
  return { frameRef, inputRef };
}

/** The state that every palette view has, whatever its frame: the field focus and the highlight. */
export function useOsPaletteViewFrame(
  content: Pick<PaletteViewContent, "rows" | "resetKey" | "startsAtFirst">,
  query: string
) {
  const refs = useFrameFocus();
  const values = content.rows.map(row => row.value);
  const resetToken = `${query}\u0000${content.resetKey}`;
  const [snapshot, setSnapshot] = useState<{
    token: string;
    values: readonly string[];
    /** True after the operator moved the highlight. */
    moved: boolean;
  }>({ token: resetToken, values, moved: false });
  const [selected, setSelected] = useState(() => values[0] ?? "");
  // Narrowing the list is the operator's own action, so it lands on the first
  // result; anything else is the catalog moving underneath them, and the
  // selection has to survive it (US-029.EC-4, US-030.EC-2).
  if (snapshot.token !== resetToken) {
    setSnapshot({ token: resetToken, values, moved: false });
    setSelected(values[0] ?? "");
  } else if (!sameRowOrder(snapshot.values, values)) {
    setSnapshot({ ...snapshot, values });
    setSelected(
      content.startsAtFirst && !snapshot.moved
        ? (values[0] ?? "")
        : resolveCommandSelection(snapshot.values, values, selected)
    );
  }
  const select = (next: string) => {
    // cmdk also reports the row that it already holds. Only another row is a move.
    if (next === selected) return;
    setSelected(next);
    setSnapshot(current => ({ ...current, moved: true }));
  };
  return { ...refs, selected, setSelected: select };
}
