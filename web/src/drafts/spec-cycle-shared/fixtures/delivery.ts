import type { CheckTrackItem, RunTransitStatus } from "@compozy/ui";

import { isoAgo } from "./time";

export interface QaJourneyEntry {
  id: string;
  title: string;
  status: "passed" | "running" | "pending";
  note: string;
}

export interface ReviewBotEntry {
  id: string;
  name: string;
  status: "approved" | "pending" | "changes";
  summary: string;
}

export interface DeliveryDataset {
  prNumber?: number;
  prTitle?: string;
  fromCode: string;
  fromLabel: string;
  toCode: string;
  toLabel: string;
  transitProgress: number;
  transitStatus: RunTransitStatus;
  transitBadge: string;
  totalDurationMs?: number;
  checks: readonly CheckTrackItem[];
  qaJourneys: readonly QaJourneyEntry[];
  bots: readonly ReviewBotEntry[];
  mergeReady: boolean;
  merged?: boolean;
  noForgeNote?: string;
  /** Part currently fixing a failed check, plus when the conductor sent it back. */
  repairPart?: string;
  repairSince?: string;
}

const SEC = 1_000;

const BASE_GREEN_CHECKS: readonly CheckTrackItem[] = [
  {
    id: "chk-go-test",
    label: "Backend tests",
    status: "passed",
    startMs: 0,
    durationMs: 102 * SEC,
    duration: "1m 42s",
  },
  {
    id: "chk-go-vet",
    label: "Go checks",
    status: "passed",
    startMs: 0,
    durationMs: 38 * SEC,
    duration: "38s",
  },
  {
    id: "chk-codegen",
    label: "Codegen check",
    status: "passed",
    startMs: 0,
    durationMs: 24 * SEC,
    duration: "24s",
  },
  {
    id: "chk-web-test",
    label: "Web unit tests",
    status: "passed",
    startMs: 24 * SEC,
    durationMs: 51 * SEC,
    duration: "51s",
  },
  {
    id: "chk-web-type",
    label: "Web type check",
    status: "passed",
    startMs: 24 * SEC,
    durationMs: 44 * SEC,
    duration: "44s",
  },
  {
    id: "chk-web-lint",
    label: "Web style checks",
    status: "passed",
    startMs: 24 * SEC,
    durationMs: 19 * SEC,
    duration: "19s",
  },
  {
    id: "chk-ui-build",
    label: "UI package build",
    status: "passed",
    startMs: 38 * SEC,
    durationMs: 33 * SEC,
    duration: "33s",
  },
  {
    id: "chk-e2e",
    label: "End-to-end export",
    status: "passed",
    startMs: 75 * SEC,
    durationMs: 105 * SEC,
    duration: "1m 45s",
  },
];

const BASE_QA: readonly QaJourneyEntry[] = [
  {
    id: "qa-csv",
    title: "Export 5,000 invoices to CSV and verify column totals",
    status: "passed",
    note: "Verified in local run; column totals match the ledger.",
  },
  {
    id: "qa-parquet",
    title: "Stream 60,000-row Parquet export in background and regenerate expired link",
    status: "passed",
    note: "Background handoff finished in 18s; expired link offered regeneration.",
  },
  {
    id: "qa-perms",
    title: "Deny export for non-billing workspace role and verify audit event",
    status: "passed",
    note: "Blocked non-billing role and recorded the audit entry.",
  },
];

const BASE_BOTS_APPROVED: readonly ReviewBotEntry[] = [
  { id: "bot-cr", name: "CodeRabbit", status: "approved", summary: "All 3 comments answered" },
  { id: "bot-gr", name: "Greptile", status: "approved", summary: "Approved · score 5/5" },
];

export const DELIVERY_CHECKS_RUNNING: DeliveryDataset = {
  prNumber: 418,
  prTitle: "feat: billing invoice and tax ledger export (CSV & Parquet)",
  fromCode: "Combined work",
  fromLabel: "9 parts landed",
  toCode: "Pull request #418",
  toLabel: "Target: main",
  transitProgress: 0.68,
  transitStatus: "running",
  transitBadge: "Checks running",
  totalDurationMs: 180 * SEC,
  checks: [
    BASE_GREEN_CHECKS[0]!,
    BASE_GREEN_CHECKS[1]!,
    BASE_GREEN_CHECKS[2]!,
    BASE_GREEN_CHECKS[3]!,
    BASE_GREEN_CHECKS[4]!,
    {
      ...BASE_GREEN_CHECKS[5]!,
      status: "running",
      startMs: 76 * SEC,
      durationMs: 26 * SEC,
      duration: "26s",
    },
    {
      ...BASE_GREEN_CHECKS[6]!,
      status: "running",
      startMs: 68 * SEC,
      durationMs: 34 * SEC,
      duration: "34s",
    },
    {
      ...BASE_GREEN_CHECKS[7]!,
      status: "pending",
      startMs: 102 * SEC,
      durationMs: 66 * SEC,
      duration: "queued",
    },
  ],
  qaJourneys: BASE_QA,
  bots: [
    { id: "bot-cr", name: "CodeRabbit", status: "approved", summary: "No open comments" },
    { id: "bot-gr", name: "Greptile", status: "pending", summary: "Checking latest changes" },
  ],
  mergeReady: false,
};

export const DELIVERY_CI_RED: DeliveryDataset = {
  ...DELIVERY_CHECKS_RUNNING,
  transitProgress: 0.88,
  transitStatus: "failed",
  transitBadge: "A check failed",
  totalDurationMs: 180 * SEC,
  repairPart: "Export history",
  repairSince: isoAgo(3),
  checks: BASE_GREEN_CHECKS.map(chk =>
    chk.id === "chk-web-type"
      ? {
          ...chk,
          status: "failed",
          startMs: 24 * SEC,
          durationMs: 41 * SEC,
          duration: "41s",
          detail:
            "The export history view still uses an old link status name that was renamed during an earlier fix.",
          repairNote: "The conductor sent this back to Export history for a fix · 3m ago",
          excerpt:
            "web/src/systems/billing/components/export-history.tsx:118:22 - error TS2339: Property 'expired' does not exist on type 'ExportJobStatus'.",
        }
      : chk
  ),
  bots: BASE_BOTS_APPROVED,
  mergeReady: false,
};

export const DELIVERY_BOTS_PENDING: DeliveryDataset = {
  ...DELIVERY_CHECKS_RUNNING,
  transitProgress: 0.9,
  transitStatus: "waiting",
  transitBadge: "Reviewing PR",
  totalDurationMs: 180 * SEC,
  checks: BASE_GREEN_CHECKS,
  bots: [
    {
      id: "bot-cr",
      name: "CodeRabbit",
      status: "changes",
      summary: "1 open comment on download routes",
    },
    { id: "bot-gr", name: "Greptile", status: "pending", summary: "Re-checking latest changes" },
  ],
  mergeReady: false,
};

export const DELIVERY_QA_IN_PROGRESS: DeliveryDataset = {
  ...DELIVERY_CHECKS_RUNNING,
  transitProgress: 0.78,
  transitStatus: "running",
  transitBadge: "Testing journeys",
  totalDurationMs: 180 * SEC,
  checks: BASE_GREEN_CHECKS,
  qaJourneys: BASE_QA.map((j, idx) =>
    idx === 0
      ? j
      : idx === 1
        ? { ...j, status: "running", note: "Streaming 60,000 rows against temp object store…" }
        : { ...j, status: "pending", note: "Queued next in QA lab." }
  ),
  bots: BASE_BOTS_APPROVED,
  mergeReady: false,
};

export const DELIVERY_READY_TO_MERGE: DeliveryDataset = {
  prNumber: 418,
  prTitle: "feat: billing invoice and tax ledger export (CSV & Parquet)",
  fromCode: "Combined work",
  fromLabel: "All checks green",
  toCode: "Pull request #418",
  toLabel: "Ready for main",
  transitProgress: 1,
  transitStatus: "done",
  transitBadge: "Ready to merge",
  totalDurationMs: 180 * SEC,
  checks: BASE_GREEN_CHECKS,
  qaJourneys: BASE_QA,
  bots: BASE_BOTS_APPROVED,
  mergeReady: true,
};

export const DELIVERY_MERGED: DeliveryDataset = {
  ...DELIVERY_READY_TO_MERGE,
  toCode: "Main branch",
  toLabel: "Merged via #418",
  transitBadge: "Merged",
  merged: true,
};

export const DELIVERY_NO_FORGE: DeliveryDataset = {
  fromCode: "Combined work",
  fromLabel: "9 parts landed",
  toCode: "Local branch",
  toLabel: "No remote configured",
  transitProgress: 1,
  transitStatus: "done",
  transitBadge: "Verified locally",
  totalDurationMs: 120 * SEC,
  checks: BASE_GREEN_CHECKS.slice(0, 4),
  qaJourneys: BASE_QA,
  bots: [],
  mergeReady: true,
  noForgeNote:
    "No remote Git repository is configured here. All local checks and product journeys passed on the combined branch.",
};
