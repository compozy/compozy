/**
 * States 8 through 14 of `swarm-11-block-catalog` (`timeline`, `graph`, `media`, `compare`,
 * `form`, `action`, `text-banner-empty`).
 */
import {
  RELEASE_FORM_FIELDS,
  RELEASE_HEADER_MENU,
  RELEASE_STANDALONE_ACTIONS,
} from "../swarm-shared/catalog/fixtures-release";
import {
  RELEASE_COMPARE_MATCHING,
  RELEASE_COMPARE_MISMATCHED,
  RELEASE_GRAPH_COMPACT_EDGES,
  RELEASE_GRAPH_COMPACT_NODES,
  RELEASE_GRAPH_SMALL_EDGES,
  RELEASE_GRAPH_SMALL_NODES,
  RELEASE_MEDIA_SERIES,
  RELEASE_TIMELINE_LANES,
  RELEASE_TIMELINE_MARKS,
  RELEASE_TIMELINE_RANGE,
  RELEASE_TIMELINE_SPANS,
} from "../swarm-shared/catalog/fixtures-release-rich";
import type { CatalogPreset } from "./catalog-presets";

export const VIZ_CATALOG_PRESETS: Record<string, CatalogPreset> = {
  timeline: {
    activeTab: "pipeline",
    blocks: [
      {
        id: "blk-timeline",
        type: "timeline",
        lanes: RELEASE_TIMELINE_LANES,
        spans: RELEASE_TIMELINE_SPANS,
        marks: RELEASE_TIMELINE_MARKS,
        range: RELEASE_TIMELINE_RANGE,
        replay: true,
        initialPosition: "live",
      },
    ],
  },
  graph: {
    activeTab: "pipeline",
    blocks: [
      {
        id: "blk-graph",
        type: "graph",
        nodes: RELEASE_GRAPH_SMALL_NODES,
        edges: RELEASE_GRAPH_SMALL_EDGES,
        compactNodes: RELEASE_GRAPH_COMPACT_NODES,
        compactEdges: RELEASE_GRAPH_COMPACT_EDGES,
        replay: false,
        tableLabel: "Release check dependencies",
        initialMode: "small",
      },
    ],
  },
  media: {
    activeTab: "captures",
    blocks: [{ id: "blk-media", type: "media_strip", series: RELEASE_MEDIA_SERIES }],
  },
  compare: {
    activeTab: "captures",
    blocks: [
      {
        id: "sec-cmp-1",
        type: "section",
        title: "Checkout sheet · v2.3 vs v2.4",
        blocks: [
          {
            id: "blk-cmp-1",
            type: "compare",
            before: RELEASE_COMPARE_MATCHING.before,
            after: RELEASE_COMPARE_MATCHING.after,
            initialPosition: 52,
          },
        ],
      },
      {
        id: "sec-cmp-2",
        type: "section",
        title: "Welcome screen · iPhone vs iPad",
        blocks: [
          {
            id: "blk-cmp-2",
            type: "compare",
            before: RELEASE_COMPARE_MISMATCHED.before,
            after: RELEASE_COMPARE_MISMATCHED.after,
            initialPosition: 46,
          },
        ],
      },
    ],
  },
  form: {
    activeTab: "settings",
    blocks: [
      {
        id: "blk-form",
        type: "form",
        fields: RELEASE_FORM_FIELDS,
        submitting: false,
        submit: {
          action: {
            id: "act-save-release-cfg",
            label: "Save release settings",
            tool: "ext__release_checks__update_settings",
            input: { release_id: "rel-240" },
            fields: ["release_tag", "rollout_percent", "track", "auto_halt", "verifier_runtime"],
            tone: "primary",
          },
        },
      },
    ],
  },
  action: {
    activeTab: "checks",
    blocks: [
      {
        id: "sec-actions",
        type: "section",
        title: "Release submission",
        blocks: RELEASE_STANDALONE_ACTIONS.map(entry => ({
          id: entry.id,
          type: "action" as const,
          description: entry.description,
          action: entry.action,
          defaultConfirmOpen: entry.defaultConfirmOpen,
        })),
      },
      {
        id: "sec-menu",
        type: "section",
        title: "More release controls",
        blocks: [
          {
            id: "blk-menu",
            type: "menu",
            label: "More release actions",
            items: RELEASE_HEADER_MENU,
          },
        ],
      },
    ],
  },
  "text-banner-empty": {
    activeTab: "log",
    topBanner: {
      id: "bn-danger",
      type: "banner",
      tone: "danger",
      text: "iOS signing profile expires in 4 hours. Renew before submission.",
      actions: [
        {
          id: "act-renew-now",
          label: "Renew profile",
          tool: "ext__release_checks__renew_profile",
          input: { build: 418 },
          tone: "destructive",
        },
      ],
    },
    blocks: [
      {
        id: "sec-reviewer-notes",
        type: "section",
        title: "Reviewer notes",
        blocks: [
          {
            id: "txt-spans",
            type: "text",
            spans: [
              { kind: "mention", value: "@store-qa" },
              { kind: "text", value: " verified " },
              { kind: "cite", value: "#14", ref: 14 },
              { kind: "text", value: " in " },
              { kind: "session", value: "sess-ios-418", ref: "sess-ios-418" },
              { kind: "text", value: " with " },
              { kind: "code", value: "fastlane deliver" },
              { kind: "text", value: " (" },
              { kind: "link", value: "release notes", ref: "/releases/v2.4" },
              { kind: "text", value: ", blocked: " },
              {
                kind: "link",
                value: "https://example.invalid/raw",
                ref: "https://example.invalid/raw",
              },
              { kind: "text", value: ")." },
            ],
          },
        ],
      },
      {
        id: "sec-crash-monitoring",
        type: "section",
        title: "Crash monitoring",
        blocks: [
          {
            id: "bn-attn",
            type: "banner",
            tone: "attention",
            text: "Android 14 beta dipped to 99.1% crash-free. Hold rollout until verified.",
            actions: [
              {
                id: "act-inspect-crash",
                label: "Inspect crashes",
                tool: "ext__release_checks__crashes",
                input: { platform: "android" },
              },
            ],
          },
          {
            id: "blk-empty-demo",
            type: "empty",
            text: "No crash regressions on iOS 18",
            hint: "TestFlight build 418 reports appear here.",
            action: {
              id: "act-run-smoke",
              label: "Run smoke test",
              tool: "ext__release_checks__smoke",
              input: { platform: "ios" },
            },
          },
        ],
      },
      {
        id: "sec-store-submission",
        type: "section",
        title: "Store submission",
        blocks: [
          {
            id: "bn-neutral",
            type: "banner",
            tone: "neutral",
            text: "Scheduled release freeze begins in 90 minutes. Active uploads finish normally.",
            actions: [
              {
                id: "act-freeze-window",
                label: "View window",
                tool: "ext__release_checks__freeze",
                input: {},
              },
            ],
          },
          {
            id: "blk-unsup-fallback",
            type: "unsupported",
            unknownType: "store_preview_card_v2",
            fallback: {
              id: "blk-unsup-fallback-text",
              type: "text",
              spans: [
                {
                  kind: "text",
                  value: "App Store preview: v2.4.0 (418) ready in 8 of 10 locales.",
                },
              ],
            },
          },
          {
            id: "blk-unsup-plain",
            type: "unsupported",
            unknownType: "release_heatmap_v2",
          },
        ],
      },
    ],
  },
};
