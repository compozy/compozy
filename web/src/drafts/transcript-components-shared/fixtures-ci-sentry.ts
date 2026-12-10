/**
 * Unified GitHub Actions CI run #4821 timeline (`TranscriptBlock v1` + matching `SessionPullRequestFacts`).
 *
 * Every stage derives BOTH the card tree and the window topbar PR chip from one source of truth
 * (F09), and keeps card height compact (~360–400 px, F16):
 * - Drops the duplicate "Passed" stat (the progress bar carries it); keeps Duration & Flaky retries.
 * - Leads with active/failed Playwright jobs, each with a muted second reason line.
 * - Folds the 4 passed jobs into one calm summary line.
 * - Shows only actions that are truthful for the current frame.
 */
import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";

import type {
  CardBadgeProps,
  TranscriptAction,
  TranscriptBlock,
  TranscriptNode,
  TranscriptTone,
} from "./types";

export type CiTimelineStage = "midFlight" | "oneFailed" | "settledFailed" | "rerunQueued";

export interface CiTimelineFrame {
  readonly stage: CiTimelineStage;
  readonly block: TranscriptBlock;
  readonly prFacts: SessionPullRequestFacts;
  readonly summaryText: string;
}

/** Exact `prompt_session` message when only `e2e-chromium` has failed (`oneFailed`). */
export const CI_FAILURE_SUMMARY_ONE_FAILED_TEXT =
  "CI run #4821 on fix/checkout-flake failed in e2e-chromium (2m 18s, TimeoutError on [data-test=pay], retry 3 of 3) while e2e-webkit is still running. Start inspecting payment-submit.spec.ts.";

/** Exact `prompt_session` message once both Playwright jobs fail (`settledFailed` & `04 stale`). */
export const CI_FAILURE_SUMMARY_TEXT =
  "CI run #4821 on fix/checkout-flake failed in e2e-chromium (2m 18s) and e2e-webkit (2m 49s) with 3 flaky retries. Inspect both failing Playwright specs and propose a fix.";

interface JobItemSpec {
  readonly id: string;
  readonly name: string;
  readonly statusLabel: string;
  readonly statusTone: TranscriptTone;
  readonly meta: string;
  readonly reason: string;
}

function buildPrFacts(
  state: "pending" | "failing",
  passed: number,
  failed: number,
  pending: number,
  failedNames: string[]
): SessionPullRequestFacts {
  return {
    branch: "fix/checkout-flake",
    pull_request: {
      provider: "github",
      number: 948,
      url: "https://github.com/compozy/compozy/pull/948",
      state: "open",
      draft: false,
      head_sha: "9c4e1a2f80",
      checks: {
        state,
        passed,
        failed,
        pending,
        failed_names: failedNames,
      },
      review_decision: "review_required",
      mergeable: "mergeable",
      ready_to_merge: false,
    },
    pull_request_lookup: {
      state: "ok",
      cause: "",
      observed_at: "2026-12-09T14:28:00Z",
      stale: false,
    },
  };
}

function buildJobNode(job: JobItemSpec): TranscriptNode {
  return {
    type: "stack",
    id: `ci-job-${job.id}`,
    props: { direction: "vertical", gap: "sm" },
    children: [
      {
        type: "stack",
        props: { direction: "horizontal", gap: "sm" },
        children: [
          { type: "text", props: { content: job.name, tone: "default", weight: "medium" } },
          { type: "badge", props: { label: job.statusLabel, tone: job.statusTone } },
          { type: "text", props: { content: job.meta, tone: "muted", weight: "regular" } },
        ],
      },
      {
        type: "text",
        props: { content: job.reason, tone: "muted", weight: "regular" },
      },
    ],
  };
}

function buildCiCardBlock(config: {
  badge: CardBadgeProps;
  duration: string;
  durationDelta?: string;
  durationTone?: TranscriptTone;
  retries: number;
  retriesDelta: string;
  retriesTone: TranscriptTone;
  progressLabel: string;
  progressTone: TranscriptTone;
  jobs: readonly JobItemSpec[];
  actions: readonly TranscriptAction[];
}): TranscriptBlock {
  return {
    block: "v1",
    footer: "From GitHub Actions",
    root: {
      type: "card",
      props: {
        icon: "github",
        title: "CI #4821 · fix/checkout-flake",
        subtitle: "PR #948 · commit 9c4e1a2",
        badge: config.badge,
      },
      children: [
        {
          type: "stack",
          props: { direction: "horizontal", gap: "md", columns: 2 },
          children: [
            {
              type: "stat",
              id: "ci-duration",
              props: {
                label: "Duration",
                icon: "clock",
                value: config.duration,
                ...(config.durationDelta ? { delta: config.durationDelta } : {}),
                ...(config.durationTone ? { tone: config.durationTone } : {}),
              },
            },
            {
              type: "stat",
              id: "ci-retries",
              props: {
                label: "Flaky retries",
                icon: "activity",
                value: config.retries,
                delta: config.retriesDelta,
                tone: config.retriesTone,
              },
            },
          ],
        },
        {
          type: "progress",
          id: "ci-progress",
          props: {
            value: 4 / 6,
            label: config.progressLabel,
            tone: config.progressTone,
          },
        },
        {
          type: "stack",
          id: "ci-jobs-summary",
          props: { direction: "vertical", gap: "md" },
          children: [
            ...config.jobs.map(buildJobNode),
            {
              type: "text",
              id: "ci-passed-caption",
              props: {
                content:
                  "4 passed · lint (18s), typecheck (41s), unit (1m 12s), integration (1m 54s)",
                tone: "muted",
                weight: "regular",
              },
            },
          ],
        },
        {
          type: "actions",
          id: "ci-actions",
          props: {
            items: config.actions,
          },
        },
      ],
    },
  };
}

const OPEN_RUN_ACTION: TranscriptAction = {
  id: "open-run",
  title: "Open run",
  kind: "url",
  url: "https://github.com/compozy/compozy/actions/runs/4821",
};

const RERUN_FAILED_ACTION: TranscriptAction = {
  id: "rerun-failed",
  title: "Re-run failed jobs",
  kind: "tool",
  tool: "rerun_failed_jobs",
  input: { run_id: 4821 },
  primary: true,
};

/**
 * Stage 1 (`live-ci-run`): mid-flight. 4 jobs passed, `e2e-chromium` Running, `e2e-webkit` Queued.
 * Zero failures yet, so only "Open run" is offered.
 */
const MID_FLIGHT_FRAME: CiTimelineFrame = {
  stage: "midFlight",
  summaryText: CI_FAILURE_SUMMARY_ONE_FAILED_TEXT,
  prFacts: buildPrFacts("pending", 4, 0, 2, []),
  block: buildCiCardBlock({
    badge: { label: "2 running", tone: "info" },
    duration: "4m 58s",
    retries: 2,
    retriesDelta: "+1 vs main",
    retriesTone: "warning",
    progressLabel: "4 of 6 jobs passed · 2 in flight",
    progressTone: "info",
    jobs: [
      {
        id: "e2e-chromium",
        name: "e2e-chromium",
        statusLabel: "Running",
        statusTone: "info",
        meta: "1m 42s",
        reason: "Running checkout/payment-submit.spec.ts · attempt 3 of 3",
      },
      {
        id: "e2e-webkit",
        name: "e2e-webkit",
        statusLabel: "Queued",
        statusTone: "neutral",
        meta: "—",
        reason: "Waiting for 2-vCPU ubuntu-24.04 runner",
      },
    ],
    actions: [OPEN_RUN_ACTION],
  }),
};

/**
 * Stage 2 (`live-updated`, `live-paused`, `live-closed`): `e2e-chromium` fails on retry 3 while
 * `e2e-webkit` advances from Queued to Running. Failure summary is now truthful; Re-run waits
 * until the run settles.
 */
const ONE_FAILED_FRAME: CiTimelineFrame = {
  stage: "oneFailed",
  summaryText: CI_FAILURE_SUMMARY_ONE_FAILED_TEXT,
  prFacts: buildPrFacts("failing", 4, 1, 1, ["e2e-chromium"]),
  block: buildCiCardBlock({
    badge: { label: "1 failed · 1 running", tone: "danger" },
    duration: "6m 12s",
    retries: 3,
    retriesDelta: "+2 vs main",
    retriesTone: "danger",
    progressLabel: "4 of 6 jobs passed · 1 failed, 1 running",
    progressTone: "info",
    jobs: [
      {
        id: "e2e-chromium",
        name: "e2e-chromium",
        statusLabel: "Failed",
        statusTone: "danger",
        meta: "2m 18s",
        reason: "TimeoutError on [data-test=pay] · retry 3 of 3",
      },
      {
        id: "e2e-webkit",
        name: "e2e-webkit",
        statusLabel: "Running",
        statusTone: "info",
        meta: "0m 54s",
        reason: "Running checkout/payment-submit.spec.ts · attempt 1 of 3",
      },
    ],
    actions: [
      {
        id: "send-summary",
        title: "Send failure summary",
        kind: "prompt_session",
        content: CI_FAILURE_SUMMARY_ONE_FAILED_TEXT,
      },
      OPEN_RUN_ACTION,
    ],
  }),
};

/**
 * Stage 3 (`action-pending`, `action-failed`, `extension-inactive`, `extension-removed`,
 * `01 several-calls`, `04` send flow): run settled with both Playwright jobs failed.
 * All three actions ("Re-run failed jobs", "Send failure summary", "Open run") are truthful.
 */
const SETTLED_FAILED_FRAME: CiTimelineFrame = {
  stage: "settledFailed",
  summaryText: CI_FAILURE_SUMMARY_TEXT,
  prFacts: buildPrFacts("failing", 4, 2, 0, ["e2e-chromium", "e2e-webkit"]),
  block: buildCiCardBlock({
    badge: { label: "2 failed", tone: "danger" },
    duration: "6m 42s",
    durationDelta: "−18% vs main",
    durationTone: "success",
    retries: 3,
    retriesDelta: "+2 vs main",
    retriesTone: "danger",
    progressLabel: "4 of 6 jobs passed · 2 failed",
    progressTone: "neutral",
    jobs: [
      {
        id: "e2e-chromium",
        name: "e2e-chromium",
        statusLabel: "Failed",
        statusTone: "danger",
        meta: "2m 18s",
        reason: "TimeoutError on [data-test=pay] · retry 3 of 3",
      },
      {
        id: "e2e-webkit",
        name: "e2e-webkit",
        statusLabel: "Failed",
        statusTone: "danger",
        meta: "2m 49s",
        reason: "TimeoutError on [data-test=pay] · retry 2 of 2",
      },
    ],
    actions: [
      RERUN_FAILED_ACTION,
      {
        id: "send-summary",
        title: "Send failure summary",
        kind: "prompt_session",
        content: CI_FAILURE_SUMMARY_TEXT,
      },
      OPEN_RUN_ACTION,
    ],
  }),
};

/**
 * Stage 4 (`action-done`): operator clicked "Re-run failed jobs"; both Playwright jobs are now
 * queued for fresh attempts, while "Send failure summary" and "Open run" stay available.
 */
const RERUN_QUEUED_FRAME: CiTimelineFrame = {
  stage: "rerunQueued",
  summaryText: CI_FAILURE_SUMMARY_TEXT,
  prFacts: buildPrFacts("pending", 4, 0, 2, []),
  block: buildCiCardBlock({
    badge: { label: "2 queued", tone: "info" },
    duration: "6m 42s",
    retries: 3,
    retriesDelta: "+2 vs main",
    retriesTone: "danger",
    progressLabel: "4 of 6 jobs passed · 2 queued for re-run",
    progressTone: "info",
    jobs: [
      {
        id: "e2e-chromium",
        name: "e2e-chromium",
        statusLabel: "Queued",
        statusTone: "neutral",
        meta: "—",
        reason: "Re-run requested after TimeoutError on [data-test=pay]",
      },
      {
        id: "e2e-webkit",
        name: "e2e-webkit",
        statusLabel: "Queued",
        statusTone: "neutral",
        meta: "—",
        reason: "Re-run requested after TimeoutError on [data-test=pay]",
      },
    ],
    actions: [
      RERUN_FAILED_ACTION,
      {
        id: "send-summary",
        title: "Send failure summary",
        kind: "prompt_session",
        content: CI_FAILURE_SUMMARY_TEXT,
      },
      OPEN_RUN_ACTION,
    ],
  }),
};

export const CI_RUN_TIMELINE: Readonly<Record<CiTimelineStage, CiTimelineFrame>> = {
  midFlight: MID_FLIGHT_FRAME,
  oneFailed: ONE_FAILED_FRAME,
  settledFailed: SETTLED_FAILED_FRAME,
  rerunQueued: RERUN_QUEUED_FRAME,
};

export const GITHUB_CI_RUN_MIDFLIGHT_BLOCK = MID_FLIGHT_FRAME.block;
export const GITHUB_CI_RUN_ONE_FAILED_BLOCK = ONE_FAILED_FRAME.block;
export const GITHUB_CI_RUN_BLOCK = SETTLED_FAILED_FRAME.block;
export const GITHUB_CI_RUN_RERUN_QUEUED_BLOCK = RERUN_QUEUED_FRAME.block;
