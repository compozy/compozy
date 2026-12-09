/**
 * S10 Activity screen (lanes with replay, mention graph, and mention matrix table).
 * Renders inside the real CompozyOS shell (`SwarmWindow`) and `SwarmPanel` (`tab="activity"`,
 * condensed 44 px header with in-place expand). One shared clock (`useActivityClock`) drives
 * Lanes, Graph, and Table together.
 */
import { MotionConfig, useReducedMotionConfig } from "motion/react";

import { formatAxisOffset } from "../swarm-shared/activity/activity-axis";
import {
  buildLaneChartModel,
  type ActivityViewMode,
  type ReplaySpeed,
} from "../swarm-shared/activity/activity-model";
import { ActivityToolbar } from "../swarm-shared/activity/activity-toolbar";
import {
  COMPACT_GRAPH_THRESHOLD,
  buildMentionGraphLayout,
} from "../swarm-shared/activity/graph-model";
import { useActivityClock } from "../swarm-shared/activity/hooks/use-activity-clock";
import { useActivityViewState } from "../swarm-shared/activity/hooks/use-activity-view-state";
import { ActivityLaneChart } from "../swarm-shared/activity/lane-chart";
import { MentionGraph } from "../swarm-shared/activity/mention-graph";
import { MentionMatrixTable } from "../swarm-shared/activity/mention-matrix-table";
import { ReplayBar } from "../swarm-shared/activity/replay-bar";
import type { SwarmActivityFixture } from "../swarm-shared/fixtures/activity";
import { selectCounts, selectRetiredMembers } from "../swarm-shared/fixtures/selectors";
import type { SwarmLaneSpan, SwarmMessage, SwarmSnapshot } from "../swarm-shared/model";
import { SwarmPanel } from "../swarm-shared/swarm-panel";
import type { SwarmRailPreset } from "../swarm-shared/swarm-rail";
import { SwarmWindow } from "../swarm-shared/swarm-window";

export interface ActivityPreset {
  swarm: SwarmSnapshot;
  activity: SwarmActivityFixture;
  messages: readonly SwarmMessage[];
  retiredPreviewSpans?: readonly SwarmLaneSpan[];
  initialView?: ActivityViewMode;
  /** Fraction in `[0, 1]` of the activity window where the playhead starts (defaults to `1`, live). */
  initialPlayheadShare?: number;
  initialPlaying?: boolean;
  initialSpeed?: ReplaySpeed;
  initialSelectedEdgeId?: string | null;
  forceReducedMotion?: boolean;
  railPreset?: SwarmRailPreset;
}

function buildToolbarSummary({
  view,
  clockState,
  isAtStart,
  playheadMs,
  toMs,
  liveCount,
  retiredCount,
  graphNodeCount,
  graphEdgeCount,
  graphTotalMentions,
  graphCompact,
  reducedMotion,
}: {
  view: ActivityViewMode;
  clockState: "live" | "replay" | "paused";
  isAtStart: boolean;
  playheadMs: number;
  toMs: number;
  liveCount: number;
  retiredCount: number;
  graphNodeCount: number;
  graphEdgeCount: number;
  graphTotalMentions: number;
  graphCompact: boolean;
  reducedMotion: boolean;
}): string {
  const memberPhrase = liveCount === 1 ? "1 member" : `${liveCount} members`;
  if (view === "lanes") {
    const motionSuffix = reducedMotion ? " · Motion off" : "";
    if (clockState === "live") {
      return retiredCount > 0
        ? `Live · ${memberPhrase} · ${retiredCount} retired${motionSuffix}`
        : `Live · ${memberPhrase}${motionSuffix}`;
    }
    if (clockState === "replay") {
      return `Replaying · ${formatAxisOffset(playheadMs, toMs)}${motionSuffix}`;
    }
    if (isAtStart) {
      return `Replay at start · ${memberPhrase}${motionSuffix}`;
    }
    return `Paused · ${formatAxisOffset(playheadMs, toMs)}${motionSuffix}`;
  }

  if (graphEdgeCount === 0) return "";
  if (view === "table") {
    const mentionPhrase = graphTotalMentions === 1 ? "1 mention" : `${graphTotalMentions} mentions`;
    return `${graphNodeCount} participants · ${mentionPhrase}`;
  }

  const linkPhrase = graphEdgeCount === 1 ? "1 link" : `${graphEdgeCount} links`;
  if (graphCompact) {
    return `Compact · ${liveCount} live · ${linkPhrase}`;
  }
  return `${graphNodeCount} participants · ${linkPhrase}`;
}

export function ActivityScreen({ preset }: { preset: ActivityPreset }) {
  const systemReduced = useReducedMotionConfig();
  const reducedMotion = Boolean(preset.forceReducedMotion || systemReduced);
  const fromMs = Date.parse(preset.activity.from);
  const toMs = Date.parse(preset.activity.to);
  const share = preset.initialPlayheadShare ?? 1;
  const rawPlayheadMs = fromMs + (toMs - fromMs) * share;
  const snappedPlayheadMs =
    share <= 0
      ? fromMs
      : share >= 1
        ? toMs
        : Math.min(
            toMs,
            Math.max(fromMs, fromMs + Math.round((rawPlayheadMs - fromMs) / 60_000) * 60_000)
          );
  const initialPlayheadMs = snappedPlayheadMs;

  const viewState = useActivityViewState({
    initialView: preset.initialView,
    initialSelectedEdgeId: preset.initialSelectedEdgeId,
  });

  const clock = useActivityClock({
    fromMs,
    toMs,
    initialPlayheadMs,
    initialPlaying: preset.initialPlaying ?? false,
    initialSpeed: preset.initialSpeed ?? 1,
    reducedMotion,
  });

  const counts = selectCounts(preset.swarm);
  const retiredMembers = selectRetiredMembers(preset.swarm.members);
  const clockState: "live" | "replay" | "paused" = clock.playing
    ? "replay"
    : clock.isAtLive
      ? "live"
      : "paused";
  const motionMode: "live" | "still" = reducedMotion || clockState === "paused" ? "still" : "live";

  const laneModel = buildLaneChartModel({
    swarm: preset.swarm,
    fromIso: preset.activity.from,
    toIso: preset.activity.to,
    spans: preset.activity.spans,
    marks: preset.activity.marks,
    messages: preset.messages,
    playheadMs: clock.playheadMs,
  });

  const graphPreview = buildMentionGraphLayout({
    swarm: preset.swarm,
    edges: preset.activity.mentionEdges,
    messages: preset.messages,
    playheadMs: clock.playheadMs,
    showRetired: viewState.showRetired,
    focusedNodeId: null,
    selectedEdgeId: null,
    reducedMotion,
  });

  const summaryText = buildToolbarSummary({
    view: viewState.view,
    clockState,
    isAtStart: clock.isAtStart,
    playheadMs: clock.playheadMs,
    toMs,
    liveCount: counts.live,
    retiredCount: counts.retired,
    graphNodeCount: graphPreview.nodes.length,
    graphEdgeCount: graphPreview.edges.length,
    graphTotalMentions: graphPreview.totalMentions,
    graphCompact: counts.live > COMPACT_GRAPH_THRESHOLD,
    reducedMotion,
  });

  const panel = (
    <SwarmPanel
      footer={
        viewState.view === "lanes" ? (
          <ReplayBar
            allMarks={laneModel.allMarks}
            clock={clock}
            visibleMarks={laneModel.visibleMarks}
          />
        ) : undefined
      }
      onClose={() => viewState.setPanelOpen(false)}
      scrollBody={false}
      swarm={preset.swarm}
      tab="activity"
    >
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        <ActivityToolbar
          hiddenRetiredCount={graphPreview.hiddenRetiredCount}
          onToggleRetired={viewState.toggleShowRetired}
          onViewChange={viewState.setView}
          retiredVisible={viewState.showRetired}
          summaryText={summaryText}
          view={viewState.view}
        />

        {viewState.view === "lanes" ? (
          <ActivityLaneChart
            clockState={clockState}
            curves={laneModel.curves}
            fromMs={fromMs}
            motionMode={motionMode}
            playheadMs={clock.playheadMs}
            retiredMembers={retiredMembers}
            retiredPreviewSpans={preset.retiredPreviewSpans}
            rows={laneModel.rows}
            scale={laneModel.scale}
            toMs={toMs}
          />
        ) : viewState.view === "table" ? (
          <MentionMatrixTable
            mentionEdges={graphPreview.activeEdges}
            messages={preset.messages}
            onSelectEdgeId={viewState.setSelectedEdgeId}
            playheadMs={clock.playheadMs}
            selectedEdgeId={viewState.selectedEdgeId}
          />
        ) : (
          <MentionGraph
            mentionEdges={preset.activity.mentionEdges}
            messages={preset.messages}
            onSelectEdgeId={viewState.setSelectedEdgeId}
            playheadMs={clock.playheadMs}
            reducedMotion={reducedMotion}
            selectedEdgeId={viewState.selectedEdgeId}
            showRetired={viewState.showRetired}
            swarm={preset.swarm}
          />
        )}
      </div>
    </SwarmPanel>
  );

  const screen = (
    <SwarmWindow
      onPanelOpenChange={viewState.setPanelOpen}
      panel={panel}
      panelOpen={viewState.panelOpen}
      railPreset={preset.railPreset ?? "folded"}
      swarm={preset.swarm}
    />
  );

  return preset.forceReducedMotion ? (
    <MotionConfig reducedMotion="always">{screen}</MotionConfig>
  ) : (
    screen
  );
}
