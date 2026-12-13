// Typed panel fixtures on the S14 block schema (generated `Panel` and `ViewFrame`). Tests and
// stories share them; every value is a tree a v1 program may send.

import type {
  PanelAction,
  PanelBlock,
  PanelDescriptor,
  PanelItem,
  PanelTree,
  PanelViewCollection,
  PanelViewFrame,
} from "../types";

export const FIXTURE_VIEW_SESSION = "vs-fixture";

export const FIXTURE_PANEL: PanelDescriptor = {
  id: "ext.release-checks.checks",
  title: "Release checks",
  extension: "release-checks",
  icon: "list-checks",
  default_size: "40%",
  healthy: true,
};

export const RERUN_ACTION: PanelAction = {
  id: "rerun",
  label: "Re-run checks",
  tool: "ext__release_checks__rerun",
  input: { suite: "all" },
};

export const PUBLISH_ACTION: PanelAction = {
  id: "publish",
  label: "Publish",
  tool: "ext__release_checks__publish",
  input: { channel: "stable" },
  tone: "danger",
  confirm: {
    title: "Publish v1.4.0?",
    body: "Every user gets this release.",
    action_label: "Publish",
  },
};

export const ACTIVITY_FEED: PanelBlock = {
  type: "feed",
  id: "activity",
  window: { first: 10, last: 11, total: 2, has_earlier: false },
  items: [
    { id: "i10", number: 10, text: "Build started" },
    { id: "i11", number: 11, text: "Build finished" },
  ],
};

const FEED_AUTHORS = ["api", "web", "lead"] as const;

/**
 * Feed items numbered `from` to `to - 1`, oldest first. Each item cites the item two numbers
 * earlier, so a citation can point inside or outside a window.
 */
export function feedItems(from: number, to: number): PanelItem[] {
  return Array.from({ length: Math.max(0, to - from) }, (_, offset) => {
    const number = from + offset;
    return {
      key: `m${number}`,
      number,
      author: FEED_AUTHORS[number % FEED_AUTHORS.length],
      kind: number % 7 === 0 ? "done" : "message",
      spans: [
        { type: "text", text: `Entry ${number} ` },
        { type: "cite", ref: String(number - 2) },
      ],
    };
  });
}

/** A Messages feed over `items` with member filters and search, as the swarm panel sends it. */
export function messagesFeed(items: PanelItem[], overrides: Partial<PanelBlock> = {}): PanelBlock {
  const first = items[0]?.number ?? 0;
  const last = items.at(-1)?.number ?? 0;
  return {
    type: "feed",
    id: "messages",
    window: { first, last, total: last, has_earlier: first > 1 },
    items,
    filters: [
      { id: "api", label: "api" },
      { id: "done", label: "Done" },
    ],
    search: true,
    ...overrides,
  };
}

export const SUITE_LIST: PanelBlock = {
  type: "list",
  id: "suites",
  groups: [
    {
      title: "Suites",
      count: 2,
      rows: [
        { id: "unit", title: "Unit" },
        { id: "e2e", title: "End to end" },
      ],
    },
  ],
};

/** A two-tab release panel: Overview with metrics and actions, Activity with a feed. */
export function releasePanelTree(): PanelTree {
  return {
    protocol_version: 1,
    header: {
      type: "header",
      title: "Release v1.4.0",
      subtitle: "Checks for the next stable release",
      state: { tone: "neutral", word: "Running" },
      metrics: [{ label: "Elapsed", value: "4m" }],
      actions: [RERUN_ACTION],
      menu: [PUBLISH_ACTION],
    },
    tabs: [
      {
        id: "overview",
        title: "Overview",
        blocks: [
          {
            type: "metric_grid",
            metrics: [
              { label: "Passed", value: 41 },
              { label: "Failed", value: 1, hint: "lint" },
            ],
          },
          {
            type: "progress",
            label: "Checks",
            total: 48,
            segments: [
              { label: "Passed", tone: "neutral", value: 41 },
              { label: "Failed", tone: "danger", value: 1 },
            ],
          },
          { type: "action", action: RERUN_ACTION, text: "Run every suite again." },
          SUITE_LIST,
        ],
      },
      { id: "activity", title: "Activity", blocks: [ACTIVITY_FEED] },
    ],
  };
}

export function fullFrame(revision: string, tree: PanelTree = releasePanelTree()): PanelViewFrame {
  return {
    view_session: FIXTURE_VIEW_SESSION,
    revision,
    generation: 1,
    handlers: ["tab.select"],
    payload: { view: "v1", panel: tree },
  };
}

export function patchFrame(
  from: string,
  to: string,
  ops: NonNullable<PanelViewFrame["patch"]>["ops"]
): PanelViewFrame {
  return {
    view_session: FIXTURE_VIEW_SESSION,
    revision: to,
    generation: 1,
    handlers: ["tab.select"],
    patch: { from, to, ops, view_id: "panel" },
  };
}

export function collectionFrame(
  to: string,
  collection: Omit<PanelViewCollection, "from"> & { from: string }
): PanelViewFrame {
  return {
    view_session: FIXTURE_VIEW_SESSION,
    revision: to,
    generation: 1,
    handlers: ["tab.select"],
    collection,
  };
}

// The rich visualization kinds keep their fixtures in sibling files so this one stays small.
export {
  ACTIVITY_LOG_BLOCK,
  BRANCH_GRAPH_BLOCK,
  CONFLICT_MATRIX_BLOCK,
  FINDINGS_BLOCK,
  LANES_BLOCK,
  VIZ_FIXTURE_NOW,
} from "./panel-history-fixtures";
export {
  SPEC_CYCLE_STATES,
  type SpecCycleState,
  specCyclePanelTree,
  specCycleStateTree,
  VISUALIZATION_FIXTURES,
} from "./panel-spec-cycle-tree";
export {
  BUDGET_METER_BLOCK,
  CHECKS_BLOCK,
  CRITICAL_PATH_BLOCK,
  DAG_BLOCK,
  DAG_SHORT_LABEL_BLOCK,
  RUN_TRANSIT_BLOCK,
  STAGE_TRACK_BLOCK,
} from "./panel-visualization-fixtures";
