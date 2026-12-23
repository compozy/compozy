/** The selection of the graph: one agent or one connection, and `Esc` back to it. */
import { useRef, type KeyboardEvent } from "react";

import { nodeIdOf } from "./graph-text";
import type { CaseViewModel } from "./use-case-view";

export function useCaseGraph(model: CaseViewModel) {
  const { data, selectedId } = model;
  const region = useRef<HTMLDivElement>(null);
  // An attempt that was selected in another view selects its agent here.
  const picked = model.graphPick ?? nodeIdOf(data, selectedId);

  const focus = (id: string) => {
    const name = CSS.escape(id);
    region.current
      ?.querySelector<HTMLElement>(`.react-flow [data-id="${name}"], [data-nav="${name}"]`)
      ?.focus();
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
    /** `Esc` closes one level: first the attempt, then the selected agent or connection. */
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      if (event.key !== "Escape" || !picked) return;
      event.preventDefault();
      if (!selectedId) {
        close();
        return;
      }
      focus(selectedId);
      pick(picked);
    },
  };
}
