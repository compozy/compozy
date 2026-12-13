import type { SpecCycleSnapshot } from "../model";
import { CI_RED_SPEC, DELIVERED_SPEC, REVIEW_OPEN_SPEC } from "./snapshots-late";
import { isoAgo } from "./time";

function deliverPhases(
  deliverStatus: "queued" | "running" | "attention" | "done",
  deliverMeta: string | undefined,
  deliverDetail: string
): SpecCycleSnapshot["phases"] {
  return [
    {
      id: "spec",
      label: "Spec",
      status: "done",
      meta: "6",
      duration: "11m",
      detail: "Product spec and technical decisions complete.",
    },
    {
      id: "slices",
      label: "Plan",
      status: "done",
      meta: "9",
      duration: "2m",
      detail: "9-part build plan approved.",
    },
    {
      id: "build",
      label: "Build",
      status: "done",
      meta: "9/9",
      duration: "54m",
      detail: "All 9 parts built and tested.",
    },
    {
      id: "integrate",
      label: "Combine",
      status: "done",
      meta: "9/9",
      duration: "16m",
      detail: "All 9 parts landed cleanly on the shared branch.",
    },
    {
      id: "review",
      label: "Review",
      status: "done",
      meta: "0",
      duration: "19m",
      detail: "2 review rounds settled and every issue verified.",
    },
    {
      id: "deliver",
      label: "Ship",
      status: deliverStatus,
      meta: deliverMeta,
      duration: deliverStatus === "queued" ? undefined : "8m",
      detail: deliverDetail,
    },
  ];
}

/** Review complete with all blockers verified; ready to open PR / start delivery. */
export const REVIEW_VERIFIED_SPEC: SpecCycleSnapshot = {
  ...REVIEW_OPEN_SPEC,
  state: "delivering",
  stateWord: "Ready to ship",
  startedAt: isoAgo(102),
  phases: deliverPhases(
    "queued",
    undefined,
    "Review cleared; ready to open the pull request and run checks."
  ),
  children: [],
  attention: [],
  conductorNotice: undefined,
  delivery: {
    checksPassed: 0,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};

/** Delivery in progress: CI checks running on PR #418 (5 passed, 2 running, 1 queued). */
export const DELIVERING_CHECKS_SPEC: SpecCycleSnapshot = {
  ...CI_RED_SPEC,
  state: "delivering",
  stateWord: "Running checks",
  startedAt: isoAgo(108),
  phases: deliverPhases("running", "5/8", "5 automated checks passed, 2 running, and 1 queued."),
  sendBacks: REVIEW_OPEN_SPEC.sendBacks,
  children: [],
  attention: [],
  conductorNotice: undefined,
  delivery: {
    prNumber: 418,
    prHead: "e91f4c2",
    checksPassed: 5,
    checksFailed: 0,
    checksPending: 3,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};

/** Delivery waiting on review bots (CodeRabbit & Greptile) after CI turned green. */
export const DELIVERING_BOTS_SPEC: SpecCycleSnapshot = {
  ...DELIVERING_CHECKS_SPEC,
  state: "delivering",
  stateWord: "Waiting on checks",
  startedAt: isoAgo(116),
  phases: deliverPhases(
    "attention",
    "Bots",
    "All 8 checks passed; waiting on automated review comments."
  ),
  delivery: {
    prNumber: 418,
    prHead: "f42a910",
    checksPassed: 8,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};

/** Delivery running QA journeys in local lab. */
export const DELIVERING_QA_SPEC: SpecCycleSnapshot = {
  ...DELIVERING_CHECKS_SPEC,
  state: "delivering",
  stateWord: "Testing journeys",
  startedAt: isoAgo(119),
  phases: deliverPhases(
    "running",
    "QA 1/3",
    "All 8 checks passed; verifying 3 end-to-end journeys."
  ),
  delivery: {
    prNumber: 418,
    prHead: "f42a910",
    checksPassed: 8,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};

/** Delivery all green: CI, QA, and bots verified; awaiting operator merge on PR #418. */
export const READY_TO_MERGE_SPEC: SpecCycleSnapshot = {
  ...DELIVERED_SPEC,
  state: "delivering",
  stateWord: "Ready to merge",
  finishedAt: undefined,
  phases: deliverPhases(
    "attention",
    "Ready",
    "All 8 checks and 3 product journeys passed. Waiting for you to merge pull request #418."
  ),
  attention: [
    {
      id: "attn-merge-pr",
      kind: "merge_ready",
      status: "open",
      title: "Pull request #418 is ready for you to merge",
      why: "The conductor never merges on its own. Review the pull request and merge when ready, or ask for changes in the chat.",
      sourceLabel: "Merge authorization",
      since: isoAgo(2),
      linkLabel: "Open pull request",
      linkTarget: "pr",
    },
  ],
  conductorNotice: undefined,
  delivery: {
    prNumber: 418,
    prHead: "f42a910",
    checksPassed: 8,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};

/** Local branch verified without a remote forge; awaiting operator local merge. */
export const LOCAL_VERIFIED_SPEC: SpecCycleSnapshot = {
  ...DELIVERED_SPEC,
  state: "delivering",
  stateWord: "Ready to merge",
  finishedAt: undefined,
  integrationHead: "e91f4c2",
  finalSummary:
    "All 9 parts landed cleanly, passed two rounds of review, 4 local checks, and 3 journeys. Ready for you to merge locally.",
  phases: deliverPhases(
    "attention",
    "Local",
    "Local checks and product journeys passed. Ready for you to merge the local branch."
  ),
  attention: [
    {
      id: "attn-merge-local",
      kind: "merge_ready",
      status: "open",
      title: "Local branch is ready for you to merge",
      why: "No remote repository is configured here. Merge the branch locally when ready, or ask for changes in the chat.",
      sourceLabel: "Merge authorization",
      since: isoAgo(2),
    },
  ],
  conductorNotice: undefined,
  delivery: {
    checksPassed: 4,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 2,
    merged: false,
  },
};
