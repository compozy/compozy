/**
 * View-level UI state for S10 Activity (unified Lanes/Graph/Table view mode,
 * retired-node visibility, selected mention edge, and right-panel open state).
 */
import { useState } from "react";

import type { ActivityViewMode } from "../activity-model";

export interface UseActivityViewStateOptions {
  initialView?: ActivityViewMode;
  initialShowRetired?: boolean;
  initialSelectedEdgeId?: string | null;
}

export interface ActivityViewState {
  panelOpen: boolean;
  setPanelOpen: (open: boolean) => void;
  view: ActivityViewMode;
  setView: (next: ActivityViewMode) => void;
  showRetired: boolean;
  toggleShowRetired: () => void;
  selectedEdgeId: string | null;
  setSelectedEdgeId: (id: string | null) => void;
}

export function useActivityViewState({
  initialView = "lanes",
  initialShowRetired = false,
  initialSelectedEdgeId = null,
}: UseActivityViewStateOptions): ActivityViewState {
  const [panelOpen, setPanelOpen] = useState(true);
  const [view, setView] = useState<ActivityViewMode>(initialView);
  const [showRetired, setShowRetired] = useState(initialShowRetired);
  const [selectedEdgeId, setSelectedEdgeId] = useState<string | null>(initialSelectedEdgeId);

  const toggleShowRetired = () => {
    setShowRetired(prev => !prev);
  };

  return {
    panelOpen,
    setPanelOpen,
    view,
    setView,
    showRetired,
    toggleShowRetired,
    selectedEdgeId,
    setSelectedEdgeId,
  };
}
