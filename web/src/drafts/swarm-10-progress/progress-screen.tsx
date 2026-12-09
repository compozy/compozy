/**
 * S11 Progress screen (`swarm-10-progress`, `US-024`, `US-017`).
 * Renders inside the real CompozyOS shell (`SwarmWindow`) and `SwarmPanel` (44 px
 * condensed header with in-place expand). Displays captures grouped by series rails,
 * inline overlaid image compare, failed-image retry, and a full-size viewer dialog.
 */
import { ImageIcon } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

import { goToDraft } from "../swarm-shared/go-to-state";
import type { SwarmCaptureSeries, SwarmSnapshot } from "../swarm-shared/model";
import {
  useProgressState,
  type ProgressCompareInit,
  type ProgressViewerInit,
} from "../swarm-shared/progress/hooks/use-progress-state";
import { MediaViewerDialog } from "../swarm-shared/progress/media-viewer-dialog";
import { ProgressSeriesRail } from "../swarm-shared/progress/progress-series-rail";
import { ProgressToolbar } from "../swarm-shared/progress/progress-toolbar";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { SwarmWindow } from "../swarm-shared/swarm-window";

export interface ProgressPreset {
  readonly swarm: SwarmSnapshot;
  readonly series: readonly SwarmCaptureSeries[];
  readonly initialMemberFilter?: string | null;
  readonly initialOpenSeriesId?: string | null;
  readonly initialSelectedBySeries?: Readonly<Record<string, string>>;
  readonly initialCompare?: ProgressCompareInit | null;
  readonly initialViewer?: ProgressViewerInit | null;
  readonly railPreset?: SwarmRailPreset;
}

export function ProgressScreen({ preset }: { preset: ProgressPreset }) {
  const progress = useProgressState({
    series: preset.series,
    initialMemberFilter: preset.initialMemberFilter,
    initialOpenSeriesId: preset.initialOpenSeriesId,
    initialSelectedBySeries: preset.initialSelectedBySeries,
    initialCompare: preset.initialCompare,
    initialViewer: preset.initialViewer,
  });

  const showToolbar = preset.series.length > 1;
  const isEmpty = preset.series.length === 0;
  const noMemberMatch = !isEmpty && progress.visibleSeries.length === 0;

  const panel = (
    <SwarmPanel
      headerProps={{
        onSelectMember: member => {
          if (progress.distinctMembers.includes(member.name)) {
            progress.setSelectedMember(
              progress.selectedMember === member.name ? null : member.name
            );
          } else {
            goToDraft("swarm-08-members");
          }
        },
      }}
      onClose={() => progress.setPanelOpen(false)}
      scrollBody={false}
      swarm={preset.swarm}
      tab="progress"
    >
      <div className="flex min-h-0 flex-1 flex-col">
        {showToolbar ? (
          <ProgressToolbar
            captureCount={progress.totalCaptures}
            members={progress.distinctMembers}
            onHoverMember={progress.setHoveredMember}
            onSelectMember={progress.setSelectedMember}
            selectedMember={progress.selectedMember}
            seriesCount={progress.visibleSeries.length}
          />
        ) : null}

        {isEmpty ? (
          <div className="flex min-h-0 flex-1 items-center justify-center p-6">
            <Empty
              data-testid="progress-empty"
              description="Members add captures when they change something you can see."
              icon={ImageIcon}
              size="compact"
              title="No captures yet."
            />
          </div>
        ) : noMemberMatch ? (
          <div className="flex min-h-0 flex-1 items-center justify-center p-6">
            <Empty
              action={
                <Button
                  onClick={() => progress.setSelectedMember(null)}
                  size="sm"
                  type="button"
                  variant="secondary"
                >
                  Show all series
                </Button>
              }
              data-testid="progress-no-match"
              description="This member has not attached any captures yet."
              icon={ImageIcon}
              size="compact"
              title="No captures for this member"
            />
          </div>
        ) : (
          <div
            className="min-h-0 flex-1 overflow-y-auto"
            data-testid="progress-series-list"
          >
            {progress.visibleSeries.map(series => {
              const activeCompare =
                progress.compare?.seriesId === series.id
                  ? {
                      beforeId: progress.compare.beforeId,
                      afterId: progress.compare.afterId,
                      position: progress.compare.position,
                    }
                  : null;
              const selectedId =
                progress.selectedBySeries[series.id] ??
                series.captures[series.captures.length - 1]?.id ??
                "";

              const isDimmed =
                progress.selectedMember === null &&
                progress.hoveredMember !== null &&
                progress.hoveredMember !== series.memberName;

              return (
                <ProgressSeriesRail
                  captureStates={progress.captureStates}
                  compare={activeCompare}
                  dimmed={isDimmed}
                  isOpen={progress.openSeriesId === series.id}
                  key={series.id}
                  onCloseCompare={progress.closeCompare}
                  onComparePositionChange={progress.setComparePosition}
                  onCompareSelectAfter={progress.setCompareAfter}
                  onCompareSelectBefore={progress.setCompareBefore}
                  onCompareSwap={progress.swapCompare}
                  onJumpToMessage={() => goToDraft("swarm-07-messages", "citation-jump")}
                  onOpenViewer={captureId => progress.openViewer(series.id, captureId)}
                  onRetryCapture={progress.retryCapture}
                  onSelectCapture={captureId => progress.selectCapture(series.id, captureId)}
                  onSelectMember={name =>
                    progress.setSelectedMember(progress.selectedMember === name ? null : name)
                  }
                  onToggleCompare={() => progress.toggleCompare(series.id)}
                  onToggleOpen={() => progress.toggleOpenSeries(series.id)}
                  selectedCaptureId={selectedId}
                  series={series}
                />
              );
            })}
          </div>
        )}
      </div>
    </SwarmPanel>
  );

  return (
    <SwarmWindow
      onPanelOpenChange={progress.setPanelOpen}
      overlay={
        <MediaViewerDialog
          captureIndex={progress.viewerIndex}
          captureState={progress.viewerCaptureState}
          onCompareCapture={progress.compareFromViewer}
          onJumpToMessage={() => goToDraft("swarm-07-messages", "citation-jump")}
          onOpenChange={open => {
            if (!open) progress.closeViewer();
          }}
          onRetryCapture={progress.retryCapture}
          onSelectIndex={progress.selectViewerIndex}
          onSelectMember={() => goToDraft("swarm-08-members")}
          open={progress.viewerOpen}
          series={progress.viewerSeries}
        />
      }
      panel={panel}
      panelOpen={progress.panelOpen}
      railPreset={preset.railPreset ?? "folded"}
      swarm={preset.swarm}
    />
  );
}
