import type { Panel, PanelBlock, PanelTab } from "./generated/contracts.js";

export type {
  Panel,
  PanelAction,
  PanelActivation,
  PanelActor,
  PanelAnnotation,
  PanelAnnotationMatch,
  PanelBlock,
  PanelCause,
  PanelCommit,
  PanelConfirmation,
  PanelEdge,
  PanelField,
  PanelFileEdit,
  PanelFileEdits,
  PanelFilter,
  PanelFinding,
  PanelHostCapabilities,
  PanelItem,
  PanelLaneArc,
  PanelLink,
  PanelLogEntry,
  PanelLoop,
  PanelMark,
  PanelMedia,
  PanelMediaSeries,
  PanelMetric,
  PanelMilestone,
  PanelNode,
  PanelPart,
  PanelPartError,
  PanelPresentation,
  PanelRange,
  PanelReceipt,
  PanelRow,
  PanelRowGroup,
  PanelRowSession,
  PanelSegment,
  PanelSessionContext,
  PanelSource,
  PanelSourceResult,
  PanelSpan,
  PanelStage,
  PanelState,
  PanelStop,
  PanelSubmit,
  PanelTab,
  PanelWindow,
  PatchOp,
  SessionPanelManifest,
} from "./generated/contracts.js";

/** Builds a v1 tree with a leading header and tabs lifted to the root. */
export function panel(...blocks: PanelBlock[]): Panel {
  const header = blocks[0]?.type === "header" ? blocks.shift() : undefined;
  const first = blocks[0];
  const tabs =
    first?.type === "tabs" && first.id === undefined && first.fallback === undefined
      ? blocks.shift()?.tabs
      : undefined;
  return {
    protocol_version: 1,
    ...(header === undefined ? {} : { header }),
    ...(tabs === undefined ? {} : { tabs }),
    ...(blocks.length === 0 ? {} : { blocks }),
  };
}

export function tab(id: string, title: string, ...blocks: PanelBlock[]): PanelTab {
  return { id, title, blocks };
}

export function tabs(...items: PanelTab[]): PanelBlock {
  return { type: "tabs", tabs: items };
}

type BlockOptions<Fields extends keyof PanelBlock> = Pick<
  PanelBlock,
  "id" | "role" | "fallback" | Fields
>;

type VisualizationOptions<
  RequiredFields extends keyof PanelBlock,
  OptionalFields extends keyof PanelBlock = never,
> = Required<Pick<PanelBlock, "fallback" | RequiredFields>> &
  Pick<PanelBlock, "id" | "title" | "subtitle" | "summary" | OptionalFields>;

/** Visualization builders require a fallback to a legacy v1 block. */
export const panelBlocks = {
  header: (
    options: BlockOptions<
      | "title"
      | "subtitle"
      | "state"
      | "text"
      | "metrics"
      | "actions"
      | "menu"
      | "outcome"
      | "proof"
      | "links"
      | "started_at"
      | "ended_at"
    >
  ): PanelBlock => ({ ...options, type: "header" }),
  tab,
  tabs,
  section: (options: BlockOptions<"title" | "collapsed" | "blocks">): PanelBlock => ({
    ...options,
    type: "section",
  }),
  banner: (options: BlockOptions<"tone" | "text" | "actions">): PanelBlock => ({
    ...options,
    type: "banner",
  }),
  split: (options: BlockOptions<"primary" | "secondary">): PanelBlock => ({
    ...options,
    type: "split",
  }),
  metricGrid: (options: BlockOptions<"metrics">): PanelBlock => ({
    ...options,
    type: "metric_grid",
  }),
  progress: (options: BlockOptions<"segments" | "total" | "label">): PanelBlock => ({
    ...options,
    type: "progress",
  }),
  list: (options: BlockOptions<"groups" | "roster">): PanelBlock => ({ ...options, type: "list" }),
  feed: (
    options: Required<Pick<PanelBlock, "id" | "window">> &
      BlockOptions<"items" | "unread_from" | "filters" | "search" | "rail">
  ): PanelBlock => ({ ...options, type: "feed" }),
  timeline: (
    options: BlockOptions<"lanes" | "spans" | "marks" | "range" | "replay" | "part" | "next">
  ): PanelBlock => ({ ...options, type: "timeline" }),
  graph: (
    options: BlockOptions<"nodes" | "edges" | "replay" | "table_label" | "part" | "next">
  ): PanelBlock => ({
    ...options,
    type: "graph",
  }),
  mediaStrip: (options: BlockOptions<"series">): PanelBlock => ({
    ...options,
    type: "media_strip",
  }),
  compare: (options: BlockOptions<"before" | "after">): PanelBlock => ({
    ...options,
    type: "compare",
  }),
  text: (options: BlockOptions<"text" | "spans" | "truncated" | "part">): PanelBlock => ({
    ...options,
    type: "text",
  }),
  form: (options: BlockOptions<"fields" | "submit">): PanelBlock => ({ ...options, type: "form" }),
  action: (options: BlockOptions<"action">): PanelBlock => ({ ...options, type: "action" }),
  menu: (options: BlockOptions<"menu">): PanelBlock => ({ ...options, type: "menu" }),
  composer: (options: BlockOptions<"placeholder" | "mentions" | "submit">): PanelBlock => ({
    ...options,
    type: "composer",
  }),
  attention: (options: BlockOptions<"sessions" | "items">): PanelBlock => ({
    ...options,
    type: "attention",
  }),
  empty: (options: BlockOptions<"text" | "hint" | "action">): PanelBlock => ({
    ...options,
    type: "empty",
  }),
  stageTrack: (options: VisualizationOptions<"stages", "loops">): PanelBlock => ({
    ...options,
    type: "stage_track",
  }),
  criticalPath: (
    options: VisualizationOptions<"lanes" | "spans", "critical_only">
  ): PanelBlock => ({ ...options, type: "critical_path" }),
  budgetMeter: (
    options: VisualizationOptions<
      "total" | "unit" | "complete" | "segments",
      "limit" | "missing_sources" | "live" | "formatted_total" | "formatted_limit"
    >
  ): PanelBlock => ({ ...options, type: "budget_meter" }),
  dag: (
    options: VisualizationOptions<
      "nodes" | "edges",
      "critical_only" | "table_fallback" | "table_label"
    >
  ): PanelBlock => ({ ...options, type: "dag" }),
  activityLog: (options: VisualizationOptions<"entries">): PanelBlock => ({
    ...options,
    type: "activity_log",
  }),
  lanes: (
    options: VisualizationOptions<
      "lanes" | "spans" | "range",
      "marks" | "arcs" | "milestones" | "replay" | "playhead"
    >
  ): PanelBlock => ({ ...options, type: "lanes" }),
  branchGraph: (options: VisualizationOptions<"branch" | "commits", "head">): PanelBlock => ({
    ...options,
    type: "branch_graph",
  }),
  conflictMatrix: (options: VisualizationOptions<"columns" | "files">): PanelBlock => ({
    ...options,
    type: "conflict_matrix",
  }),
  findings: (options: VisualizationOptions<"actors" | "findings">): PanelBlock => ({
    ...options,
    type: "findings",
  }),
  checks: (options: VisualizationOptions<"items", "total_duration_ms">): PanelBlock => ({
    ...options,
    type: "checks",
  }),
  runTransit: (
    options: VisualizationOptions<"from" | "to" | "progress" | "status", "badge" | "meta" | "link">
  ): PanelBlock => ({ ...options, type: "run_transit" }),
};
