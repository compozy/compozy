/**
 * Metrics, progress, form, and action fixtures for the "Release checks" extension.
 * Re-exports shell and list fixtures so callers keep one clean entry point.
 */
import type {
  CatalogAction,
  CatalogFormField,
  CatalogMetric,
  CatalogProgressSegment,
} from "./catalog-types";

import { RELEASE_SNAPSHOT } from "./fixtures-release-shell";

export {
  RELEASE_HEADER_ACTIONS,
  RELEASE_HEADER_BLOCK,
  RELEASE_HEADER_MENU,
  RELEASE_HEADER_METRICS,
  RELEASE_MAIN_SESSION,
  RELEASE_NOW_ISO,
  RELEASE_NOW_MS,
  RELEASE_SIBLING_SESSIONS,
  RELEASE_SNAPSHOT,
  RELEASE_TRANSCRIPT_TURNS,
  releaseIsoAgo,
  releaseTranscriptTurns,
  type ReleaseTranscriptTurn,
} from "./fixtures-release-shell";

export { RELEASE_LIST_GROUPS, RELEASE_SESSION_BOUND_GROUPS } from "./fixtures-release-lists";

export const RELEASE_READINESS_METRICS: readonly CatalogMetric[] = [
  {
    id: "rm-checks",
    label: "Checks passed",
    value: `${RELEASE_SNAPSHOT.passedChecks} / ${RELEASE_SNAPSHOT.totalChecks}`,
    numericValue: RELEASE_SNAPSHOT.passedChecks,
    suffix: ` / ${RELEASE_SNAPSHOT.totalChecks}`,
    hint: `${RELEASE_SNAPSHOT.passedChecks} passed, ${RELEASE_SNAPSHOT.runningChecks} running, ${RELEASE_SNAPSHOT.pendingSignoffs} needs sign-off, ${RELEASE_SNAPSHOT.failedChecks} failed`,
  },
  {
    id: "rm-signoffs",
    label: "Pending sign-offs",
    value: String(RELEASE_SNAPSHOT.pendingSignoffs),
    numericValue: RELEASE_SNAPSHOT.pendingSignoffs,
    hint: "iOS release owner",
  },
  {
    id: "rm-crash",
    label: "Crash-free beta",
    value: "99.4%",
    hint: "Across 8,420 TestFlight and Play beta sessions",
  },
  {
    id: "rm-size",
    label: "iOS binary size",
    value: "42.8 MB",
    hint: "1.4 MB under the 44.2 MB budget",
  },
];

export const RELEASE_PROGRESS_SEGMENTS: readonly CatalogProgressSegment[] = [
  { id: "seg-passed", value: RELEASE_SNAPSHOT.passedChecks, tone: "neutral", label: "Passed" },
  { id: "seg-running", value: RELEASE_SNAPSHOT.runningChecks, tone: "neutral", label: "Running" },
  {
    id: "seg-attention",
    value: RELEASE_SNAPSHOT.pendingSignoffs,
    tone: "attn",
    label: "Needs sign-off",
  },
  {
    id: "seg-failed",
    value: RELEASE_SNAPSHOT.failedChecks,
    tone: "destructive",
    label: "Failed",
  },
];

export const RELEASE_LOCALE_SEGMENTS: readonly CatalogProgressSegment[] = [
  { id: "loc-ready", value: 8, tone: "neutral", label: "Verified locales" },
  { id: "loc-review", value: 2, tone: "neutral", label: "In review" },
];

export const RELEASE_FORM_FIELDS: readonly CatalogFormField[] = [
  {
    name: "release_tag",
    label: "Release tag",
    kind: "text",
    value: "v2.4.0-rc2",
    placeholder: "v2.4.0",
    required: true,
  },
  {
    name: "rollout_percent",
    label: "Initial rollout share",
    kind: "number",
    value: 150,
    min: 1,
    max: 100,
    step: 5,
    unit: "%",
    error: "Rollout share must be between 1% and 100%.",
    required: true,
  },
  {
    name: "track",
    label: "Distribution track",
    kind: "select",
    value: "beta",
    options: [
      { value: "internal", label: "Internal testers" },
      { value: "beta", label: "Open beta (TestFlight and Play)" },
      { value: "production", label: "Production phased rollout" },
    ],
  },
  {
    name: "auto_halt",
    label: "Pause rollout on crash spike",
    kind: "toggle",
    value: true,
    hint: "Halt below 99.5% crash-free.",
  },
  {
    name: "verifier_runtime",
    label: "Verification runtime",
    kind: "runtime",
    value: {
      provider: "claude",
      model: "claude-opus-5-5",
      reasoning_effort: "medium",
    },
  },
];

export const RELEASE_STANDALONE_ACTIONS: readonly {
  id: string;
  description: string;
  action: CatalogAction;
  defaultConfirmOpen?: boolean;
}[] = [
  {
    id: "sa-plain",
    description: "Download the v2.4.0 checklist and sign-off ledger as JSON.",
    action: {
      id: "act-export-json",
      label: "Export checklist JSON",
      tool: "ext__release_checks__export",
      input: { release_id: "rel-240", format: "json" },
      tone: "default",
    },
  },
  {
    id: "sa-confirm",
    description: "Submit build 418 to App Store Review for 100% public rollout.",
    defaultConfirmOpen: true,
    action: {
      id: "act-publish-store",
      label: "Publish to App Store",
      tool: "ext__release_checks__publish",
      input: { release_id: "rel-240", build: 418 },
      tone: "destructive",
      confirm: {
        title: "Publish v2.4.0 to App Store?",
        body: "Submits build 418 for public release to 100% of users. Rolling back requires uploading a new build.",
        actionLabel: "Publish release",
      },
    },
  },
  {
    id: "sa-policy",
    description: "Skip the mandatory two-reviewer QA gate for build 418.",
    action: {
      id: "act-bypass-qa",
      label: "Bypass QA sign-off",
      tool: "ext__release_checks__bypass_qa",
      input: { release_id: "rel-240" },
      tone: "default",
      disabledReason: "Denied by release policy: production releases require two sign-offs.",
    },
  },
  {
    id: "sa-inflight",
    description: "Uploading 48.2 MB dSYM bundle for build 418 to crash collector.",
    action: {
      id: "act-upload-dsym",
      label: "Uploading dSYM bundle…",
      tool: "ext__release_checks__upload_dsym",
      input: { release_id: "rel-240", build: 418 },
      tone: "primary",
      inFlight: true,
    },
  },
];
