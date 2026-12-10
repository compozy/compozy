/**
 * States 1 through 7 of `swarm-11-block-catalog` (`header-tabs`, `list`, `list-session-rows`,
 * `feed`, `feed-no-match`, `attention`, `progress-metrics`).
 */
import type { CatalogBlock } from "../swarm-shared/catalog/catalog-types";
import {
  RELEASE_LIST_GROUPS,
  RELEASE_LOCALE_SEGMENTS,
  RELEASE_PROGRESS_SEGMENTS,
  RELEASE_READINESS_METRICS,
  RELEASE_SESSION_BOUND_GROUPS,
  RELEASE_SNAPSHOT,
} from "../swarm-shared/catalog/fixtures-release";
import {
  RELEASE_ATTENTION_ITEMS,
  RELEASE_EARLIER_FEED_ITEMS,
  RELEASE_FEED_ITEMS,
} from "../swarm-shared/catalog/fixtures-release-rich";
import type { CatalogPreset } from "./catalog-presets";

const SPLIT_GATE_LIST: Extract<CatalogBlock, { type: "list" }> = {
  id: "split-list",
  type: "list",
  groups: [
    {
      id: "split-grp-gates",
      title: "Submission gates",
      count: 3,
      collapsed: false,
      hideHeader: true,
      rows: [
        {
          id: "gate-signing",
          title: "iOS signing certificate",
          subtitle: "Expires in 4 hours",
          tags: ["ios"],
          actions: [],
        },
        {
          id: "gate-android",
          title: "Android 14 crash floor",
          subtitle: "99.1% vs 99.5% target",
          tags: ["android"],
          actions: [],
        },
        {
          id: "gate-smoke",
          title: "Device lab smoke suite",
          subtitle: "24 of 24 passed",
          tags: ["qa"],
          actions: [],
        },
      ],
    },
  ],
};

const SPLIT_GATE_DETAIL: readonly CatalogBlock[] = [
  {
    id: "split-detail-text",
    type: "text",
    spans: [
      { kind: "text", value: "Profile " },
      { kind: "code", value: "com.acme.mobile.appstore" },
      { kind: "text", value: " was last rotated 364 days ago. Renew before submitting build " },
      { kind: "cite", value: "#14", ref: 14 },
      { kind: "text", value: " to App Store Review." },
    ],
  },
  {
    id: "split-detail-metrics",
    type: "metric_grid",
    columns: 2,
    metrics: [
      { id: "sd-m1", label: "Build", value: "418" },
      { id: "sd-m2", label: "Expires in", value: "4h 00m", tone: "warning" },
    ],
  },
  {
    id: "split-detail-action",
    type: "action",
    action: {
      id: "act-split-renew",
      label: "Renew profile",
      tool: "ext__release_checks__renew_profile",
      input: { build: 418, platform: "ios" },
      tone: "primary",
    },
  },
];

export const BASE_CATALOG_PRESET: CatalogPreset = {
  activeTab: "checks",
  headerDensity: "full",
  attentionCount: RELEASE_SNAPSHOT.needsOperator,
  scrollBody: true,
  blocks: [
    {
      id: "sec-gates",
      type: "section",
      title: "Submission gates",
      blocks: [
        {
          id: "blk-split",
          type: "split",
          secondaryTitle: "iOS signing certificate",
          primary: [SPLIT_GATE_LIST],
          secondary: SPLIT_GATE_DETAIL,
        },
      ],
    },
  ],
};

export const CORE_CATALOG_PRESETS: Record<string, CatalogPreset> = {
  "header-tabs": BASE_CATALOG_PRESET,
  list: {
    activeTab: "checks",
    blocks: [{ id: "blk-list-full", type: "list", groups: RELEASE_LIST_GROUPS }],
  },
  "list-session-rows": {
    activeTab: "checks",
    blocks: [{ id: "blk-list-sessions", type: "list", groups: RELEASE_SESSION_BOUND_GROUPS }],
  },
  feed: {
    activeTab: "log",
    unreadLogCount: RELEASE_SNAPSHOT.unreadLog,
    scrollBody: false,
    blocks: [
      {
        id: "blk-feed-live",
        type: "feed",
        window: { first: 12, last: 15, total: 17, hasEarlier: true },
        items: RELEASE_FEED_ITEMS,
        earlierItems: RELEASE_EARLIER_FEED_ITEMS,
        unreadFrom: 14,
        filters: ["Note", "Done", "Error", "store-qa"],
        search: "",
        initialMarkedNumber: 14,
        initialScrolledUp: true,
        initialNewBelow: RELEASE_SNAPSHOT.unreadLog,
        composer: {
          placeholder: "Add a release note or @mention a check runner…",
          mentions: ["ios-build", "android-build", "store-qa", "release-owner"],
          submit: { action: "ext__release_checks__add_note", field: "text" },
        },
      },
    ],
  },
  "feed-no-match": {
    activeTab: "log",
    scrollBody: false,
    blocks: [
      {
        id: "blk-feed-nomatch",
        type: "feed",
        window: { first: 12, last: 15, total: 17, hasEarlier: false },
        items: RELEASE_FEED_ITEMS,
        filters: ["Note", "Done", "Error", "store-qa"],
        initialFilter: "Error",
        search: "watchOS-companion",
      },
    ],
  },
  attention: {
    activeTab: "checks",
    attentionCount: RELEASE_ATTENTION_ITEMS.length,
    blocks: [
      {
        id: "blk-attention",
        type: "attention",
        sessions: ["sess-and-notes", "sess-ios-418"],
        items: RELEASE_ATTENTION_ITEMS,
      },
    ],
  },
  "progress-metrics": {
    activeTab: "checks",
    blocks: [
      {
        id: "blk-metrics",
        type: "metric_grid",
        columns: 2,
        metrics: RELEASE_READINESS_METRICS,
      },
      {
        id: "sec-progress-main",
        type: "section",
        title: "Preflight breakdown",
        blocks: [
          {
            id: "blk-progress-main",
            type: "progress",
            label: "v2.4.0 preflight checks",
            caption: `${RELEASE_SNAPSHOT.passedChecks} passed · ${RELEASE_SNAPSHOT.totalChecks} total`,
            segments: RELEASE_PROGRESS_SEGMENTS,
            total: RELEASE_SNAPSHOT.totalChecks,
          },
          {
            id: "blk-progress-locales",
            type: "progress",
            label: "Store listing locales",
            caption: "8 of 10 verified",
            segments: RELEASE_LOCALE_SEGMENTS,
            total: 10,
          },
        ],
      },
      {
        id: "sec-progress-loading",
        type: "section",
        title: "Crash telemetry sync",
        blocks: [
          {
            id: "blk-progress-loading",
            type: "progress",
            label: "Beta crash window",
            segments: [],
            total: 10,
            loading: true,
          },
        ],
      },
    ],
  },
};
