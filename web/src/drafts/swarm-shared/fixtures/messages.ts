/**
 * Message fixtures for S8 (Messages tab) and cross-links across lanes:
 * 42 normal messages (re-exported from `./messages-normal.ts`), 298 volume messages
 * with fixed anchor `#12` and 32 KiB `#284`, held-while-paused messages, and not-woken results.
 */
import type { SwarmMessage, SwarmMessageAuthorKind, SwarmMessageKind } from "../model";
import { NORMAL_MESSAGES } from "./messages-normal";
import { isoAgo } from "./time";

export { NORMAL_MESSAGES } from "./messages-normal";

const LONG_SECTION = [
  "### Ledger partition audit: batch verification",
  "",
  "Every invoice row in partitions `p2024_q1` through `p2026_q4` was compared against the legacy `billing_invoices` table using SHA-256 row digests. Foreign keys on `ledger_entries.invoice_id` now use `NOT VALID` followed by concurrent validation so no write lock blocks checkout traffic.",
  "",
  "```sql",
  "ALTER TABLE ledger_entries",
  "  ADD CONSTRAINT ledger_entries_invoice_fk",
  "  FOREIGN KEY (invoice_id) REFERENCES billing_invoices(id)",
  "  NOT VALID;",
  "ALTER TABLE ledger_entries VALIDATE CONSTRAINT ledger_entries_invoice_fk;",
  "```",
  "",
  "- Checksum parity across 1,482,910 rows: **0 mismatches**, 0 orphaned credit notes.",
  "- Index build time on staging replica: 41.2s with `maintenance_work_mem = '512MB'`.",
  "- Dual-write trigger overhead measured at p95: +1.4ms per invoice creation.",
  "",
].join("\n");

/** Deterministic 32 KiB Markdown message for S8 `long-message` clamp/expand testing. */
export function makeLongMessage(targetBytes = 32 * 1024): string {
  const header =
    "Full ledger migration audit report across all 14 invoice partitions (see #12 for the primary-key contract).\n\n";
  const chunks: string[] = [header];
  let size = header.length;
  let part = 1;
  while (size < targetBytes) {
    const block = `#### Partition ${String(part).padStart(2, "0")}\n\n${LONG_SECTION}\n`;
    chunks.push(block);
    size += block.length;
    part += 1;
  }
  return chunks.join("").slice(0, Math.max(targetBytes, 32_768));
}

export const LONG_MESSAGE_TEXT = makeLongMessage(32 * 1024);

/**
 * Repeating templates for generated volume messages (`#43..#298`).
 * Invariant: never interpolate `#${seq}` (a message may only cite strictly earlier numbers);
 * use plain batch/step counts (`seq - 42`) and earlier anchors such as `#12`.
 */
const VOLUME_TEMPLATES: readonly {
  author: string;
  authorKind: SwarmMessageAuthorKind;
  recipients: readonly string[];
  kind: SwarmMessageKind;
  text: (seq: number) => string;
  mentions?: readonly string[];
  cites?: readonly number[];
}[] = [
  {
    author: "schema",
    authorKind: "member",
    recipients: ["backfill", "api"],
    kind: "note",
    text: seq => `Partition batch ${seq - 42} cleared checksum validation against #12 contract.`,
    cites: [12],
    mentions: ["backfill"],
  },
  {
    author: "backfill",
    authorKind: "helper",
    recipients: ["schema"],
    kind: "note",
    text: seq =>
      `Batch window ${seq - 42}: processed 25,000 rows in 1.8s with replication lag at 17ms.`,
    mentions: ["schema"],
  },
  {
    author: "api",
    authorKind: "member",
    recipients: ["rollout"],
    kind: "note",
    text: seq =>
      `Dual-read canary probe ${seq - 42} returned identical payload digests across v1 and v2.`,
    mentions: ["rollout"],
  },
  {
    author: "qa-web",
    authorKind: "helper",
    recipients: ["rollout"],
    kind: "note",
    text: seq =>
      `Snapshot pass ${seq - 42} confirmed zero layout shift across dark and light themes.`,
    mentions: ["rollout"],
  },
  {
    author: "rollout",
    authorKind: "member",
    recipients: ["lead"],
    kind: "done",
    text: seq => `Sub-checklist ${seq - 42} verified on staging replica; no lock contention found.`,
    mentions: ["lead"],
  },
  {
    author: "metrics",
    authorKind: "helper",
    recipients: ["rollout"],
    kind: "note",
    text: seq => `Telemetry check ${seq - 42}: p99 query latency steady at 14.2ms.`,
  },
  {
    author: "system",
    authorKind: "system",
    recipients: ["all"],
    kind: "system",
    text: seq => `Retired helper batch ${seq - 42} after landing commits on lead branch.`,
  },
  {
    author: "api",
    authorKind: "member",
    recipients: ["operator", "lead"],
    kind: "error",
    text: seq =>
      `Transient deadlock retry observed in dry-run ${seq - 42}; query succeeded on attempt 2.`,
    mentions: ["operator", "lead"],
  },
];

function buildVolumeMessages(total = 298): SwarmMessage[] {
  // Single strictly monotonic clock inside the 3h 14m (194m) volume swarm lifetime:
  // #1 lands at 188m 36s ago (13:21:24Z, after startedAt 13:16:00Z), +38s per message,
  // #298 lands at 30s ago (16:29:30Z). Every message stays on Dec 9 ("Today").
  const volumeIso = (seq: number) => isoAgo(0, (total - seq) * 38 + 30);

  const list: SwarmMessage[] = NORMAL_MESSAGES.slice(0, 40).map(msg => ({
    ...msg,
    time: volumeIso(msg.seq),
    text:
      msg.seq === 1
        ? "Plan set: Billing table migration. 4 groups (Schema, Backfill, Endpoints, Rollout), 80 assignments."
        : msg.text,
  }));

  list.push(
    {
      id: "msg-41",
      seq: 41,
      time: volumeIso(41),
      author: { name: "schema", kind: "member" },
      recipients: ["lead", "rollout"],
      kind: "note",
      text: "Completed first 18 partition verification batches across Schema and Backfill groups.",
      mentions: ["lead", "rollout"],
      cites: [],
    },
    {
      id: "msg-42",
      seq: 42,
      time: volumeIso(42),
      author: { name: "lead", kind: "lead" },
      recipients: ["all"],
      kind: "note",
      text: "Checkpoint: 32 of 80 assignments finished across 4 groups; retiring completed helper sessions.",
      mentions: [],
      cites: [],
    }
  );

  for (let seq = list.length + 1; seq <= total; seq++) {
    const time = volumeIso(seq);
    if (seq === 284) {
      list.push({
        id: "msg-284",
        seq: 284,
        time,
        author: { name: "schema", kind: "member" },
        recipients: ["lead", "api", "operator"],
        replyTo: 12,
        kind: "note",
        text: LONG_MESSAGE_TEXT,
        mentions: ["lead", "api", "operator"],
        cites: [12],
      });
      continue;
    }
    if (seq === 291) {
      list.push({
        id: "msg-291",
        seq: 291,
        time,
        author: { name: "rollout", kind: "member" },
        recipients: ["operator", "lead"],
        replyTo: 12,
        kind: "note",
        text: "Ready for final staging cutover after reviewing the schema contract in #12 and the audit in #284.",
        mentions: ["operator", "lead"],
        cites: [12, 284],
      });
      continue;
    }
    const tpl = VOLUME_TEMPLATES[(seq - 43) % VOLUME_TEMPLATES.length]!;
    list.push({
      id: `msg-${seq}`,
      seq,
      time,
      author: { name: tpl.author, kind: tpl.authorKind },
      recipients: tpl.recipients,
      kind: tpl.kind,
      text: tpl.text(seq),
      mentions: tpl.mentions ?? [],
      cites: tpl.cites ?? [],
      replyTo: seq % 19 === 0 ? 12 : undefined,
    });
  }
  return list;
}

/** Volume swarm: 298 messages (`#1` to `#298`), `#12` anchor, `#284` 32 KiB, unread from `#291` (8 unread). */
export const VOLUME_MESSAGES: readonly SwarmMessage[] = buildVolumeMessages(298);
export const VOLUME_UNREAD_FROM = 291;

/**
 * Messages fixture for S8 `paused`: pause status lives only in the header state word and
 * composer note (no redundant pause system message or per-message held/delivered banners).
 */
export const PAUSED_MESSAGES: readonly SwarmMessage[] = [
  ...NORMAL_MESSAGES.slice(0, 40),
  {
    id: "msg-41",
    seq: 41,
    time: isoAgo(3, 20),
    author: { name: "operator", kind: "operator" },
    recipients: ["backfill"],
    kind: "note",
    text: "Cap batch concurrency at 2 parallel shards before resuming.",
    mentions: ["backfill"],
    cites: [],
  },
  {
    id: "msg-42",
    seq: 42,
    time: isoAgo(0, 40),
    author: { name: "operator", kind: "operator" },
    recipients: ["rollout", "schema"],
    kind: "note",
    text: "Queue nightly partner webhooks during the 90s cutover window.",
    mentions: ["rollout", "schema"],
    cites: [],
  },
];

/** Messages fixture for S8 `finished`: ends on lead's final completion summary. */
export const FINISHED_MESSAGES: readonly SwarmMessage[] = [
  ...NORMAL_MESSAGES,
  {
    id: "msg-43",
    seq: 43,
    time: isoAgo(2, 0),
    author: { name: "lead", kind: "lead" },
    recipients: ["all"],
    kind: "done",
    text: "Final summary: all 9 of 9 assignments finished and landed on `feat/billing-ledger`. Every live member retired cleanly.",
    mentions: [],
    cites: [],
  },
];

/** Messages fixture for S8 `not-woken`: send result notes `"api was not woken: stopped by you"`. */
export const NOT_WOKEN_MESSAGES: readonly SwarmMessage[] = [
  ...NORMAL_MESSAGES,
  {
    id: "msg-43",
    seq: 43,
    time: isoAgo(0, 20),
    author: { name: "operator", kind: "operator" },
    recipients: ["schema", "api"],
    kind: "note",
    text: "Re-run the dual-read cursor benchmark against the new index.",
    mentions: ["schema", "api"],
    cites: [25],
    wakeResult: {
      woken: ["schema"],
      notWoken: [{ name: "api", reason: "stopped" }],
    },
  },
];

/** Formats a single `not_woken` reason into plain UI copy. */
export function formatNotWokenReason(name: string, reason: string): string {
  switch (reason) {
    case "stopped":
      return `${name} was not woken: stopped by you`;
    case "retired":
      return `${name} was not woken: retired`;
    case "paused":
      return `${name} wake held: swarm is paused`;
    case "wake_limit":
      return `${name} was not woken: per-message wake limit reached`;
    case "message_hop_limit":
      return `${name} was not woken: wake loop limit reached`;
    case "message_rate_limited":
      return `${name} was not woken: rate limited`;
    case "lost":
      return `${name} wake was not delivered`;
    default:
      return `${name} was not woken`;
  }
}
