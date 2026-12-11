// Wire fixtures for the history visualization kinds (`_uiux.md` S5): activity_log, lanes,
// branch_graph, conflict_matrix and findings, each with its required v1 fallback. The data
// follows the approved spec-cycle prototype ("Billing export", running state).

import type { PanelBlock } from "../types";

/** A fixed clock, so every time label and axis reads the same in every run. */
export const VIZ_FIXTURE_NOW = Date.UTC(2026, 11, 10, 15, 0, 0);
const MIN = 60_000;
const ago = (minutes: number) => VIZ_FIXTURE_NOW - minutes * MIN;

export const ACTIVITY_LOG_BLOCK: PanelBlock = {
  type: "activity_log",
  id: "history",
  title: "History",
  subtitle: "A story of finished steps and fixes. Side rails show parallel work.",
  entries: [
    { id: "a1", action: "Approved the build plan and started work", at: ago(46) },
    { id: "a2", action: "Landed", subject: "Schema", after: "onto the shared branch", at: ago(37) },
    { id: "a3", action: "Started building", subject: "Writer", thread: "s2", at: ago(36) },
    { id: "a4", action: "Started building", subject: "Audit", thread: "s3", at: ago(35) },
    {
      id: "a5",
      action: "Sent back for a fix:",
      subject: "Writer",
      quote: "Added a flush check for large export chunks.",
      thread: "s2",
      status: "attention",
      at: ago(29),
    },
    { id: "a6", action: "Landed", subject: "Audit", merges: ["s3"], at: ago(25) },
    { id: "a7", action: "Landed", subject: "Writer", merges: ["s2"], at: ago(22) },
    { id: "a8", action: "Landed", subject: "Endpoints", detail: "e12f94b", at: ago(8) },
    { id: "a9", action: "Building", subject: "Queue", status: "running", at: ago(1) },
  ],
  fallback: {
    type: "timeline",
    lanes: [{ id: "run", title: "Run" }],
    spans: [{ lane: "run", from: ago(46), to: ago(1), text: "Run" }],
  },
};

/** One timeline lane per part, with its work spans: [lane, title, [from, to, label, done]]. */
const LANE_ROWS: readonly (readonly [
  string,
  string,
  readonly (readonly [number, number, string, boolean])[],
])[] = [
  [
    "conductor",
    "Conductor",
    [
      [48, 40, "Spec and plan", true],
      [40, 0, "Coordinating", false],
    ],
  ],
  ["s1", "Schema", [[44, 37, "Schema", true]]],
  [
    "s2",
    "Writer",
    [
      [36, 29, "Round 1", true],
      [27, 22, "Fix", true],
    ],
  ],
  ["s3", "Audit", [[36, 25, "Audit", true]]],
  [
    "s4",
    "Endpoints",
    [
      [21, 14, "Round 1", true],
      [12, 8, "Fix", true],
    ],
  ],
  [
    "s5",
    "Queue",
    [
      [18, 12, "Round 1", true],
      [5, 0, "Fix", false],
    ],
  ],
  ["s6", "Dialog", [[4, 0, "Dialog", false]]],
  ["s8", "Perms", [[3, 0, "Perms", false]]],
];

export const LANES_BLOCK: PanelBlock = {
  type: "lanes",
  id: "timeline",
  title: "Parallel timeline",
  subtitle: "Each part on one shared clock. Press Play to replay earlier rounds.",
  replay: true,
  range: { from: ago(48), to: VIZ_FIXTURE_NOW },
  lanes: LANE_ROWS.map(([id, title]) => ({ id, title })),
  spans: LANE_ROWS.flatMap(([lane, , spans]) =>
    spans.map(([from, to, label, done], index) => ({
      id: `${lane}-${index}`,
      lane,
      from: ago(from),
      to: ago(to),
      tone: done ? "done" : "running",
      label,
    }))
  ),
  arcs: [
    {
      id: "arc-s1",
      from_lane: "conductor",
      to_lane: "s1",
      at: ago(44),
      kind: "handoff",
      label: "Start Schema",
    },
    {
      id: "arc-s2",
      from_lane: "conductor",
      to_lane: "s2",
      at: ago(36),
      kind: "handoff",
      label: "Start Writer",
    },
    {
      id: "arc-sb2",
      from_lane: "conductor",
      to_lane: "s2",
      at: ago(28),
      kind: "return",
      label: "Sent back",
    },
    {
      id: "arc-sb4",
      from_lane: "conductor",
      to_lane: "s4",
      at: ago(13),
      kind: "return",
      label: "Sent back",
    },
    {
      id: "arc-sb5",
      from_lane: "conductor",
      to_lane: "s5",
      at: ago(6),
      kind: "return",
      label: "Sent back",
    },
  ],
  milestones: [
    { id: "ms-s1", lane: "s1", at: ago(37), label: "Landed Schema", code: "91ab3f2" },
    { id: "ms-s3", lane: "s3", at: ago(25), label: "Landed Audit", code: "c4d9081" },
    { id: "ms-s2", lane: "s2", at: ago(22), label: "Landed Writer", code: "a7c3e10" },
    { id: "ms-s4", lane: "s4", at: ago(8), label: "Landed Endpoints", code: "e12f94b" },
  ],
  fallback: {
    type: "timeline",
    range: { from: ago(48), to: VIZ_FIXTURE_NOW },
    lanes: LANE_ROWS.map(([id, title]) => ({ id, title })),
    spans: [{ lane: "s5", from: ago(5), to: VIZ_FIXTURE_NOW, text: "Queue" }],
  },
};

export const BRANCH_GRAPH_BLOCK: PanelBlock = {
  type: "branch_graph",
  id: "branch",
  title: "Landed changes",
  subtitle: "Each finished part lands as one commit on the shared branch.",
  branch: "feat/billing-export",
  head: "e12f94b",
  commits: [
    {
      id: "c-s5",
      base_commit_id: "c-s4",
      tag: "S5",
      title: "Async export queue runner and retry policy",
      source_branch: "s5-queue",
      source_sha: "5f91c3a",
      author: "Queue",
      status: "integrating",
      time_label: "now",
      files: 4,
      added: 218,
      removed: 14,
      body: "Running the focused backend suite before landing.",
    },
    {
      id: "c-s4",
      base_commit_id: "c-s2",
      sha: "e12f94b",
      source_sha: "77a4d2c",
      tag: "S4",
      trailer: "Spec-Slice: billing-export/S4",
      source_branch: "s4-api",
      title: "HTTP export endpoints and signed download URLs",
      author: "Endpoints",
      status: "landed",
      time_label: "8m ago",
      files: 5,
      added: 312,
      removed: 19,
    },
    {
      id: "c-s2",
      base_commit_id: "c-s3",
      sha: "a7c3e10",
      tag: "S2",
      source_branch: "s2-writer",
      title: "Streaming CSV and Parquet writer",
      author: "Writer",
      status: "landed",
      time_label: "22m ago",
    },
    {
      id: "c-s3",
      base_commit_id: "c-s1",
      sha: "c4d9081",
      tag: "S3",
      source_branch: "s3-audit",
      title: "Audit ledger event emitter and retention",
      author: "Audit",
      status: "landed",
      time_label: "25m ago",
    },
    {
      id: "c-s1",
      sha: "91ab3f2",
      tag: "S1",
      source_branch: "s1-schema",
      title: "Export job schema and SQLite migration",
      author: "Schema",
      status: "landed",
      time_label: "37m ago",
    },
  ],
  fallback: {
    type: "timeline",
    lanes: [{ id: "branch", title: "feat/billing-export" }],
    marks: [{ lane: "branch", at: ago(8), ref: "e12f94b" }],
  },
};

export const CONFLICT_MATRIX_BLOCK: PanelBlock = {
  type: "conflict_matrix",
  id: "overlaps",
  title: "Overlapping files",
  subtitle: "Files that more than one part edited, and where the edits overlap.",
  columns: [
    { id: "S4", title: "Endpoints", subtitle: "HTTP export endpoints", status: "done" },
    { id: "S5", title: "Queue", subtitle: "Background export queue", status: "running" },
    { id: "S6", title: "Dialog", subtitle: "Export dialog", status: "running" },
  ],
  files: [
    {
      path: "internal/billing/export_routes.go",
      edits: [
        {
          column_id: "S4",
          lines: { from: 82, to: 110 },
          summary: "Returns an instant download link when an export finishes within 5 seconds.",
        },
        {
          column_id: "S5",
          lines: { from: 88, to: 114 },
          summary: "Runs large exports in the background and streams live status updates.",
        },
      ],
    },
    {
      path: "web/src/systems/billing/export-client.ts",
      edits: [{ column_id: "S6", lines: { from: 22, to: 68 }, summary: "Format presets." }],
    },
  ],
  fallback: {
    type: "list",
    groups: [{ title: "File overlaps", count: 1, rows: [{ id: "f1", title: "export_routes.go" }] }],
  },
};

export const FINDINGS_BLOCK: PanelBlock = {
  type: "findings",
  id: "findings",
  title: "Findings",
  subtitle: "What reviewers found. Shared spots mean both reviewers flagged the same line.",
  actors: [
    {
      id: "rev-sec",
      name: "Security reviewer",
      step: "Checking signed download permissions",
      done: 9,
      total: 12,
      status: "running",
    },
    {
      id: "rev-cor",
      name: "Correctness reviewer",
      step: "Checking export retries and audit history accuracy",
      done: 11,
      total: 12,
      status: "running",
    },
  ],
  findings: [
    {
      id: "f-004-sec",
      actor_id: "rev-sec",
      severity: "blocker",
      disposition: "open",
      title: "Expired download links return an empty file",
      summary: "An expired link saves an empty file instead of telling the user it expired.",
      repair_status: "The conductor sent this back to Download endpoints for a fix · 5m ago",
      location: "internal/billing/export_routes.go:118",
      ref: "US-004",
      time_label: "5m ago",
    },
    {
      id: "f-004-cor",
      actor_id: "rev-cor",
      severity: "blocker",
      disposition: "open",
      title: "Expired download attempts are not audited",
      location: "internal/billing/export_routes.go:118",
      time_label: "4m ago",
    },
    {
      id: "f-005",
      actor_id: "rev-sec",
      severity: "nit",
      disposition: "open",
      title: "Include the workspace name when a download is denied",
      time_label: "6m ago",
    },
  ],
  fallback: {
    type: "list",
    groups: [{ title: "Findings", count: 3, rows: [{ id: "f-004", title: "Expired links" }] }],
  },
};
