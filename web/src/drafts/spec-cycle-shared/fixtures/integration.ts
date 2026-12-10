import type { BranchGraphCommit, ConflictMatrixColumn, ConflictMatrixFile } from "@compozy/ui";

import { buildVolume24Slices } from "./slices";

export const INTEGRATING_COMMITS: readonly BranchGraphCommit[] = [
  {
    id: "c-s5",
    baseCommitId: "c-s2",
    tag: "S5",
    title: "Async export queue runner and retry policy",
    sourceBranch: "s5-queue",
    sourceSha: "5f91c3a",
    authorName: "Implementer · Queue",
    status: "integrating",
    timeLabel: "now",
    files: 4,
    added: 218,
    removed: 14,
    detail: "Running focused backend export suite before squashing onto feat/billing-export.",
  },
  {
    id: "c-s4",
    baseCommitId: "c-s2",
    sha: "e12f94b",
    sourceSha: "77a4d2c",
    tag: "S4",
    trailer: "Spec-Slice: billing-export/S4",
    sourceBranch: "s4-api",
    title: "HTTP export endpoints and signed download URLs",
    authorName: "Implementer · Endpoints",
    status: "landed",
    timeLabel: "8m ago",
    files: 5,
    added: 312,
    removed: 19,
    detail:
      "Squashed cleanly after 1 send back adding Cache-Control: private, no-store on signed downloads.",
  },
  {
    id: "c-s2",
    baseCommitId: "c-s1",
    sha: "a7c3e10",
    sourceSha: "8e22f70",
    tag: "S2",
    trailer: "Spec-Slice: billing-export/S2",
    sourceBranch: "s2-writer",
    title: "Streaming CSV and Parquet writer",
    authorName: "Implementer · Writer",
    status: "landed",
    timeLabel: "22m ago",
    files: 6,
    added: 486,
    removed: 24,
    detail: "Bounded 16 MiB row-group streaming writer with flush regression tests.",
  },
  {
    id: "c-s3",
    baseCommitId: "c-s1",
    sha: "c4d9081",
    sourceSha: "3b11a09",
    tag: "S3",
    trailer: "Spec-Slice: billing-export/S3",
    sourceBranch: "s3-audit",
    title: "Audit ledger event emitter and retention",
    authorName: "Implementer · Audit",
    status: "landed",
    timeLabel: "25m ago",
    files: 3,
    added: 164,
    removed: 6,
    detail: "Emits immutable export download events with workspace retention policy.",
  },
  {
    id: "c-s1",
    sha: "91ab3f2",
    sourceSha: "44d01bc",
    tag: "S1",
    trailer: "Spec-Slice: billing-export/S1",
    sourceBranch: "s1-schema",
    title: "Export job schema and SQLite migration",
    authorName: "Implementer · Schema",
    status: "landed",
    timeLabel: "37m ago",
    files: 4,
    added: 142,
    removed: 0,
    detail: "Added export_jobs table, status index, and lossless migration SQL.",
  },
];

export const ALL_LANDED_COMMITS: readonly BranchGraphCommit[] = [
  {
    id: "c-s9",
    baseCommitId: "c-s7",
    sha: "e91f4c2",
    sourceSha: "7e20b15",
    tag: "S9",
    trailer: "Spec-Slice: billing-export/S9",
    sourceBranch: "s9-docs",
    title: "CLI reference, OpenAPI spec, and operator guide",
    authorName: "Implementer · Docs",
    status: "landed",
    timeLabel: "4m ago",
    files: 5,
    added: 290,
    removed: 18,
    detail: "Generated OpenAPI schema, CLI help examples, and runbook.",
  },
  {
    id: "c-s8",
    baseCommitId: "c-s4",
    sha: "19a7c60",
    sourceSha: "9d44b11",
    tag: "S8",
    trailer: "Spec-Slice: billing-export/S8",
    sourceBranch: "s8-perms",
    title: "Billing settings export permissions panel",
    authorName: "Implementer · Perms",
    status: "landed",
    timeLabel: "7m ago",
    files: 4,
    added: 194,
    removed: 11,
    detail: "Workspace role toggle and audit guard.",
  },
  {
    id: "c-s7",
    baseCommitId: "c-s6",
    sha: "f09b412",
    sourceSha: "6c10e77",
    tag: "S7",
    trailer: "Spec-Slice: billing-export/S7",
    sourceBranch: "s7-history",
    title: "Export history drawer and live download state",
    authorName: "Implementer · History",
    status: "landed",
    timeLabel: "11m ago",
    files: 6,
    added: 342,
    removed: 27,
    detail: "Background export status stream and download regeneration button.",
  },
  {
    id: "c-s6",
    baseCommitId: "c-s4",
    sha: "d31c80a",
    sourceSha: "2a80e44",
    tag: "S6",
    trailer: "Spec-Slice: billing-export/S6",
    sourceBranch: "s6-dialog",
    title: "Export dialog with format and range controls",
    authorName: "Implementer · Dialog",
    status: "landed",
    timeLabel: "14m ago",
    files: 5,
    added: 268,
    removed: 15,
    detail: "CSV and Parquet format selector with saved date-range presets.",
  },
  {
    id: "c-s5-landed",
    baseCommitId: "c-s2",
    sha: "b82d14e",
    sourceSha: "5f91c3a",
    tag: "S5",
    trailer: "Spec-Slice: billing-export/S5",
    sourceBranch: "s5-queue",
    title: "Async export queue runner and retry policy",
    authorName: "Implementer · Queue",
    status: "landed",
    timeLabel: "17m ago",
    files: 4,
    added: 224,
    removed: 18,
    detail: "Squashed after resolving export_routes.go conflict with S4.",
    conflictSummary:
      "Resolved overlap in internal/billing/export_routes.go (kept S5 async status contract).",
  },
  ...INTEGRATING_COMMITS.slice(1),
];

export const CONFLICT_COMMITS: readonly BranchGraphCommit[] = [
  {
    ...INTEGRATING_COMMITS[0]!,
    conflictsWithId: "c-s4",
    status: "conflict",
    conflictSummary:
      "CONFLICT (content): Merge conflict in internal/billing/export_routes.go (lines 88 to 114).",
    detail:
      "HTTP export endpoints and Background export queue both edited the status polling routes.",
  },
  ...INTEGRATING_COMMITS.slice(1),
];

export const FAILED_SQUASH_COMMITS: readonly BranchGraphCommit[] = [
  {
    ...INTEGRATING_COMMITS[0]!,
    status: "failed",
    conflictSummary:
      "FAIL internal/billing/export_runner_test.go:184: context deadline exceeded waiting on lock",
    detail: "Tests failed before landing; the shared branch stayed at the previous clean commit.",
  },
  ...INTEGRATING_COMMITS.slice(1),
];

export const CONFLICT_COLUMNS: readonly ConflictMatrixColumn[] = [
  { id: "S4", label: "Endpoints", subtitle: "HTTP export endpoints", status: "done" },
  { id: "S5", label: "Queue", subtitle: "Background export queue", status: "running" },
  { id: "S6", label: "Dialog", subtitle: "Export dialog", status: "running" },
  { id: "S8", label: "Perms", subtitle: "Export permissions", status: "running" },
];

export const CONFLICT_FILES: readonly ConflictMatrixFile[] = [
  {
    path: "internal/billing/export_routes.go",
    edits: [
      {
        columnId: "S4",
        lines: [82, 110],
        summary: "Returns an instant download link when an export finishes within 5 seconds.",
      },
      {
        columnId: "S5",
        lines: [88, 114],
        summary: "Runs large exports in the background and streams live status updates.",
      },
    ],
  },
  {
    path: "internal/billing/export_types.go",
    edits: [
      { columnId: "S4", lines: [14, 38], summary: "Adds SignedDownloadResponse DTO." },
      { columnId: "S5", lines: [54, 79], summary: "Adds ExportRetryPolicy fields." },
    ],
  },
  {
    path: "web/src/systems/billing/export-client.ts",
    edits: [
      {
        columnId: "S6",
        lines: [22, 68],
        summary: "Calls POST /billing/exports with format preset.",
      },
      { columnId: "S8", lines: [94, 120], summary: "Adds workspace export permission check." },
    ],
  },
];

/** Derives the 14 landed commits of the 24-slice volume fixture directly from `buildVolume24Slices()`, newest first (HEAD on S14). */
export function buildVolume24Commits(): BranchGraphCommit[] {
  const integrated = buildVolume24Slices().filter(slice => slice.state === "integrated");
  const commitIdBySlice = new Map(
    integrated.map(slice => [slice.id, `c-vol-${slice.id.toLowerCase()}`])
  );

  return [...integrated].reverse().map((slice, idx) => {
    const depId = slice.dependsOn.find(dep => commitIdBySlice.has(dep));
    const num = Number.parseInt(slice.id.slice(1), 10) || idx + 1;
    const minsAgo = 6 + idx * 4;
    return {
      id: commitIdBySlice.get(slice.id)!,
      baseCommitId: depId ? commitIdBySlice.get(depId) : undefined,
      sha: slice.integratedCommit,
      sourceSha: slice.sourceHead,
      tag: slice.id,
      trailer: `Spec-Slice: billing-export/${slice.id}`,
      sourceBranch: slice.worktree,
      title: slice.scope,
      authorName: `Implementer · ${slice.shortScope}`,
      status: "landed" as const,
      timeLabel: `${minsAgo}m ago`,
      files: 3 + (num % 4),
      added: 120 + ((num * 37) % 280),
      removed: 4 + ((num * 11) % 28),
      detail:
        slice.sendBacks > 0
          ? `Squashed onto feat/billing-export after ${slice.sendBacks} ${slice.sendBacks === 1 ? "send back" : "send backs"}.`
          : `Squashed cleanly as Spec-Slice: billing-export/${slice.id}.`,
    };
  });
}

export const VOLUME_CONFLICT_COLUMNS: readonly ConflictMatrixColumn[] = [
  { id: "S14", label: "Perms", subtitle: "Permissions", status: "done" },
  { id: "S15", label: "Presets", subtitle: "Column picker presets", status: "running" },
  { id: "S16", label: "Toast", subtitle: "Status toast", status: "running" },
  { id: "S17", label: "Preview", subtitle: "CSV preview sheet", status: "running" },
];

export const VOLUME_CONFLICT_FILES: readonly ConflictMatrixFile[] = [
  {
    path: "web/src/systems/billing/export-presets.ts",
    edits: [
      {
        columnId: "S14",
        lines: [14, 38],
        summary: "Guards saved export presets behind workspace billing role.",
      },
      {
        columnId: "S15",
        lines: [52, 88],
        summary: "Persists custom column picker selections per preset.",
      },
    ],
  },
  {
    path: "web/src/systems/billing/export-status.ts",
    edits: [
      { columnId: "S16", lines: [18, 46], summary: "Streams large-export progress toast events." },
      {
        columnId: "S17",
        lines: [64, 98],
        summary: "Fetches filtered CSV preview rows for audit sheet.",
      },
    ],
  },
];
