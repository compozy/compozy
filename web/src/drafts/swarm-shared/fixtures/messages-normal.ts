/**
 * Normal 42-message fixture (`#1` to `#42`) with `#12` primary-key contract anchor,
 * quotes, inline mentions, captures, and quiet system markers.
 * Bodies never repeat a leading `@mention` that the recipients list already shows.
 * Re-exported from `./messages.ts`.
 */
import type { SwarmMessage, SwarmMessageAuthorKind, SwarmMessageKind } from "../model";
import { NORMAL_CAPTURE_SERIES } from "./captures";
import { isoAgo } from "./time";

interface MessageSeed {
  author: string;
  authorKind: SwarmMessageAuthorKind;
  recipients: readonly string[];
  kind: SwarmMessageKind;
  text: string;
  replyTo?: number;
  mentions?: readonly string[];
  cites?: readonly number[];
  captureIdx?: [number, number];
}

const m = (
  author: string,
  authorKind: SwarmMessageAuthorKind,
  recipients: readonly string[],
  kind: SwarmMessageKind,
  text: string,
  extra?: Partial<Pick<MessageSeed, "replyTo" | "mentions" | "cites" | "captureIdx">>
): MessageSeed => ({ author, authorKind, recipients, kind, text, ...extra });

const NORMAL_SEEDS: readonly MessageSeed[] = [
  m(
    "system",
    "system",
    ["all"],
    "system",
    "Plan set: Billing table migration. 2 groups (Schema, Rollout), 9 assignments."
  ),
  m(
    "lead",
    "lead",
    ["schema"],
    "brief",
    "Own the new `ledger_entries` table, foreign keys, and zero-downtime migration scripts on your own working copy.",
    { mentions: ["schema"] }
  ),
  m(
    "lead",
    "lead",
    ["api"],
    "brief",
    "Build dual-read billing endpoints behind the `ledger_v2` flag. Wait for @schema to confirm the primary-key layout.",
    { mentions: ["api", "schema"] }
  ),
  m(
    "lead",
    "lead",
    ["rollout"],
    "brief",
    "Draft the zero-downtime cutover sequence, webhook pause policy, and staging verification checklist.",
    { mentions: ["rollout"] }
  ),
  m(
    "lead",
    "lead",
    ["docs"],
    "brief",
    "Write the migration runbook and API deprecation notes for internal consumers.",
    { mentions: ["docs"] }
  ),
  m(
    "schema",
    "member",
    ["lead"],
    "note",
    "Starting from current `main` (`41557f1`). Reviewing `billing_invoices` and `billing_payments` indexes first.",
    { replyTo: 2 }
  ),
  m(
    "api",
    "member",
    ["schema"],
    "note",
    "Will `ledger_entries` keep UUID v7 as the primary key or switch to `(tenant_id, seq)`?",
    { mentions: ["schema"] }
  ),
  m(
    "rollout",
    "member",
    ["lead"],
    "note",
    "Reviewing nightly webhook schedules. Adding @qa-web and @metrics as helpers for visual checks and lag alerts.",
    { mentions: ["qa-web", "metrics"] }
  ),
  m(
    "docs",
    "member",
    ["lead"],
    "note",
    "Outline ready for `docs/billing-ledger-runbook.md`. Waiting on final feature-flag names from @rollout.",
    { mentions: ["rollout"] }
  ),
  m(
    "schema",
    "member",
    ["lead"],
    "note",
    "Added @backfill as helper to split historical 2024 to 2026 invoice chunking in parallel.",
    { mentions: ["backfill"] }
  ),
  m(
    "system",
    "system",
    ["all"],
    "system",
    "Model for backfill changed from Claude Sonnet 5.5 to GPT-6 Astra (effective next turn)."
  ),
  m(
    "schema",
    "member",
    ["api", "backfill", "lead"],
    "note",
    "Primary-key contract locked: `ledger_entries` uses `(tenant_id, id)` with UUID v7 `id` and a unique index on `(invoice_id, entry_kind)`. @api and @backfill can build against migration `20261209_01_ledger_entries.sql`.",
    { replyTo: 7, mentions: ["api", "backfill"] }
  ),
  m(
    "api",
    "member",
    ["schema"],
    "note",
    "Received #12. Updating `ListInvoices` and `GetPaymentTimeline` queries to support dual-read cursor tokens.",
    { replyTo: 12, cites: [12], mentions: ["schema"] }
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Starting chunked dry-run against staging snapshot using the key layout in #12.",
    { cites: [12], mentions: ["schema"] }
  ),
  m(
    "schema",
    "member",
    ["backfill"],
    "brief",
    "Run 1,000-row batches with 50ms pacing and verify zero digest drift against `billing_invoices`.",
    { mentions: ["backfill"] }
  ),
  m(
    "qa-web",
    "helper",
    ["rollout"],
    "note",
    "Captured baseline screenshots of Invoices table and Payment history before enabling dual-read.",
    { captureIdx: [0, 0] }
  ),
  m(
    "metrics",
    "helper",
    ["rollout"],
    "note",
    "Drafted replication lag alert rules (warning at 150ms, page at 250ms p95)."
  ),
  m(
    "rollout",
    "member",
    ["metrics"],
    "brief",
    "Wire the ledger replication lag panel and confirm staging scrape targets.",
    { mentions: ["metrics"] }
  ),
  m(
    "rollout",
    "member",
    ["qa-web"],
    "brief",
    "Capture Invoices table and Payment history across empty, loaded, and paginated states.",
    { mentions: ["qa-web"] }
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Chunks 1 to 6 completed cleanly (310k rows). Replication lag stayed below 22ms."
  ),
  m(
    "metrics",
    "helper",
    ["rollout", "backfill"],
    "note",
    "Attached replication lag chart after lowering batch size to 1,000 rows.",
    { captureIdx: [2, 0], mentions: ["rollout", "backfill"] }
  ),
  m(
    "qa-web",
    "helper",
    ["rollout", "api"],
    "note",
    "Invoices table dual-read matches legacy row order. Uploaded second pass capture.",
    { captureIdx: [0, 1], mentions: ["rollout", "api"] }
  ),
  m(
    "operator",
    "operator",
    ["Schema"],
    "note",
    "Keep foreign-key validation `NOT VALID` first so checkout writes never block.",
    { mentions: ["Schema"] }
  ),
  m(
    "schema",
    "member",
    ["operator", "lead"],
    "note",
    "Confirmed. Using `ADD CONSTRAINT ... NOT VALID` then `VALIDATE CONSTRAINT` in a separate step.",
    { replyTo: 23, mentions: ["operator", "lead"] }
  ),
  m(
    "api",
    "member",
    ["schema", "lead"],
    "blocked",
    "Blocked on @schema: `ledger_entries` needs a composite index on `(tenant_id, invoice_id, created_at DESC)` before the paginated endpoint clears the 20ms query budget from #12.",
    { cites: [12], mentions: ["schema", "lead"] }
  ),
  m(
    "schema",
    "member",
    ["api"],
    "note",
    "Adding `idx_ledger_entries_tenant_invoice_created` concurrently now. Will ping you once `EXPLAIN ANALYZE` passes on staging.",
    { replyTo: 25, mentions: ["api"] }
  ),
  m(
    "docs",
    "member",
    ["lead"],
    "done",
    "Migration runbook and deprecation notes finished (`swarm/7k2m9/docs`, 2 commits ahead, clean working copy).",
    { mentions: ["lead"] }
  ),
  m(
    "metrics",
    "helper",
    ["rollout", "lead"],
    "done",
    "Ledger replication lag alerts and Grafana panel JSON finished. Steady 18ms p95 observed.",
    { captureIdx: [2, 2], mentions: ["rollout", "lead"] }
  ),
  m(
    "lead",
    "lead",
    ["docs", "metrics"],
    "note",
    "Both assignments look solid. Standing by for final cutover check.",
    { mentions: ["docs", "metrics"] }
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Chunks 7 to 11 verified (740k rows). One malformed legacy tax row normalized via `COALESCE(tax_cents, 0)`."
  ),
  m(
    "qa-web",
    "helper",
    ["rollout"],
    "note",
    "Payment history settlement timestamps aligned to UTC. Captured updated view.",
    { captureIdx: [1, 1] }
  ),
  m(
    "rollout",
    "member",
    ["lead"],
    "note",
    "Drafted dual-write cutover steps. Two safe options for nightly partner webhooks during the 90-second switch."
  ),
  m(
    "system",
    "system",
    ["all"],
    "system",
    "Plan updated: Rollout group now tracks dual-write verification before traffic cutover."
  ),
  m(
    "schema",
    "member",
    ["backfill"],
    "note",
    "Good catch on null `tax_cents`. Added a `DEFAULT 0` guard to the migration.",
    { replyTo: 30, mentions: ["backfill"] }
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Chunks 12 to 14 running now (1.02M rows processed, 0 digest mismatches)."
  ),
  m(
    "qa-web",
    "helper",
    ["rollout"],
    "note",
    "Empty state and page 2 of Invoices table look crisp in both dark and light themes.",
    { captureIdx: [0, 2] }
  ),
  m(
    "api",
    "member",
    ["schema"],
    "note",
    "Prepared unit tests for cursor pagination; ready to run benchmark as soon as index lands from #26.",
    { cites: [26], mentions: ["schema"] }
  ),
  m(
    "rollout",
    "member",
    ["operator"],
    "note",
    "Opened a question in Overview: should we pause nightly partner webhooks during the 90s cutover window or queue them in the outbox?",
    { mentions: ["operator"] }
  ),
  m(
    "schema",
    "member",
    ["api", "lead"],
    "note",
    "Concurrent index creation at 78% on staging replica. Zero lock wait observed on `billing_invoices`."
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Chunk 14 of 20 at 65%. Replication lag stayed below 19ms on staging."
  ),
  m(
    "backfill",
    "helper",
    ["schema"],
    "note",
    "Estimated 8 minutes left for the remaining 2026 partitions. Zero digest drift so far."
  ),
  m(
    "lead",
    "lead",
    ["all"],
    "note",
    "Status summary: 4 of 9 assignments finished, @schema and @backfill moving steadily, waiting on @operator for the cutover webhook choice.",
    { mentions: ["schema", "backfill", "operator"] }
  ),
];

function seedToMessage(seed: MessageSeed, index: number, totalCount: number): SwarmMessage {
  const seq = index + 1;
  // Strictly monotonic timestamps (+65s per message, ending 2m30s before SWARM_NOW_ISO)
  // so numbers and times always rise together and consecutive runs stay within 5 minutes.
  const secondsAgo = (totalCount - seq) * 65 + 150;
  const cap = seed.captureIdx
    ? NORMAL_CAPTURE_SERIES[seed.captureIdx[0]]?.captures[seed.captureIdx[1]]
    : undefined;
  return {
    id: `msg-${seq}`,
    seq,
    time: isoAgo(0, secondsAgo),
    author: { name: seed.author, kind: seed.authorKind },
    recipients: seed.recipients,
    replyTo: seed.replyTo,
    kind: seed.kind,
    text: seed.text,
    mentions: seed.mentions ?? [],
    cites: seed.cites ?? [],
    captures: cap
      ? [
          {
            id: cap.id,
            seriesId: cap.seriesId,
            caption: cap.caption,
            src: cap.src,
            width: cap.width,
            height: cap.height,
            bytes: cap.bytes,
          },
        ]
      : undefined,
  };
}

/** Normal swarm: exactly 42 messages (`#1` to `#42`), `#12` is the primary-key contract anchor. */
export const NORMAL_MESSAGES: readonly SwarmMessage[] = NORMAL_SEEDS.map((seed, idx) =>
  seedToMessage(seed, idx, NORMAL_SEEDS.length)
);
