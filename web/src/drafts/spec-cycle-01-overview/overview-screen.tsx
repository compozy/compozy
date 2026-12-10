import { useState } from "react";

import { toast } from "@compozy/ui";

import { SessionPanelFrame } from "@/systems/session-panels/components/session-panel-frame";
import {
  PanelCrashBand,
  PanelDimmed,
  PanelOpeningSkeleton,
} from "@/systems/session-panels/components/session-panel-states";

import { useSpecOverviewState } from "../spec-cycle-shared/hooks/use-spec-overview-state";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import { OverviewBody } from "./overview-body";

export interface OverviewPreset {
  snapshot: SpecCycleSnapshot;
  panelStatus?: "ready" | "loading" | "error";
  defaultSelectedStageId?: string | null;
  defaultSelectedLoopId?: string | null;
  defaultSelectedSliceId?: string | null;
  defaultCriticalOnly?: boolean;
  railExpanded?: boolean;
}

/**
 * Full Spec Cycle Overview screen rendered inside the real CompozyOS session window.
 * Supports live, loading (`PanelOpeningSkeleton`), and error (`PanelCrashBand` + `PanelDimmed`) states.
 */
export function OverviewScreen({ preset }: { preset: OverviewPreset }) {
  const state = useSpecOverviewState(preset.snapshot);
  const [panelOpen, setPanelOpen] = useState(true);
  const [status, setStatus] = useState<"ready" | "loading" | "error">(
    preset.panelStatus ?? "ready"
  );

  const retryPanel = () => {
    setStatus("ready");
    toast.success("Spec Cycle extension reconnected.");
  };

  const body = (
    <OverviewBody
      defaultCriticalOnly={preset.defaultCriticalOnly}
      defaultSelectedLoopId={preset.defaultSelectedLoopId}
      defaultSelectedSliceId={preset.defaultSelectedSliceId}
      defaultSelectedStageId={preset.defaultSelectedStageId}
      snapshot={state.liveSnapshot}
    />
  );

  const panel =
    status === "loading" ? (
      <SessionPanelFrame icon="list-checks" onClose={() => setPanelOpen(false)} title="Spec Cycle">
        <PanelOpeningSkeleton title="Spec Cycle" />
      </SessionPanelFrame>
    ) : (
      <SpecCyclePanel
        activeTab="overview"
        onClose={() => setPanelOpen(false)}
        onOpenFiles={() => state.setFilesDialogOpen(true)}
        snapshot={state.liveSnapshot}
      >
        {status === "error" ? (
          <>
            <PanelCrashBand extensionName="spec-cycle" onRetry={retryPanel} />
            <PanelDimmed>{body}</PanelDimmed>
          </>
        ) : (
          body
        )}
      </SpecCyclePanel>
    );

  return (
    <SpecWindow
      onPanelOpenChange={setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={state.liveSnapshot.files}
          onOpenChange={state.setFilesDialogOpen}
          open={state.filesDialogOpen}
          slug={state.liveSnapshot.slug}
          title={state.liveSnapshot.title}
        />
      }
      panel={panel}
      panelOpen={panelOpen}
      railExpanded={preset.railExpanded}
      snapshot={state.liveSnapshot}
      unhealthyReason={status === "error" ? "The spec-cycle extension stopped." : undefined}
    />
  );
}
