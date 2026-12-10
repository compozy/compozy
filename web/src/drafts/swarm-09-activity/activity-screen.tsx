/**
 * S10 Activity screen (lanes with replay, mention graph, and mention matrix table).
 * Renders inside the real CompozyOS shell (`SwarmWindow`) and `SwarmPanel` (`tab="activity"`,
 * condensed 44 px header with in-place expand). One shared clock (`useActivityClock`) drives
 * Lanes, Graph, and Table together.
 */
import { MotionConfig, useReducedMotionConfig } from "motion/react";
import type { ReactNode } from "react";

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

type ClockState = "live" | "replay" | "paused";

/** Start position for the playhead, snapped to whole minutes inside the window. */
function initialPlayheadFor(fromMs: number, toMs: number, share: number): number {
  if (share <= 0) return fromMs;
  if (share >= 1) return toMs;
  const rawPlayheadMs = fromMs + (toMs - fromMs) * share;
  const snapped = fromMs + Math.round((rawPlayheadMs - fromMs) / 60_000) * 60_000;
  return Math.min(toMs, Math.max(fromMs, snapped));
}

function clockStateFor(playing: boolean, isAtLive: boolean): ClockState {
  if (playing) return "replay";
  return isAtLive ? "live" : "paused";
}

/** Forces reduced motion for the preview when the preset asks for it. */
function ReducedMotionScope({ force, children }: { force: boolean; children: ReactNode }) {
  if (!force) return children;
  return <MotionConfig reducedMotion="always">{children}</MotionConfig>;
}

/** One shared clock drives the lanes, the mention table, and the mention graph. */
function ActivityViewBody({
  view,
  preset,
  laneModel,
  graphActiveEdges,
  clockState,
  motionMode,
  playheadMs,
  fromMs,
  toMs,
  retiredMembers,
  reducedMotion,
  showRetired,
  selectedEdgeId,
  onSelectEdgeId,
}: {
  view: ActivityViewMode;
  preset: ActivityPreset;
  laneModel: ReturnType<typeof buildLaneChartModel>;
  graphActiveEdges: ReturnType<typeof buildMentionGraphLayout>["activeEdges"];
  clockState: ClockState;
  motionMode: "live" | "still";
  playheadMs: number;
  fromMs: number;
  toMs: number;
  retiredMembers: ReturnType<typeof selectRetiredMembers>;
  reducedMotion: boolean;
  showRetired: boolean;
  selectedEdgeId: string | null;
  onSelectEdgeId: (edgeId: string | null) => void;
}) {
  if (view === "lanes") {
    return (
      <ActivityLaneChart
        clockState={clockState}
        curves={laneModel.curves}
        fromMs={fromMs}
        motionMode={motionMode}
        playheadMs={playheadMs}
        retiredMembers={retiredMembers}
        retiredPreviewSpans={preset.retiredPreviewSpans}
        rows={laneModel.rows}
        scale={laneModel.scale}
        toMs={toMs}
      />
    );
  }
  if (view === "table") {
    return (
      <MentionMatrixTable
        mentionEdges={graphActiveEdges}
        messages={preset.messages}
        onSelectEdgeId={onSelectEdgeId}
        playheadMs={playheadMs}
        selectedEdgeId={selectedEdgeId}
      />
    );
  }
  return (
    <MentionGraph
      mentionEdges={preset.activity.mentionEdges}
      messages={preset.messages}
      onSelectEdgeId={onSelectEdgeId}
      playheadMs={playheadMs}
      reducedMotion={reducedMotion}
      selectedEdgeId={selectedEdgeId}
      showRetired={showRetired}
      swarm={preset.swarm}
    />
  );
}

export function ActivityScreen({ preset }: { preset: ActivityPreset }) {
  const systemReduced = useReducedMotionConfig();
  const reducedMotion = Boolean(preset.forceReducedMotion || systemReduced);
  const fromMs = Date.parse(preset.activity.from);
  const toMs = Date.parse(preset.activity.to);
  const initialPlayheadMs = initialPlayheadFor(fromMs, toMs, preset.initialPlayheadShare ?? 1);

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
  const clockState = clockStateFor(clock.playing, clock.isAtLive);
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

        <ActivityViewBody
          clockState={clockState}
          fromMs={fromMs}
          graphActiveEdges={graphPreview.activeEdges}
          laneModel={laneModel}
          motionMode={motionMode}
          onSelectEdgeId={viewState.setSelectedEdgeId}
          playheadMs={clock.playheadMs}
          preset={preset}
          reducedMotion={reducedMotion}
          retiredMembers={retiredMembers}
          selectedEdgeId={viewState.selectedEdgeId}
          showRetired={viewState.showRetired}
          toMs={toMs}
          view={viewState.view}
        />
      </div>
    </SwarmPanel>
  );

  return (
    <ReducedMotionScope force={Boolean(preset.forceReducedMotion)}>
      <SwarmWindow
        onPanelOpenChange={viewState.setPanelOpen}
        panel={panel}
        panelOpen={viewState.panelOpen}
        railPreset={preset.railPreset ?? "folded"}
        swarm={preset.swarm}
      />
    </ReducedMotionScope>
  );
}
