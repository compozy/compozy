/**
 * Shell, rail, transcript, and header fixtures for the "Release checks" extension
 * (`v2.4 mobile release`). Pinned timestamps only. Re-exported from `./fixtures-release.ts`.
 */
import { primarySessionFixture, sessionRuntimeWithModel } from "@/systems/session/mocks/fixtures";
import type { SessionPayload } from "@/systems/session/types";

import type { CatalogAction, CatalogBlock, CatalogMetric } from "./catalog-types";

export const RELEASE_NOW_ISO = "2026-12-09T16:30:00Z";
export const RELEASE_NOW_MS = Date.parse(RELEASE_NOW_ISO);

/** Single source of truth for v2.4 mobile release counts and run timing across every state. */
export const RELEASE_SNAPSHOT = {
  totalChecks: 16,
  passedChecks: 11,
  runningChecks: 3,
  pendingSignoffs: 1,
  failedChecks: 1,
  needsOperator: 2,
  unreadLog: 2,
  startedMinutesAgo: 90,
  elapsedLabel: "1h 30m",
} as const;

export function releaseIsoAgo(minutes: number, seconds = 0): string {
  return new Date(RELEASE_NOW_MS - (minutes * 60 + seconds) * 1000).toISOString();
}

export interface ReleaseTranscriptTurn {
  id: string;
  role: "user" | "agent";
  text: string;
}

export const RELEASE_MAIN_SESSION: SessionPayload = {
  ...primarySessionFixture,
  id: "sess-rel-v24",
  name: "v2.4 mobile release",
  agent_name: "claude",
  runtime: sessionRuntimeWithModel("claude"),
  workspace_id: "ws-mobile-app",
  workspace_path: "/Users/pedronauck/Dev/mobile-app",
  state: "active",
  badge: "running",
  branch: "release/2.4.0",
  archived_at: null,
  created_at: releaseIsoAgo(RELEASE_SNAPSHOT.startedMinutesAgo),
  updated_at: releaseIsoAgo(0, 18),
  pull_request: null,
  pull_request_lookup: null,
};

export const RELEASE_SIBLING_SESSIONS: readonly SessionPayload[] = [
  {
    ...primarySessionFixture,
    id: "sess-rel-push",
    name: "iOS 18 push notification entitlements",
    agent_name: "claude",
    runtime: sessionRuntimeWithModel("claude"),
    workspace_id: "ws-mobile-app",
    workspace_path: "/Users/pedronauck/Dev/mobile-app",
    state: "active",
    badge: "done",
    branch: "fix/ios-push-entitlements",
    archived_at: null,
    created_at: releaseIsoAgo(140),
    updated_at: releaseIsoAgo(22),
    pull_request: null,
    pull_request_lookup: null,
  },
  {
    ...primarySessionFixture,
    id: "sess-rel-store",
    name: "Play Store localized release notes",
    agent_name: "codex",
    runtime: sessionRuntimeWithModel("codex"),
    workspace_id: "ws-mobile-app",
    workspace_path: "/Users/pedronauck/Dev/mobile-app",
    state: "active",
    badge: "idle",
    branch: "chore/play-store-locales",
    archived_at: null,
    created_at: releaseIsoAgo(220),
    updated_at: releaseIsoAgo(51),
    pull_request: null,
    pull_request_lookup: null,
  },
];

export function releaseTranscriptTurns(
  needsOperator: number = RELEASE_SNAPSHOT.needsOperator
): readonly ReleaseTranscriptTurn[] {
  const reviewWord = needsOperator === 1 ? "item still needs" : "items still need";
  return [
    {
      id: "rel-turn-1",
      role: "user",
      text: "Run the v2.4 mobile release checklist across iOS 418 and Android 418 before submission.",
    },
    {
      id: "rel-turn-2",
      role: "agent",
      text: [
        "Opened **Release checks** for **v2.4 mobile release** (build `418`).",
        "",
        `- **Preflight**: ${RELEASE_SNAPSHOT.passedChecks} of ${RELEASE_SNAPSHOT.totalChecks} checks passed, ${RELEASE_SNAPSHOT.runningChecks} running, ${RELEASE_SNAPSHOT.pendingSignoffs} waiting on sign-off, and ${RELEASE_SNAPSHOT.failedChecks} failed.`,
        "- **Store listings**: 8 of 10 locales verified; Japanese and German screenshot sets are in review.",
        `- **Needs you**: ${needsOperator} ${reviewWord} your review in the Release checks panel before public rollout.`,
      ].join("\n"),
    },
  ];
}

export const RELEASE_TRANSCRIPT_TURNS: readonly ReleaseTranscriptTurn[] = releaseTranscriptTurns();

export const RELEASE_HEADER_ACTIONS: readonly CatalogAction[] = [
  {
    id: "act-rerun-failed",
    label: "Re-run failed",
    tool: "ext__release_checks__rerun",
    input: { release_id: "rel-240", scope: "failed" },
    tone: "default",
  },
  {
    id: "act-publish",
    label: "Submit build",
    tool: "ext__release_checks__submit",
    input: { release_id: "rel-240", build: 418 },
    tone: "primary",
    confirm: {
      title: "Submit v2.4.0 build 418?",
      body: "Sends build 418 to App Store Review and Play Store beta track. Active checks continue in the background.",
      actionLabel: "Submit build",
    },
  },
];

export const RELEASE_HEADER_MENU: readonly CatalogAction[] = [
  {
    id: "menu-export",
    label: "Export checklist report",
    tool: "ext__release_checks__export",
    input: { release_id: "rel-240", format: "json" },
  },
  {
    id: "menu-refresh",
    label: "Refresh store status",
    tool: "ext__release_checks__refresh",
    input: { release_id: "rel-240" },
  },
  {
    id: "menu-cancel",
    label: "Cancel release",
    tool: "ext__release_checks__cancel",
    input: { release_id: "rel-240" },
    tone: "destructive",
    confirm: {
      title: "Cancel v2.4 mobile release?",
      body: "Stops pending checks and marks build 418 as cancelled. Uploaded beta binaries stay in TestFlight.",
      actionLabel: "Cancel release",
    },
  },
];

export const RELEASE_HEADER_METRICS: readonly CatalogMetric[] = [
  {
    id: "m-passed",
    label: "Checks passed",
    value: `${RELEASE_SNAPSHOT.passedChecks} / ${RELEASE_SNAPSHOT.totalChecks}`,
    numericValue: RELEASE_SNAPSHOT.passedChecks,
    suffix: ` / ${RELEASE_SNAPSHOT.totalChecks}`,
  },
  {
    id: "m-waiting",
    label: "Needs you",
    value: String(RELEASE_SNAPSHOT.needsOperator),
    numericValue: RELEASE_SNAPSHOT.needsOperator,
  },
  {
    id: "m-elapsed",
    label: "Elapsed",
    value: RELEASE_SNAPSHOT.elapsedLabel,
    hint: `Run started ${RELEASE_SNAPSHOT.startedMinutesAgo} min ago`,
  },
];

export const RELEASE_HEADER_BLOCK: Extract<CatalogBlock, { type: "header" }> = {
  id: "blk-header",
  type: "header",
  title: "v2.4 mobile release",
  subtitle: "iOS 2.4.0 (418) and Android 2.4.0 (418) preflight verification",
  state: { word: "Checking", tone: "neutral", glyph: "running" },
  metrics: RELEASE_HEADER_METRICS,
  actions: RELEASE_HEADER_ACTIONS,
  menu: RELEASE_HEADER_MENU,
};
