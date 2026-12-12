import type { FindingRecord, FindingsActor, StageTrackLoop, StageTrackStage } from "@compozy/ui";

export const REVIEW_LOOP_STAGES_ACTIVE: readonly StageTrackStage[] = [
  {
    id: "round-1",
    label: "Round 1",
    status: "done",
    duration: "8m",
    detail: "Both reviewers checked the combined work and caught one decimal rounding issue.",
  },
  {
    id: "repair",
    label: "Fix",
    status: "done",
    duration: "6m",
    detail: "Fixed sub-cent tax credit rounding and landed the update.",
  },
  {
    id: "review",
    label: "Review · round 2",
    status: "running",
    duration: "14m",
    detail: "Both reviewers are checking the updated work in the second round.",
  },
  {
    id: "verify",
    label: "Verified",
    status: "queued",
    detail: "Clears once the two remaining must-fix issues are resolved.",
  },
];

export const REVIEW_LOOP_ARCS: readonly StageTrackLoop[] = [
  {
    id: "rev-loop-1",
    from: "review",
    to: "repair",
    count: 1,
    label: "Round 1 fix",
    reasons: [
      "Sub-cent tax credits lost decimal precision during round 1; fixed and returned for round 2 review.",
    ],
  },
];

export const REVIEW_LOOP_STAGES_VERIFIED: readonly StageTrackStage[] = [
  {
    id: "round-1",
    label: "Round 1",
    status: "done",
    duration: "8m",
    detail: "First review pass completed by Security and Correctness reviewers.",
  },
  {
    id: "repair",
    label: "Fix",
    status: "done",
    duration: "11m",
    detail: "Expired download handling and decimal precision fixes landed cleanly.",
  },
  {
    id: "review",
    label: "Review · round 2",
    status: "done",
    duration: "11m",
    detail: "Second review pass verified all fixes cleanly.",
  },
  {
    id: "verify",
    label: "Verified",
    status: "done",
    duration: "3m",
    detail: "Every must-fix issue is verified. Ready to open the pull request and run checks.",
  },
];

export const REVIEW_ACTORS_ACTIVE: readonly Omit<FindingsActor, "avatar">[] = [
  {
    id: "rev-sec",
    name: "Security reviewer",
    role: "Claude Opus 4.5",
    step: "Checking signed download link permissions and expiry",
    done: 9,
    total: 12,
    status: "running",
  },
  {
    id: "rev-cor",
    name: "Correctness reviewer",
    role: "GPT-5.3 Codex",
    step: "Checking export retries and audit history accuracy",
    done: 11,
    total: 12,
    status: "running",
  },
];

export const REVIEW_ACTORS_DONE: readonly Omit<FindingsActor, "avatar">[] = [
  {
    id: "rev-sec",
    name: "Security reviewer",
    role: "Claude Opus 4.5",
    done: 12,
    total: 12,
    status: "done",
  },
  {
    id: "rev-cor",
    name: "Correctness reviewer",
    role: "GPT-5.3 Codex",
    done: 12,
    total: 12,
    status: "done",
  },
];

export const REVIEW_FINDINGS_OPEN: readonly FindingRecord[] = [
  {
    id: "f-004-sec",
    actorId: "rev-sec",
    severity: "blocker",
    disposition: "open",
    title: "Expired download links return an empty file instead of an error",
    summary:
      "After a 15-minute export link expires, clicking download silently saves an empty file instead of telling the user the link expired.",
    repairStatus: "The conductor sent this back to Download endpoints for a fix · 5m ago",
    location: "internal/billing/export_routes.go:118",
    overlapKey: "internal/billing/export_routes.go:118",
    reference: "US-004 · ADR-001",
    timeLabel: "5m ago",
    evidence:
      "GET /billing/exports/exp_91a/download after 15m TTL returned HTTP 200 with 0 bytes because handler ignored ErrTokenExpired.",
  },
  {
    id: "f-004-cor",
    actorId: "rev-cor",
    severity: "blocker",
    disposition: "open",
    title: "Expired download attempts are not recorded in the audit log",
    summary:
      "When someone opens an expired export link, the server ignores the expiry error and skips recording the failed attempt.",
    repairStatus: "The conductor sent this back to Download endpoints for a fix · 4m ago",
    location: "internal/billing/export_routes.go:118",
    overlapKey: "internal/billing/export_routes.go:118",
    reference: "US-004 · _tests.md",
    timeLabel: "4m ago",
    evidence:
      "Line 118 checks err != nil only for io.EOF; expired tokens skip audit.Emit(DownloadExpired) and fall through.",
  },
  {
    id: "f-003",
    actorId: "rev-cor",
    severity: "blocker",
    disposition: "sent_back",
    title: "Retrying a slow export can create a duplicate history entry",
    summary:
      "If storage takes too long to confirm an export and the background job retries, the same export can appear twice in the history log.",
    repairStatus: "The conductor sent this back to Background export queue for a fix · 11m ago",
    location: "internal/billing/export_runner.go:241",
    overlapKey: "internal/billing/export_runner.go:241",
    reference: "US-005",
    timeLabel: "11m ago",
    evidence:
      "Audit insert ran outside the idempotency-key transaction; transient 504 triggered a second audit row.",
  },
  {
    id: "f-002",
    actorId: "rev-cor",
    severity: "blocker",
    disposition: "verified",
    title: "Sub-cent tax credits lost decimal precision in Parquet exports",
    summary:
      "Fractional tax credits were rounded to two decimal places during round 1. Fixed and verified with four-decimal precision.",
    location: "internal/billing/parquet_writer.go:204",
    overlapKey: "internal/billing/parquet_writer.go:204",
    reference: "US-003 · OpenAPI",
    timeLabel: "21m ago",
    evidence: "Fixed in round 2 (e91f4c2): schema now uses DECIMAL(18, 4) with regression test.",
  },
  {
    id: "f-005",
    actorId: "rev-sec",
    severity: "nit",
    disposition: "open",
    title: "Include the workspace name when a download is denied",
    summary:
      "Adding the workspace identifier alongside the export ID makes support lookups faster when someone accesses another workspace's export.",
    location: "internal/billing/export_perms.go:64",
    reference: "US-006",
    timeLabel: "6m ago",
    evidence: "Improves support triage when operators debug cross-workspace export attempts.",
  },
  {
    id: "f-006",
    actorId: "rev-cor",
    severity: "deferred",
    disposition: "open",
    title: "Offer compressed downloads for very large CSV exports",
    summary:
      "Deferred to a follow-up plan since this version covers uncompressed CSV and Parquet files.",
    location: "internal/billing/csv_writer.go:88",
    reference: "Out of scope for v1",
    timeLabel: "8m ago",
    evidence: "Deferred to follow-up spec; current spec requires uncompressed CSV and Parquet.",
  },
];

export const REVIEW_FINDINGS_ALL_VERIFIED: readonly FindingRecord[] = REVIEW_FINDINGS_OPEN.map(
  item => ({
    ...item,
    disposition: item.severity === "deferred" ? "open" : "verified",
  })
);

const EXTRA_VOLUME_TITLES = [
  "Quote commas in customer company names inside CSV rows",
  "Keep saved date range presets intact across time zones",
  "Show a clear message when an export has zero matching invoices",
  "Preserve negative sign formatting on multi-currency credit notes",
  "Prevent duplicate download clicks while a link is regenerating",
  "Keep export history sorted newest-first after retrying a job",
  "Trim trailing whitespace from custom preset names",
  "Warn before deleting a shared workspace export preset",
  "Keep column picker order matched to the exported CSV header",
  "Show file size estimate before starting a large Parquet export",
  "Clear stale error banners after a retry succeeds",
  "Match mobile drawer spacing to the desktop export sheet",
] as const;

export const REVIEW_FINDINGS_VOLUME: readonly FindingRecord[] = [
  ...REVIEW_FINDINGS_OPEN,
  ...EXTRA_VOLUME_TITLES.map((title, idx): FindingRecord => ({
    id: `f-vol-${idx + 7}`,
    actorId: idx % 2 === 0 ? "rev-sec" : "rev-cor",
    severity: idx < 3 ? "blocker" : idx < 9 ? "nit" : "deferred",
    disposition: idx % 3 === 0 ? "open" : idx % 3 === 1 ? "fixed" : "verified",
    title,
    summary: "Spotted during the full review sweep across the 24-part enterprise export.",
    location: `internal/billing/export_part_${idx + 1}.go:${40 + idx * 12}`,
    reference: `US-00${(idx % 6) + 1}`,
    timeLabel: `${12 + idx}m ago`,
    evidence: "Observed during volume review sweep across 24 slices.",
  })),
];
