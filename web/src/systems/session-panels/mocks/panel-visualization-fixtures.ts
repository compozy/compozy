// Wire fixtures for the progress visualization kinds (`_uiux.md` S5): stage_track,
// critical_path, budget_meter, dag, checks and run_transit, each with its required v1 fallback.
// The data follows the approved spec-cycle prototype ("Billing export", running state).

import type { PanelBlock } from "../types";

const SEC = 1_000;
const MIN = 60 * SEC;

export const STAGE_TRACK_BLOCK: PanelBlock = {
  type: "stage_track",
  id: "progress",
  title: "Progress",
  subtitle:
    "Work moves through six stages. Click any stage or fix chip to see what happened there.",
  stages: [
    { id: "spec", label: "Spec", status: "done", duration: "11m", detail: "Finished the spec." },
    { id: "plan", label: "Plan", status: "done", duration: "2m", detail: "Approved 9 parts." },
    {
      id: "build",
      label: "Build",
      status: "running",
      duration: "35m",
      progress: 0.56,
      detail: "3 parts are being built in parallel while 2 wait for earlier work.",
    },
    {
      id: "combine",
      label: "Combine",
      status: "running",
      progress: 0.44,
      detail: "4 finished parts have landed cleanly onto the shared branch.",
    },
    { id: "review", label: "Review", status: "queued", detail: "Two reviewers check the work." },
    { id: "ship", label: "Ship", status: "queued", detail: "Checks, journeys and the PR." },
  ],
  loops: [
    {
      id: "combine-build",
      from: "combine",
      to: "build",
      count: 2,
      label: "Sent back for a fix",
      reasons: [
        "CSV and Parquet writer: added a flush check for large export chunks.",
        "Download endpoints: added the private cache header on signed links.",
      ],
    },
  ],
  fallback: {
    type: "progress",
    label: "Stages",
    total: 6,
    segments: [
      { label: "Done", tone: "neutral", value: 2 },
      { label: "In progress", tone: "neutral", value: 2 },
    ],
  },
};

const GROUP = { backend: "Backend", frontend: "Interface", docs: "Guide" } as const;

type PartRow = readonly [
  id: string,
  short: string,
  label: string,
  lane: keyof typeof GROUP,
  deps: readonly string[],
  status: string,
  minutes: number,
  fixes: number,
];

/** The nine Billing export parts from the prototype fixtures, in build order. */
const PARTS: readonly PartRow[] = [
  ["S1", "Schema", "Export job schema and SQLite migration", "backend", [], "done", 9, 0],
  ["S2", "Writer", "Streaming CSV and Parquet writer", "backend", ["S1"], "done", 14, 1],
  ["S3", "Audit", "Audit ledger event emitter", "backend", ["S1"], "done", 11, 0],
  [
    "S4",
    "Endpoints",
    "HTTP export endpoints and signed links",
    "backend",
    ["S2", "S3"],
    "done",
    13,
    1,
  ],
  [
    "S5",
    "Queue",
    "Async export queue runner and retry policy",
    "backend",
    ["S2"],
    "running",
    12,
    0,
  ],
  ["S6", "Dialog", "Export dialog with format controls", "frontend", ["S4"], "running", 8, 0],
  ["S7", "History", "Export history drawer", "frontend", ["S5", "S6"], "waiting", 0, 0],
  ["S8", "Perms", "Billing export permissions panel", "frontend", ["S4"], "running", 6, 0],
  ["S9", "Docs", "CLI reference and operator guide", "docs", ["S7", "S8"], "queued", 0, 0],
];

export const CRITICAL_PATH_BLOCK: PanelBlock = {
  type: "critical_path",
  id: "path",
  title: "Path to finish",
  subtitle: "Shows which parts wait on earlier ones so you can see what sets the finish time.",
  lanes: [
    { id: "backend", title: "Backend" },
    { id: "frontend", title: "Interface" },
    { id: "docs", title: "Guide" },
  ],
  spans: PARTS.map(([id, short, label, lane, deps, status, minutes, fixes]) => ({
    id,
    ref: id,
    label,
    short_label: short,
    lane,
    status,
    deps: [...deps],
    ...(minutes > 0 ? { duration_ms: minutes * MIN } : {}),
    ...(status === "queued" || status === "waiting" ? {} : { owner: `impl-${id.toLowerCase()}` }),
    ...(fixes > 0 ? { rounds: fixes + 1 } : {}),
  })),
  fallback: {
    type: "list",
    groups: [
      {
        title: "Path to finish",
        count: PARTS.length,
        rows: PARTS.map(([id, , label]) => ({ id, title: label })),
      },
    ],
  },
};

export const BUDGET_METER_BLOCK: PanelBlock = {
  type: "budget_meter",
  id: "usage",
  title: "Usage",
  subtitle: "AI token usage and estimated spend across building, reviewing and coordinating.",
  summary: "$13.80",
  unit: "tokens",
  total: 1_140_000,
  limit: 1_500_000,
  complete: true,
  live: true,
  segments: [
    { id: "build", label: "Building", value: 940_000, tone: "strong", secondary: "$11.40" },
    { id: "review", label: "Reviewing", value: 0, tone: "mid", secondary: "$0.00" },
    { id: "coord", label: "Coordinating", value: 200_000, tone: "soft", secondary: "$2.40" },
  ],
  fallback: {
    type: "metric_grid",
    metrics: [
      { label: "Used", value: "1.14M" },
      { label: "Limit", value: "1.5M" },
    ],
  },
};

export const DAG_BLOCK: PanelBlock = {
  type: "dag",
  id: "parts",
  title: "Parts map",
  subtitle: "Arrows show which parts wait on earlier ones before they can start.",
  table_label: "Parts",
  nodes: PARTS.map(([id, short, label, lane, , status, , fixes]) => ({
    id,
    title: short,
    subtitle: label,
    group: GROUP[lane],
    status,
    ...(fixes > 0 ? { badge: fixes } : {}),
    ...(status === "running" ? { session_id: `sess-${id.toLowerCase()}` } : {}),
    detail: `${label}.`,
  })),
  edges: PARTS.flatMap(([id, , , , deps]) => deps.map(from => ({ from, to: id, weight: 1 }))),
  fallback: {
    type: "graph",
    nodes: PARTS.map(([id, short]) => ({ id, title: short })),
    edges: PARTS.flatMap(([id, , , , deps]) => deps.map(from => ({ from, to: id, weight: 1 }))),
  },
};

/**
 * The parts map as the spec-cycle tree sends it: the full scope in `title` and the face name in
 * `short_label`. The host shows the short name and keeps the full one for the tooltip and detail.
 */
export const DAG_SHORT_LABEL_BLOCK: PanelBlock = {
  ...DAG_BLOCK,
  id: "parts-short",
  nodes: PARTS.map(([id, short, label, lane, , status]) => ({
    id,
    title: label,
    short_label: short,
    group: GROUP[lane],
    status,
  })),
};

/** The pull request checks: [id, label, start s, duration s]; one failed. */
const CHECK_ROWS: readonly (readonly [string, string, number, number])[] = [
  ["go-test", "Backend tests", 0, 102],
  ["go-vet", "Go checks", 0, 38],
  ["codegen", "Codegen check", 0, 24],
  ["web-test", "Web unit tests", 24, 51],
  ["web-type", "Web type check", 24, 41],
  ["web-lint", "Web style checks", 24, 19],
  ["ui-build", "UI package build", 38, 33],
  ["e2e", "End-to-end export", 75, 96],
];

export const CHECKS_BLOCK: PanelBlock = {
  type: "checks",
  id: "checks",
  title: "Automated checks",
  subtitle: "Each check on one time axis, so slow or failing checks stand out.",
  summary: "7 of 8 passed · 1 failed",
  total_duration_ms: 180 * SEC,
  items: CHECK_ROWS.map(([id, label, start, duration]) =>
    id === "web-type"
      ? {
          id,
          label,
          status: "failed",
          start_ms: start * SEC,
          duration_ms: duration * SEC,
          detail:
            "The export history view still uses an old link status name that was renamed during an earlier fix.",
          repair_note: "Builder repairing Export history · checks re-run once it lands",
          excerpt: "export-history.tsx:118:22 - error TS2339: Property 'expired' does not exist.",
        }
      : { id, label, status: "passed", start_ms: start * SEC, duration_ms: duration * SEC }
  ),
  fallback: {
    type: "list",
    groups: [{ title: "Checks", count: 8, rows: [{ id: "web-type", title: "Web type check" }] }],
  },
};

export const RUN_TRANSIT_BLOCK: PanelBlock = {
  type: "run_transit",
  id: "transit",
  title: "Merge readiness",
  subtitle: "How far the combined work is from merging into the target branch.",
  from: { code: "Combined work", label: "9 parts landed" },
  to: { code: "Pull request #418", label: "Target: main" },
  progress: 0.88,
  status: "failed",
  badge: "A check failed",
  link: { label: "Open #418", url: "https://github.com/compozy/compozy/pull/418" },
  fallback: {
    type: "progress",
    label: "Merge readiness",
    total: 8,
    segments: [
      { label: "Passed", tone: "neutral", value: 7 },
      { label: "Failed", tone: "danger", value: 1 },
    ],
  },
};
