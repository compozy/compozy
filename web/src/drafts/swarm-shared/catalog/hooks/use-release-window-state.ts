import { useRef, useState } from "react";

import { useContainerNarrow } from "../../hooks/use-container-narrow";

/** Window chrome state of the release draft: panel, rail, selected session and pinned clock. */
export function useReleaseWindowState(initialSessionId: string) {
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const narrowWindow = useContainerNarrow(windowBodyRef, 900);
  const [panelOpen, setPanelOpen] = useState(true);
  const [railOpen, setRailOpen] = useState(true);
  const [selectedSessionId, setSelectedSessionId] = useState(initialSessionId);
  const [wallNowMs] = useState(() => Date.now());

  return {
    windowBodyRef,
    narrowWindow,
    panelOpen,
    setPanelOpen,
    setRailOpen,
    selectedSessionId,
    setSelectedSessionId,
    wallNowMs,
    showRail: railOpen && !narrowWindow,
  };
}
