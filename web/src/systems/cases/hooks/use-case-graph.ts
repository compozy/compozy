/** The selection of the graph: one agent or one connection, and `Esc` back to it. */
import { useRef, type KeyboardEvent } from "react";

import { nodeIdOf } from "../lib/case-graph";
import type { CaseViewModel } from "./use-case-view";

const FOCUS_FRAMES = 20;

export function useCaseGraph(model: CaseViewModel) {
  const { data, selectedId } = model;
  const region = useRef<HTMLDivElement>(null);
  // An attempt that was selected in another view selects its agent here.
  const picked = model.graphPick ?? nodeIdOf(data, selectedId);

  // The canvas hides a node while it measures it, and a hidden node refuses focus. So the focus
  // comes after the next paint, and again until the node takes it.
  const focus = (id: string, tries = FOCUS_FRAMES) => {
    requestAnimationFrame(() => {
      const name = CSS.escape(id);
      const target = region.current?.querySelector<HTMLElement>(
        `.react-flow [data-id="${name}"], [data-nav="${name}"]`
      );
      target?.focus();
      if (tries > 0 && document.activeElement !== target) focus(id, tries - 1);
    });
  };
  const pick = (id: string | null) => {
    model.pickGraph(id);
    model.select(null);
  };
  const close = () => {
    if (picked) focus(picked);
    pick(null);
  };
  return {
    region,
    picked,
    pick,
    close,
    focus,
    /** `Esc` closes one level: first the attempt, then the selected agent or connection. */
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      if (event.key !== "Escape" || !picked) return;
      event.preventDefault();
      if (!selectedId) {
        close();
        return;
      }
      focus(selectedId);
      model.pickGraph(picked);
      model.select(null);
    },
  };
}
