import type { SpecChildSession, SpecCycleSnapshot, SpecPhase } from "../model";
import { BILLING_SPEC_FILES, proposedBillingSlices, RUNNING_SLICES } from "./slices";
import { isoAgo } from "./time";

export const RUNNING_CHILDREN: readonly SpecChildSession[] = [
  {
    id: "sess-sc-s5",
    name: "impl-s5-queue",
    role: "implementer",
    sliceId: "S5",
    provider: "claude",
    model: "Claude Opus 4.5",
    effort: "high",
    state: "running",
    statusLine: "Writing bounded queue retry backoff tests",
    worktree: "s5-queue",
    startedAt: isoAgo(12),
    updatedAt: isoAgo(1),
    tokens: 248_000,
    costUsd: 3.1,
    usageReported: true,
  },
  {
    id: "sess-sc-s6",
    name: "impl-s6-dialog",
    role: "implementer",
    sliceId: "S6",
    provider: "claude",
    model: "Claude Sonnet 4.5",
    effort: "medium",
    state: "running",
    statusLine: "Wiring CSV and Parquet preset validation",
    worktree: "s6-dialog",
    startedAt: isoAgo(8),
    updatedAt: isoAgo(1),
    tokens: 142_000,
    costUsd: 1.5,
    usageReported: true,
  },
  {
    id: "sess-sc-s8",
    name: "impl-s8-perms",
    role: "implementer",
    sliceId: "S8",
    provider: "codex",
    model: "GPT-5.3 Codex",
    effort: "medium",
    state: "running",
    statusLine: "Adding workspace export role toggle",
    worktree: "s8-perms",
    startedAt: isoAgo(6),
    updatedAt: isoAgo(1),
    tokens: 96_000,
    costUsd: 0.9,
    usageReported: true,
  },
  {
    id: "sess-sc-s4",
    name: "impl-s4-api",
    role: "implementer",
    sliceId: "S4",
    provider: "claude",
    model: "Claude Opus 4.5",
    effort: "high",
    state: "done",
    statusLine: "Integrated on feat/billing-export (e12f94b)",
    worktree: "s4-api",
    startedAt: isoAgo(21),
    updatedAt: isoAgo(8),
    tokens: 214_000,
    costUsd: 2.6,
    usageReported: true,
  },
  {
    id: "sess-sc-s2",
    name: "impl-s2-writer",
    role: "implementer",
    sliceId: "S2",
    provider: "claude",
    model: "Claude Opus 4.5",
    effort: "high",
    state: "done",
    statusLine: "Integrated on feat/billing-export (a7c3e10)",
    worktree: "s2-writer",
    startedAt: isoAgo(36),
    updatedAt: isoAgo(22),
    tokens: 240_000,
    costUsd: 3.3,
    usageReported: true,
  },
];

export function buildRunningPhases(): SpecPhase[] {
  return [
    {
      id: "spec",
      label: "Spec",
      status: "done",
      meta: "6",
      duration: "11m",
      detail: "Finished writing the product spec, interface design, and test notes.",
    },
    {
      id: "slices",
      label: "Plan",
      status: "done",
      meta: "9",
      duration: "2m",
      detail: "Approved the 9-part build plan: 5 backend, 3 interface, and 1 guide.",
    },
    {
      id: "build",
      label: "Build",
      status: "running",
      meta: "3 live",
      duration: "35m",
      progress: 0.56,
      detail: "3 parts are being built in parallel while 2 wait for earlier work.",
    },
    {
      id: "integrate",
      label: "Combine",
      status: "running",
      meta: "4/9",
      duration: "14m",
      progress: 0.44,
      detail: "4 finished parts have landed cleanly onto the shared branch.",
    },
    {
      id: "review",
      label: "Review",
      status: "queued",
      detail: "Two independent reviewers check the combined work once all 9 parts land.",
    },
    {
      id: "deliver",
      label: "Ship",
      status: "queued",
      detail: "Runs automated checks, tests key journeys, and prepares the pull request.",
    },
  ];
}

/** 1. Normal populated run (default first state). */
export const RUNNING_SPEC: SpecCycleSnapshot = {
  id: "run-billing-export",
  slug: "billing-export",
  title: "Billing export",
  objective:
    "Export invoices, credit notes, and tax ledgers to CSV and Parquet with streaming and audit trails.",
  state: "running",
  stateWord: "Building",
  startedAt: isoAgo(48),
  conductorSessionId: "sess-sc-conductor",
  integrationWorktree: "spec-billing-export",
  integrationBranch: "feat/billing-export",
  integrationHead: "e12f94b",
  phases: buildRunningPhases(),
  sendBacks: [
    {
      id: "sb-integrate-build",
      from: "integrate",
      to: "build",
      count: 2,
      label: "Sent back for a fix",
      reasons: [
        "CSV and Parquet writer: added a flush check for large export chunks.",
        "Download endpoints: added the private cache header on signed links.",
      ],
    },
  ],
  slices: RUNNING_SLICES,
  children: RUNNING_CHILDREN,
  attention: [],
  usage: {
    complete: true,
    missingSources: [],
    limitTokens: 1_500_000,
    implementersTokens: 940_000,
    implementersCostUsd: 11.4,
    reviewersTokens: 0,
    reviewersCostUsd: 0,
    conductorTokens: 200_000,
    conductorCostUsd: 2.4,
  },
  files: BILLING_SPEC_FILES,
  delivery: {
    checksPassed: 0,
    checksFailed: 0,
    checksPending: 0,
    openBlockers: 0,
    reviewRound: 0,
  },
};

/** 2. Authoring spec (no slices yet). */
export const AUTHORING_SPEC: SpecCycleSnapshot = {
  ...RUNNING_SPEC,
  state: "authoring",
  stateWord: "Planning",
  startedAt: isoAgo(9),
  integrationHead: undefined,
  phases: [
    {
      id: "spec",
      label: "Spec",
      status: "running",
      meta: "3/6",
      duration: "9m",
      progress: 0.6,
      detail: "Drafting the product spec, interface layout, and storage notes.",
    },
    {
      id: "slices",
      label: "Plan",
      status: "queued",
      detail: "The work breakdown will be proposed once the spec settles.",
    },
    {
      id: "build",
      label: "Build",
      status: "queued",
      detail: "Starts after you approve the build plan.",
    },
    {
      id: "integrate",
      label: "Combine",
      status: "queued",
      detail: "Finished parts combine here as each one completes.",
    },
    {
      id: "review",
      label: "Review",
      status: "queued",
      detail: "Starts after all parts land cleanly.",
    },
    {
      id: "deliver",
      label: "Ship",
      status: "queued",
      detail: "Runs final checks and prepares the pull request.",
    },
  ],
  sendBacks: [],
  slices: [],
  children: [],
  attention: [],
  usage: {
    complete: true,
    missingSources: [],
    limitTokens: 1_500_000,
    implementersTokens: 0,
    implementersCostUsd: 0,
    reviewersTokens: 0,
    reviewersCostUsd: 0,
    conductorTokens: 94_000,
    conductorCostUsd: 1.12,
  },
  files: BILLING_SPEC_FILES.slice(0, 3).map((file, idx) => ({
    ...file,
    status: idx === 0 ? "ready" : "draft",
  })),
};

/** 3. Slice plan waiting for operator acceptance. */
export const PLAN_WAITING_SPEC: SpecCycleSnapshot = {
  ...RUNNING_SPEC,
  state: "plan_waiting",
  stateWord: "Waiting for plan",
  startedAt: isoAgo(14),
  integrationHead: undefined,
  phases: [
    {
      id: "spec",
      label: "Spec",
      status: "done",
      meta: "6",
      duration: "11m",
      detail: "Product spec, interface notes, and technical decisions are complete.",
    },
    {
      id: "slices",
      label: "Plan",
      status: "attention",
      meta: "9",
      duration: "3m",
      detail: "9-part build plan proposed and waiting for your approval.",
    },
    {
      id: "build",
      label: "Build",
      status: "queued",
      detail: "Building starts as soon as you approve the plan.",
    },
    {
      id: "integrate",
      label: "Combine",
      status: "queued",
      detail: "Finished parts combine onto one shared branch.",
    },
    { id: "review", label: "Review", status: "queued", detail: "Starts after all 9 parts land." },
    {
      id: "deliver",
      label: "Ship",
      status: "queued",
      detail: "Final checks and pull request follow review.",
    },
  ],
  sendBacks: [],
  slices: proposedBillingSlices(),
  children: [],
  attention: [
    {
      id: "attn-plan-accept",
      kind: "plan_acceptance",
      status: "open",
      title: "9 parts across backend, interface, and guide",
      why: "No build plan existed yet, so the conductor proposed this breakdown. Independent parts run in parallel after the first step lands.",
      sourceLabel: "Build plan",
      agentSeed: "spec-conductor",
      since: isoAgo(3),
    },
  ],
  usage: {
    complete: true,
    missingSources: [],
    limitTokens: 1_500_000,
    implementersTokens: 0,
    implementersCostUsd: 0,
    reviewersTokens: 0,
    reviewersCostUsd: 0,
    conductorTokens: 148_000,
    conductorCostUsd: 1.78,
  },
  files: BILLING_SPEC_FILES.map(f => (f.name === "_slices.md" ? { ...f, status: "proposed" } : f)),
};

/** 4. Send-back in progress (repair round 2 on S5). */
export const SEND_BACK_SPEC: SpecCycleSnapshot = {
  ...RUNNING_SPEC,
  stateWord: "Fixing",
  sendBacks: [
    {
      id: "sb-integrate-build",
      from: "integrate",
      to: "build",
      count: 3,
      label: "Sent back for a fix",
      reasons: [
        "CSV and Parquet writer: added a flush check for large export chunks.",
        "Download endpoints: added the private cache header on signed links.",
        "Background export queue: prevented duplicate history rows when a job retries.",
      ],
    },
  ],
  slices: RUNNING_SLICES.map(slice =>
    slice.id === "S5"
      ? {
          ...slice,
          sendBacks: 1,
          durationMs: 18 * 60_000,
          statusLine: "Repair round 2: deduplicating audit rows on queue retry",
        }
      : slice
  ),
  children: RUNNING_CHILDREN.map(child =>
    child.id === "sess-sc-s5"
      ? {
          ...child,
          statusLine: "Repair round 2: guarding idempotency key on retry",
        }
      : child
  ),
  attention: [],
};

/** 5. Real child blocker only the operator can resolve. */
export const BLOCKED_SPEC: SpecCycleSnapshot = {
  ...RUNNING_SPEC,
  state: "blocked",
  stateWord: "Waiting on you",
  phases: buildRunningPhases().map(p =>
    p.id === "build"
      ? {
          ...p,
          status: "attention",
          meta: "1",
          detail: "The background export queue stopped on missing tax region data.",
        }
      : p
  ),
  slices: RUNNING_SLICES.map(slice =>
    slice.id === "S5"
      ? {
          ...slice,
          state: "blocked",
          statusLine: "Blocked: tax_jurisdiction column absent from invoice ledger view",
        }
      : slice
  ),
  children: RUNNING_CHILDREN.map(child =>
    child.id === "sess-sc-s5"
      ? {
          ...child,
          state: "needs_you",
          statusLine: "Stopped with blocker: missing tax_jurisdiction source",
        }
      : child
  ),
  attention: [
    {
      id: "attn-blocked-s5",
      kind: "blocked_child",
      status: "open",
      title: "Missing tax region source in Background export queue",
      why: "The spec requires EU VAT grouping in exports, but the invoice ledger view only includes country codes. Choose which tax source to use or drop VAT grouping.",
      sourceLabel: "External blocker",
      agentSeed: "impl-s5-queue",
      since: isoAgo(11),
      sliceId: "S5",
      unblocks: ["S7", "S9"],
      excerpt: "internal/billing/ledger_view.sql:42: column tax_jurisdiction does not exist",
      linkLabel: "Open session",
      linkTarget: "session",
    },
  ],
};

/** 6. Integration overlap handled autonomously by the conductor during squash. */
export const CONFLICT_SPEC: SpecCycleSnapshot = {
  ...RUNNING_SPEC,
  state: "running",
  stateWord: "Combining",
  phases: buildRunningPhases().map(p =>
    p.id === "integrate"
      ? {
          ...p,
          status: "running",
          meta: "4/9",
          detail: "The conductor is combining two parts that edited the same export routes file.",
        }
      : p
  ),
  slices: RUNNING_SLICES.map(slice =>
    slice.id === "S5"
      ? {
          ...slice,
          state: "conflict",
          statusLine: "Conductor combining overlap with HTTP export endpoints in export_routes.go",
        }
      : slice
  ),
  attention: [],
  conductorNotice: {
    kind: "conflict",
    category: "File overlap",
    title: "Status polling routes edited by two parts",
    summary:
      "HTTP export endpoints and Background export queue both changed the polling routes. The conductor is merging both behaviors and running the export tests.",
    partLabel: "Background export queue",
    sliceId: "S5",
    since: isoAgo(4),
    excerpt: "internal/billing/export_routes.go (lines 88 to 114)",
    linkLabel: "View integration",
    linkDraft: "integration",
  },
};
