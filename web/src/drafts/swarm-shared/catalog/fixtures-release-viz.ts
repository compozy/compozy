/**
 * Timeline, graph, media strip, and compare fixtures for the "Release checks" extension.
 * Re-exported from `./fixtures-release-rich.ts`.
 */
import {
  CHECKOUT_AFTER_SVG,
  COMPARE_CHECKOUT_AFTER_SVG,
  COMPARE_CHECKOUT_BEFORE_SVG,
  ONBOARDING_LARGE_SVG,
  ONBOARDING_SMALL_SVG,
  REAL_ASSET_SHOTS,
  STORE_NOTIFICATIONS_SVG,
  STORE_OFFLINE_SVG,
} from "./catalog-assets";
import type {
  CatalogCompareAsset,
  CatalogGraphEdge,
  CatalogGraphNode,
  CatalogMediaSeries,
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
} from "./catalog-types";
import { RELEASE_SNAPSHOT, releaseIsoAgo } from "./fixtures-release-shell";

export const RELEASE_TIMELINE_RANGE = {
  from: releaseIsoAgo(RELEASE_SNAPSHOT.startedMinutesAgo),
  to: releaseIsoAgo(0),
};

export const RELEASE_TIMELINE_LANES: readonly CatalogTimelineLane[] = [
  { id: "ios-build", title: "iOS build", subtitle: "Xcode Cloud", sessionId: "sess-ios-418" },
  { id: "android-build", title: "Android build", subtitle: "Gradle 8.9" },
  { id: "store-assets", title: "Store assets", subtitle: "10 locales" },
  { id: "qa-smoke", title: "Device smoke", subtitle: "Lab matrix" },
  { id: "signoff", title: "Sign-off", subtitle: "Release gate" },
];

/** Includes a clear idle stretch between 74m and 41m ago so axis breaks engage naturally. */
export const RELEASE_TIMELINE_SPANS: readonly CatalogTimelineSpan[] = [
  {
    id: "sp-ios-1",
    lane: "ios-build",
    from: releaseIsoAgo(88),
    to: releaseIsoAgo(75),
    tone: "done",
    label: "Archive 418",
    note: "Archived universal IPA in 13m",
  },
  {
    id: "sp-and-1",
    lane: "android-build",
    from: releaseIsoAgo(87),
    to: releaseIsoAgo(74),
    tone: "done",
    label: "Signed AAB",
    note: "Signed release bundle in 13m",
  },
  {
    id: "sp-ios-2",
    lane: "ios-build",
    from: releaseIsoAgo(41),
    to: releaseIsoAgo(24),
    tone: "done",
    label: "Notarize",
    note: "Apple notarization succeeded",
  },
  {
    id: "sp-ios-3",
    lane: "ios-build",
    from: releaseIsoAgo(24),
    to: releaseIsoAgo(0),
    tone: "running",
    label: "Upload dSYM",
    note: "Uploading 48.2 MB symbol archive",
  },
  {
    id: "sp-and-2",
    lane: "android-build",
    from: releaseIsoAgo(40),
    to: releaseIsoAgo(26),
    tone: "failed",
    label: "Crash gate",
    note: "Android 14 beta dipped to 99.1%",
  },
  {
    id: "sp-and-3",
    lane: "android-build",
    from: releaseIsoAgo(26),
    to: releaseIsoAgo(0),
    tone: "waiting",
    label: "Awaiting decision",
    note: "Waiting on rollout threshold decision",
  },
  {
    id: "sp-assets-1",
    lane: "store-assets",
    from: releaseIsoAgo(38),
    to: releaseIsoAgo(12),
    tone: "done",
    label: "8 locales",
    note: "Verified 8 of 10 store locales",
  },
  {
    id: "sp-assets-2",
    lane: "store-assets",
    from: releaseIsoAgo(12),
    to: releaseIsoAgo(0),
    tone: "attention",
    label: "ja-JP wrap",
    note: "Needs re-capture for Japanese headline",
  },
  {
    id: "sp-qa-1",
    lane: "qa-smoke",
    from: releaseIsoAgo(30),
    to: releaseIsoAgo(7),
    tone: "done",
    label: "24/24 smoke",
    note: "All device lab tests passed",
  },
  {
    id: "sp-signoff-1",
    lane: "signoff",
    from: releaseIsoAgo(14),
    to: releaseIsoAgo(0),
    tone: "waiting",
    label: "Needs review",
    note: "Waiting on QA and iOS owner approval",
  },
];

export const RELEASE_TIMELINE_MARKS: readonly CatalogTimelineMark[] = [
  {
    id: "mk-1",
    lane: "ios-build",
    at: releaseIsoAgo(75),
    ref: 9,
    label: "IPA uploaded (#9)",
    kind: "event",
  },
  {
    id: "mk-2",
    lane: "android-build",
    at: releaseIsoAgo(27),
    ref: 13,
    label: "Crash threshold tripped (#13)",
    kind: "failed",
  },
  {
    id: "mk-3",
    lane: "store-assets",
    at: releaseIsoAgo(14),
    ref: 14,
    label: "Profile expiry flagged (#14)",
    kind: "attention",
  },
  {
    id: "mk-4",
    lane: "qa-smoke",
    at: releaseIsoAgo(4),
    ref: 15,
    label: "Symbol audit finished (#15)",
    kind: "event",
  },
];

export const RELEASE_GRAPH_SMALL_NODES: readonly CatalogGraphNode[] = [
  { id: "n-tag", title: "v2.4.0-rc2 tag", subtitle: "Git ref", state: "done" },
  {
    id: "n-ios",
    title: "iOS build 418",
    subtitle: "Xcode Cloud",
    state: "running",
    sessionId: "sess-ios-418",
  },
  { id: "n-and", title: "Android build 418", subtitle: "Gradle 8.9", state: "failed" },
  { id: "n-shots", title: "Store captures", subtitle: "10 locales", state: "attention" },
  { id: "n-smoke", title: "Device smoke", subtitle: "24 tests", state: "done" },
  { id: "n-submit", title: "Store submit", subtitle: "Release gate", state: "idle" },
];

export const RELEASE_GRAPH_SMALL_EDGES: readonly CatalogGraphEdge[] = [
  {
    id: "e-1",
    from: "n-tag",
    to: "n-ios",
    weight: 3,
    label: "3 artifacts",
    notes: ["IPA archive", "dSYM bundle", "Privacy manifest"],
  },
  {
    id: "e-2",
    from: "n-tag",
    to: "n-and",
    weight: 2,
    label: "2 artifacts",
    notes: ["Signed AAB", "ProGuard map"],
  },
  {
    id: "e-3",
    from: "n-ios",
    to: "n-shots",
    weight: 4,
    label: "4 captures",
    notes: ["Checkout v2.4", "Welcome hero", "Offline banner", "Alerts"],
  },
  {
    id: "e-4",
    from: "n-ios",
    to: "n-smoke",
    weight: 2,
    label: "2 suites",
    notes: ["iPhone 16 Pro", "iPad Air"],
  },
  {
    id: "e-5",
    from: "n-and",
    to: "n-smoke",
    weight: 2,
    label: "2 suites",
    notes: ["Pixel 9", "Android 14 emulator"],
  },
  {
    id: "e-6",
    from: "n-shots",
    to: "n-submit",
    weight: 1,
    label: "metadata",
    notes: ["App Store Connect sync"],
  },
  {
    id: "e-7",
    from: "n-smoke",
    to: "n-submit",
    weight: 3,
    label: "3 sign-offs",
    notes: ["QA green", "Billing verified", "Crash floor"],
  },
];

const COMPACT_STAGE_SEEDS = [
  "tag-verify",
  "ios-compile",
  "ios-sign",
  "ios-notarize",
  "ios-dsym",
  "and-compile",
  "and-sign",
  "and-lint",
  "and-proguard",
  "locale-en",
  "locale-ja",
  "locale-de",
  "locale-fr",
  "locale-es",
  "smoke-ios",
  "smoke-and",
  "billing-qa",
  "crash-gate",
  "legal-notice",
  "store-submit",
] as const;

export const RELEASE_GRAPH_COMPACT_NODES: readonly CatalogGraphNode[] = COMPACT_STAGE_SEEDS.map(
  (id, idx) => ({
    id,
    title: id,
    state:
      idx === 17
        ? "failed"
        : idx === 10
          ? "attention"
          : idx < 8
            ? "done"
            : idx < 15
              ? "running"
              : "idle",
  })
);

export const RELEASE_GRAPH_COMPACT_EDGES: readonly CatalogGraphEdge[] = [
  { id: "ce-1", from: "tag-verify", to: "ios-compile", weight: 2 },
  { id: "ce-2", from: "tag-verify", to: "and-compile", weight: 2 },
  { id: "ce-3", from: "ios-compile", to: "ios-sign", weight: 1 },
  { id: "ce-4", from: "ios-sign", to: "ios-notarize", weight: 1 },
  { id: "ce-5", from: "ios-sign", to: "ios-dsym", weight: 1 },
  { id: "ce-6", from: "and-compile", to: "and-sign", weight: 1 },
  { id: "ce-7", from: "and-compile", to: "and-lint", weight: 1 },
  { id: "ce-8", from: "and-sign", to: "and-proguard", weight: 1 },
  { id: "ce-9", from: "ios-notarize", to: "locale-en", weight: 2 },
  { id: "ce-10", from: "ios-notarize", to: "locale-ja", weight: 2 },
  { id: "ce-11", from: "ios-notarize", to: "locale-de", weight: 1 },
  { id: "ce-12", from: "ios-notarize", to: "locale-fr", weight: 1 },
  { id: "ce-13", from: "ios-notarize", to: "locale-es", weight: 1 },
  { id: "ce-14", from: "ios-notarize", to: "smoke-ios", weight: 3 },
  { id: "ce-15", from: "and-sign", to: "smoke-and", weight: 3 },
  { id: "ce-16", from: "smoke-ios", to: "billing-qa", weight: 2 },
  { id: "ce-17", from: "smoke-and", to: "crash-gate", weight: 4 },
  { id: "ce-18", from: "locale-en", to: "store-submit", weight: 1 },
  { id: "ce-19", from: "locale-ja", to: "store-submit", weight: 1 },
  { id: "ce-20", from: "billing-qa", to: "store-submit", weight: 2 },
  { id: "ce-21", from: "crash-gate", to: "store-submit", weight: 2 },
  { id: "ce-22", from: "legal-notice", to: "store-submit", weight: 1 },
  { id: "ce-23", from: "tag-verify", to: "legal-notice", weight: 1 },
];

export const RELEASE_MEDIA_SERIES: readonly CatalogMediaSeries[] = [
  {
    id: "ser-ios-67",
    title: "iOS 6.7-inch store captures",
    items: [
      {
        id: "med-1",
        asset: CHECKOUT_AFTER_SVG,
        caption: "Checkout sheet v2.4",
        meta: "1200 × 750 · 48 KB",
        takenAt: releaseIsoAgo(11),
        width: 1200,
        height: 750,
        ref: 15,
      },
      {
        id: "med-3",
        asset: "",
        retryAsset: STORE_NOTIFICATIONS_SVG,
        caption: "ja-JP push alerts frame",
        meta: "1200 × 750 · Retry available",
        takenAt: releaseIsoAgo(6),
        width: 1200,
        height: 750,
        ref: 14,
        failed: true,
      },
      {
        id: "med-2",
        asset: STORE_OFFLINE_SVG,
        caption: "Offline sync banner",
        meta: "1200 × 750 · 42 KB",
        takenAt: releaseIsoAgo(10),
        width: 1200,
        height: 750,
        ref: 15,
      },
      {
        id: "med-4",
        asset: REAL_ASSET_SHOTS.desktop,
        caption: "Workspace handoff overview",
        meta: "2400 × 1500 · 275 KB",
        takenAt: releaseIsoAgo(3),
        width: 2400,
        height: 1500,
        ref: 15,
      },
    ],
  },
  {
    id: "ser-android-tab",
    title: "Android tablet captures",
    items: [
      {
        id: "med-5",
        asset: REAL_ASSET_SHOTS.files,
        caption: "Split-pane files drawer",
        meta: "2400 × 1500 · 221 KB",
        takenAt: releaseIsoAgo(14),
        width: 2400,
        height: 1500,
      },
      {
        id: "med-7",
        asset: "",
        caption: "de-DE landscape capture",
        meta: "Rendering thumbnail…",
        takenAt: releaseIsoAgo(1),
        loading: true,
      },
      {
        id: "med-6",
        asset: REAL_ASSET_SHOTS.tasks,
        caption: "Release checklist view",
        meta: "2400 × 1500 · 183 KB",
        takenAt: releaseIsoAgo(8),
        width: 2400,
        height: 1500,
      },
    ],
  },
];

export const RELEASE_COMPARE_MATCHING: { before: CatalogCompareAsset; after: CatalogCompareAsset } =
  {
    before: {
      asset: COMPARE_CHECKOUT_BEFORE_SVG,
      caption: "v2.3.4 checkout sheet (baseline)",
      width: 960,
      height: 320,
    },
    after: {
      asset: COMPARE_CHECKOUT_AFTER_SVG,
      caption: "v2.4.0 build 418 (annual pill + full-width CTA)",
      width: 960,
      height: 320,
    },
  };

export const RELEASE_COMPARE_MISMATCHED: {
  before: CatalogCompareAsset;
  after: CatalogCompareAsset;
} = {
  before: {
    asset: ONBOARDING_SMALL_SVG,
    caption: "iPhone 15 compact layout",
    width: 1170,
    height: 585,
  },
  after: {
    asset: ONBOARDING_LARGE_SVG,
    caption: "iPad Air wide layout",
    width: 2360,
    height: 786,
  },
};
