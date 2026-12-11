import { useState } from "react";

import type { SpecCycleSnapshot } from "../model";

/** Local view-only UI state for the read-only Spec Cycle Overview prototype. */
export function useSpecOverviewState(snapshot: SpecCycleSnapshot) {
  const [filesDialogOpen, setFilesDialogOpen] = useState(false);

  return {
    liveSnapshot: snapshot,
    filesDialogOpen,
    setFilesDialogOpen,
  };
}
