import type { SpecFileEntry, SpecSlice, SpecSliceLayer } from "../model";
import { isoAgo } from "./time";

const MIN = 60_000;

export const BILLING_SPEC_FILES: readonly SpecFileEntry[] = [
  {
    name: "_spec.md",
    status: "ready",
    summary: "Product requirements and technical contract for Billing export",
    excerpt:
      "# Billing export\n\nStream invoices, credit notes, and tax ledgers to CSV and Parquet with signed download URLs and audit trail entries.",
  },
  {
    name: "_slices.md",
    status: "ready",
    summary: "9 accepted slices across backend (5), frontend (3), and docs (1)",
    excerpt:
      "| Slice | Layer | Depends on | Scope | Spec refs |\n| S1 | backend | none | Export job schema and SQLite migration | US-001 |\n| S2 | backend | S1 | Streaming CSV and Parquet writer | US-001, US-003 |\n| S5 | backend | S2 | Async export queue runner and retry policy | US-003, US-005 |",
  },
  {
    name: "_run.md",
    status: "live",
    summary: "Owner sess-sc-conductor · worktree spec-billing-export · branch feat/billing-export",
    excerpt:
      "- Owner: sess-sc-conductor\n- Integration: worktree spec-billing-export, branch feat/billing-export\n- S1 | sess-sc-s1 | worktree s1 | source 44d01bc | integrated 91ab3f2\n- S2 | sess-sc-s2 | worktree s2 | source 8e22f70 | integrated a7c3e10\n- S3 | sess-sc-s3 | worktree s3 | source 3b11a09 | integrated c4d9081\n- S4 | sess-sc-s4 | worktree s4 | source 77a4d2c | integrated e12f94b",
  },
  {
    name: "_uiux.md",
    status: "ready",
    summary: "Export dialog, history drawer, and billing permissions UI contract",
    excerpt:
      "Export dialog launches from Billing > Invoices. Downloads past 50,000 rows transition to background generation with status in the history drawer.",
  },
  {
    name: "_tests.md",
    status: "ready",
    summary: "Streaming backpressure, idempotency, and signed URL expiry suites",
    excerpt:
      "Invariants: zero duplicate ledger rows across queue retries; signed links expire in 15 minutes; Parquet schema matches OpenAPI decimal precision.",
  },
  {
    name: "adrs/adr-001.md",
    status: "ready",
    summary: "ADR-001: Stream Parquet chunks via temp object store before signing",
    excerpt:
      "Decision: write bounded 16 MiB row groups to workspace temp storage and emit one audit event per download token.",
  },
];

/** Canonical 9-slice running state for "Billing export" (4 integrated, 3 running, 2 waiting/queued). */
export const RUNNING_SLICES: readonly SpecSlice[] = [
  {
    id: "S1",
    layer: "backend",
    dependsOn: [],
    shortScope: "Schema",
    scope: "Export job schema and SQLite migration",
    specRefs: ["US-001", "ADR-001"],
    state: "integrated",
    durationMs: 9 * MIN,
    sessionId: "sess-sc-s1",
    implementerName: "impl-s1-schema",
    provider: "claude",
    model: "Claude Sonnet 4.5",
    worktree: "s1-schema",
    sourceHead: "44d01bc",
    integratedCommit: "91ab3f2",
    sendBacks: 0,
    statusLine: "Squashed as Spec-Slice: billing-export/S1",
    startedAt: isoAgo(46),
    updatedAt: isoAgo(37),
  },
  {
    id: "S2",
    layer: "backend",
    dependsOn: ["S1"],
    shortScope: "Writer",
    scope: "Streaming CSV and Parquet writer",
    specRefs: ["US-001", "US-003"],
    state: "integrated",
    durationMs: 14 * MIN,
    sessionId: "sess-sc-s2",
    implementerName: "impl-s2-writer",
    provider: "claude",
    model: "Claude Opus 4.5",
    worktree: "s2-writer",
    sourceHead: "8e22f70",
    integratedCommit: "a7c3e10",
    sendBacks: 1,
    statusLine: "Squashed after 1 send back (chunk flush test)",
    startedAt: isoAgo(36),
    updatedAt: isoAgo(22),
  },
  {
    id: "S3",
    layer: "backend",
    dependsOn: ["S1"],
    shortScope: "Audit",
    scope: "Audit ledger event emitter and retention",
    specRefs: ["US-004"],
    state: "integrated",
    durationMs: 11 * MIN,
    sessionId: "sess-sc-s3",
    implementerName: "impl-s3-audit",
    provider: "codex",
    model: "GPT-5.3 Codex",
    worktree: "s3-audit",
    sourceHead: "3b11a09",
    integratedCommit: "c4d9081",
    sendBacks: 0,
    statusLine: "Squashed as Spec-Slice: billing-export/S3",
    startedAt: isoAgo(36),
    updatedAt: isoAgo(25),
  },
  {
    id: "S4",
    layer: "backend",
    dependsOn: ["S2", "S3"],
    shortScope: "Endpoints",
    scope: "HTTP export endpoints and signed download URLs",
    specRefs: ["US-002", "US-004"],
    state: "integrated",
    durationMs: 13 * MIN,
    sessionId: "sess-sc-s4",
    implementerName: "impl-s4-api",
    provider: "claude",
    model: "Claude Opus 4.5",
    worktree: "s4-api",
    sourceHead: "77a4d2c",
    integratedCommit: "e12f94b",
    sendBacks: 1,
    statusLine: "Squashed after 1 send back (signed URL header)",
    startedAt: isoAgo(21),
    updatedAt: isoAgo(8),
  },
  {
    id: "S5",
    layer: "backend",
    dependsOn: ["S2"],
    shortScope: "Queue",
    scope: "Async export queue runner and retry policy",
    specRefs: ["US-003", "US-005"],
    state: "running",
    durationMs: 12 * MIN,
    sessionId: "sess-sc-s5",
    implementerName: "impl-s5-queue",
    provider: "claude",
    model: "Claude Opus 4.5",
    worktree: "s5-queue",
    sourceHead: "5f91c3a",
    sendBacks: 0,
    statusLine: "Implementing bounded queue retry backoff tests",
    startedAt: isoAgo(12),
    updatedAt: isoAgo(1),
  },
  {
    id: "S6",
    layer: "frontend",
    dependsOn: ["S4"],
    shortScope: "Dialog",
    scope: "Export dialog with format and range controls",
    specRefs: ["US-002"],
    state: "running",
    durationMs: 8 * MIN,
    sessionId: "sess-sc-s6",
    implementerName: "impl-s6-dialog",
    provider: "claude",
    model: "Claude Sonnet 4.5",
    worktree: "s6-dialog",
    sourceHead: "2a80e44",
    sendBacks: 0,
    statusLine: "Wiring CSV/Parquet preset controls and validation",
    startedAt: isoAgo(8),
    updatedAt: isoAgo(1),
  },
  {
    id: "S7",
    layer: "frontend",
    dependsOn: ["S5", "S6"],
    shortScope: "History",
    scope: "Export history drawer and live download state",
    specRefs: ["US-005"],
    state: "waiting",
    durationMs: 10 * MIN,
    estimatedSlot: true,
    sendBacks: 0,
    statusLine: "Waits for S5 and S6 integration",
  },
  {
    id: "S8",
    layer: "frontend",
    dependsOn: ["S4"],
    shortScope: "Perms",
    scope: "Billing settings export permissions panel",
    specRefs: ["US-006"],
    state: "running",
    durationMs: 6 * MIN,
    sessionId: "sess-sc-s8",
    implementerName: "impl-s8-perms",
    provider: "codex",
    model: "GPT-5.3 Codex",
    worktree: "s8-perms",
    sourceHead: "9d44b11",
    sendBacks: 0,
    statusLine: "Adding workspace export role toggle",
    startedAt: isoAgo(6),
    updatedAt: isoAgo(1),
  },
  {
    id: "S9",
    layer: "docs",
    dependsOn: ["S7", "S8"],
    shortScope: "Docs",
    scope: "CLI reference, OpenAPI spec, and operator guide",
    specRefs: ["US-007"],
    state: "queued",
    durationMs: 8 * MIN,
    estimatedSlot: true,
    sendBacks: 0,
    statusLine: "Waits for S7 and S8 integration",
  },
];

export function proposedBillingSlices(): SpecSlice[] {
  return RUNNING_SLICES.map(slice => ({
    ...slice,
    state: "proposed",
    estimatedSlot: true,
    sessionId: undefined,
    implementerName: undefined,
    worktree: undefined,
    sourceHead: undefined,
    integratedCommit: undefined,
    sendBacks: 0,
    statusLine:
      slice.dependsOn.length === 0
        ? "Wave 1 · ready to dispatch"
        : `Depends on ${slice.dependsOn.join(", ")}`,
    startedAt: undefined,
    updatedAt: undefined,
  }));
}

export function allIntegratedBillingSlices(): SpecSlice[] {
  const extraCommits: Record<string, { source: string; commit: string; mins: number }> = {
    S5: { source: "5f91c3a", commit: "b82d14e", mins: 16 },
    S6: { source: "2a80e44", commit: "d31c80a", mins: 11 },
    S7: { source: "6c10e77", commit: "f09b412", mins: 13 },
    S8: { source: "9d44b11", commit: "19a7c60", mins: 9 },
    S9: { source: "7e20b15", commit: "e91f4c2", mins: 7 },
  };
  return RUNNING_SLICES.map(slice => {
    const extra = extraCommits[slice.id];
    if (!extra) return slice;
    return {
      ...slice,
      state: "integrated",
      estimatedSlot: false,
      durationMs: extra.mins * MIN,
      sourceHead: extra.source,
      integratedCommit: extra.commit,
      implementerName: slice.implementerName ?? `impl-${slice.id.toLowerCase()}`,
      sessionId: slice.sessionId ?? `sess-sc-${slice.id.toLowerCase()}`,
      statusLine: `Squashed as Spec-Slice: billing-export/${slice.id}`,
    };
  });
}

/** Exact 32-character names for volume stress testing (brief §6). */
export const VOLUME_LONG_NAMES = [
  "invoice-parquet-stream-validator",
  "tax-ledger-reconciliation-runner",
  "export-audit-retention-scheduler",
] as const;

const VOLUME_LAYERS: readonly SpecSliceLayer[] = [
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "backend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "frontend",
  "docs",
  "docs",
  "docs",
  "docs",
];

/** 24-slice volume fixture spanning 6 dependency waves and three 32-character names. */
export function buildVolume24Slices(): SpecSlice[] {
  const scopes = [
    "Export job schema and SQLite migration",
    "Streaming CSV and Parquet writer",
    "Audit ledger event emitter and retention",
    "HTTP export endpoints and signed URLs",
    "Async export queue runner and retry policy",
    "Multi-currency tax rounding precision table",
    "Chunk checksum verification and manifest",
    "Tenant export rate limiter and quota hook",
    "Dead-letter export recovery sweep",
    "Signed URL revocation and audit webhook",
    "Object storage lifecycle cleanup job",
    "Export dialog with format and range controls",
    "Export history drawer and download progress",
    "Billing settings export permissions panel",
    "Column picker and saved export presets",
    "Large export streaming status toast",
    "Audit trail filter and CSV preview sheet",
    "Retry failed export confirmation flow",
    "Empty and permission-denied export states",
    "Responsive mobile drawer export layout",
    "OpenAPI schema and generated client types",
    "CLI export commands and flags reference",
    "Operator runbook for stuck export queues",
    "QA scenarios and migration release notes",
  ];

  const shortScopes = [
    "Schema",
    "Writer",
    "Audit",
    "Endpoints",
    "Queue",
    "Rounding",
    "Checksum",
    "Quota",
    "Recovery",
    "Revoke",
    "Cleanup",
    "Dialog",
    "History",
    "Perms",
    "Presets",
    "Toast",
    "Preview",
    "Retry UI",
    "Empty UI",
    "Mobile",
    "OpenAPI",
    "CLI Docs",
    "Runbook",
    "QA Notes",
  ];

  const sourceShas = [
    "44d01bc",
    "8e22f70",
    "3b11a09",
    "77a4d2c",
    "5f91c3a",
    "2c84e19",
    "9a31b40",
    "6e12f88",
    "1d49c73",
    "83a7e05",
    "4b90d12",
    "2a80e44",
    "6c10e77",
    "9d44b11",
    "7f28a63",
    "5e19d04",
    "3c67b82",
    "8a41f95",
  ];

  const integratedShas = [
    "91ab3f2",
    "a7c3e10",
    "c4d9081",
    "e12f94b",
    "b82d14e",
    "63f8c2a",
    "4d91a07",
    "8b2e5f1",
    "2f70d94",
    "71c4a8e",
    "39e2b61",
    "d31c80a",
    "f09b412",
    "19a7c60",
  ];

  return VOLUME_LAYERS.map((layer, i) => {
    const num = i + 1;
    const id = `S${num}`;
    const wave = Math.floor(i / 4);
    const deps: string[] =
      wave === 0
        ? []
        : wave === 1
          ? ["S1"]
          : wave === 2
            ? [`S${4 + (i % 4) + 1}`]
            : wave === 3
              ? [`S${8 + (i % 4) + 1}`]
              : wave === 4
                ? [`S${12 + (i % 4) + 1}`, `S${12 + ((i + 1) % 4) + 1}`]
                : ["S17", "S20"];

    const state: SpecSlice["state"] =
      num <= 14 ? "integrated" : num <= 18 ? "running" : num <= 21 ? "waiting" : "queued";
    const shortScope = shortScopes[i] ?? `Slice ${num}`;
    const slug = shortScope.toLowerCase().replace(/\s+/g, "-");
    const longName =
      num === 15
        ? VOLUME_LONG_NAMES[0]
        : num === 16
          ? VOLUME_LONG_NAMES[1]
          : num === 17
            ? VOLUME_LONG_NAMES[2]
            : `impl-s${num}-${slug}`;

    return {
      id,
      layer,
      dependsOn: deps,
      shortScope,
      scope: scopes[i] ?? `Slice ${num} implementation`,
      specRefs: [`US-0${String((num % 9) + 1)}`],
      state,
      durationMs: (7 + (num % 8)) * MIN,
      estimatedSlot: state === "waiting" || state === "queued",
      sessionId: state === "integrated" || state === "running" ? `sess-vol-${num}` : undefined,
      implementerName: state === "integrated" || state === "running" ? longName : undefined,
      provider: num % 3 === 0 ? "codex" : "claude",
      model: num % 3 === 0 ? "GPT-5.3 Codex" : "Claude Opus 4.5",
      worktree: `s${num}-${slug}`,
      sourceHead: state === "integrated" || state === "running" ? sourceShas[i] : undefined,
      integratedCommit: state === "integrated" ? integratedShas[i] : undefined,
      sendBacks: num % 5 === 0 ? 2 : num % 4 === 0 ? 1 : 0,
      statusLine:
        state === "integrated"
          ? `Squashed as Spec-Slice: billing-export/${id}`
          : state === "running"
            ? "Running focused suite and preparing commit"
            : `Waits on ${deps.join(", ")}`,
      startedAt: state === "integrated" || state === "running" ? isoAgo(64 - wave * 9) : undefined,
      updatedAt:
        state === "running"
          ? isoAgo(1)
          : state === "integrated"
            ? isoAgo(6 + (14 - num) * 4)
            : undefined,
    };
  });
}
