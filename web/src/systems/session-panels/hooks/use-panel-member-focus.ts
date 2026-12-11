import { useEffect, useEffectEvent, useRef } from "react";

import type { PanelMemberCell } from "../lib/panel-member-roster";
import { usePanelBlockHost } from "./use-panel-block-host";

/** The daemon holds member enrichment per view. A new frame alone must not request another. */
export function usePanelMemberFocus(viewSession: string | undefined, selected?: PanelMemberCell) {
  const { sendEvent } = usePanelBlockHost();
  const focused = useRef<{ viewSession: string; block: string } | null>(null);
  const block = selected?.blockId;
  const member = selected?.row.id;
  const focus = useEffectEvent(() => {
    sendEvent?.("focus", [{ block, member }]);
  });
  useEffect(() => {
    if (!viewSession || !block || !member || focused.current?.viewSession === viewSession) return;
    focused.current = { viewSession, block };
    focus();
  }, [viewSession, block, member]);

  return () => {
    const previous = focused.current;
    focused.current = null;
    if (previous && previous.viewSession === viewSession) {
      sendEvent?.("focus", [{ block: previous.block, member: "" }]);
    }
  };
}
