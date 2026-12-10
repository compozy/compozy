import type { Panel, PanelBlock, PanelTab } from "./generated/contracts.js";

export type {
  Panel,
  PanelAction,
  PanelActivation,
  PanelAnnotation,
  PanelAnnotationMatch,
  PanelBlock,
  PanelConfirmation,
  PanelEdge,
  PanelField,
  PanelFilter,
  PanelHostCapabilities,
  PanelItem,
  PanelMark,
  PanelMedia,
  PanelMediaSeries,
  PanelMetric,
  PanelNode,
  PanelRange,
  PanelRow,
  PanelRowGroup,
  PanelRowSession,
  PanelSegment,
  PanelSessionContext,
  PanelSource,
  PanelSourceResult,
  PanelSpan,
  PanelState,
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

type BlockOptions<Fields extends keyof PanelBlock> = Pick<PanelBlock, "id" | "fallback" | Fields>;

/** Builders take the generated fields for each v1 block plus optional id and fallback. */
export const panelBlocks = {
  header: (
    options: BlockOptions<"title" | "subtitle" | "state" | "metrics" | "actions" | "menu">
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
    options: BlockOptions<"lanes" | "spans" | "marks" | "range" | "replay">
  ): PanelBlock => ({ ...options, type: "timeline" }),
  graph: (options: BlockOptions<"nodes" | "edges" | "replay" | "table_label">): PanelBlock => ({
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
  text: (options: BlockOptions<"text" | "spans">): PanelBlock => ({ ...options, type: "text" }),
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
};
