import { useState, type KeyboardEvent } from "react";

import { PANEL_FOCUS_HANDLER, panelFocusArgs, type PanelFocusTarget } from "../lib/panel-events";
import type { PanelGraphSelection } from "../lib/panel-graph-layout";
import type { PanelGraphLink } from "../lib/panel-graph-links";

const NO_SELECTION: PanelGraphSelection = { nodeId: null, edgeKey: null, hoveredNodeId: null };

/**
 * The selected node or edge of a `graph` block, plus the hovered node. Each selection change
 * sends a `focus` event, so the program can filter other blocks to it. Escape clears it.
 */
export function usePanelGraphSelection(
  blockId: string | undefined,
  sendEvent: ((handler: string, args?: readonly unknown[]) => void) | undefined,
  initialSelection = NO_SELECTION
) {
  const [selection, setSelection] = useState(initialSelection);

  const focus = (next: PanelGraphSelection, target: PanelFocusTarget) => {
    setSelection(next);
    sendEvent?.(PANEL_FOCUS_HANDLER, panelFocusArgs(blockId, target));
  };
  const clear = () => focus(NO_SELECTION, null);

  return {
    selection,
    clear,
    selectLink: (link: PanelGraphLink) => {
      if (selection.edgeKey === link.key) clear();
      else
        focus({ ...NO_SELECTION, edgeKey: link.key }, { edge: { from: link.from, to: link.to } });
    },
    selectNode: (id: string) => {
      if (selection.nodeId === id) clear();
      else focus({ ...NO_SELECTION, nodeId: id }, { node: id });
    },
    hoverNode: (id: string | null) => setSelection(prev => ({ ...prev, hoveredNodeId: id })),
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      if (event.key !== "Escape" || (!selection.nodeId && !selection.edgeKey)) return;
      event.stopPropagation();
      clear();
    },
  };
}
