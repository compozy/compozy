import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import type { SessionLabelSortKey } from "./session-labels-types";

const RFC3339_TIMESTAMP_RE =
  /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})$/i;

/** Parses an RFC3339/ISO-8601 timestamp into exact UTC nanoseconds matching `internal/store/timestamp.go`. */
export function parseTimestampNanos(value: string | null | undefined): bigint {
  const trimmed = value?.trim();
  if (!trimmed) return 0n;
  const m = RFC3339_TIMESTAMP_RE.exec(trimmed);
  if (!m) {
    const ms = Date.parse(trimmed);
    return Number.isNaN(ms) ? 0n : BigInt(ms) * 1_000_000n;
  }
  const y = Number(m[1]),
    mo = Number(m[2]),
    d = Number(m[3]);
  const h = Number(m[4]),
    mi = Number(m[5]),
    s = Number(m[6]);
  if (mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || s > 59) return 0n;
  const baseMs = Date.UTC(y, mo - 1, d, h, mi, s);
  const check = new Date(baseMs);
  if (
    Number.isNaN(baseMs) ||
    check.getUTCFullYear() !== y ||
    check.getUTCMonth() !== mo - 1 ||
    check.getUTCDate() !== d
  )
    return 0n;
  const off = m[8] ?? "Z";
  let offsetMs = 0;
  if (off !== "Z" && off !== "z") {
    const oh = Number(off.slice(1, 3)),
      om = Number(off.slice(4, 6));
    if (oh > 23 || om > 59) return 0n;
    offsetMs = (off[0] === "-" ? -1 : 1) * (oh * 60 + om) * 60_000;
  }
  return (
    BigInt(Math.trunc((baseMs - offsetMs) / 1000)) * 1_000_000_000n +
    BigInt((m[7] ?? "").slice(0, 9).padEnd(9, "0"))
  );
}

function compareCodePointOrder(left: string, right: string): number {
  return left < right ? -1 : left > right ? 1 : 0;
}

/**
 * Translates a unit's `label_sort_key` into a comparable common rank across computers (`ADR-002`).
 * Classes: 0 = active value, 1 = archived value, 2 = missing value.
 */
export interface CommonLabelSortTuple {
  valueClass: 0 | 1 | 2;
  commonRank: number;
  archivedSourceOrder: number;
  archivedPosition: number;
  archivedValueId: string;
  createdAtMs: number;
  createdAtNanos: bigint;
  rootId: string;
  computerId: string;
  profileId: string;
}

export function buildCommonLabelRankMap(
  facet: SharedLabelFacet | undefined,
  sourceOrder: readonly string[]
): Map<string, { commonRank: number; sourceIndex: number }> {
  const map = new Map<string, { commonRank: number; sourceIndex: number }>();
  if (!facet) return map;
  const sourceIndexOf = new Map(sourceOrder.map((key, index) => [key, index]));
  let activeRank = 0;
  for (const choice of facet.options) {
    if (choice.archived) continue;
    for (const [sk, entry] of choice.bySource) {
      map.set(`${sk}\u0000${entry.label.id}`, {
        commonRank: activeRank,
        sourceIndex: sourceIndexOf.get(sk) ?? Number.MAX_SAFE_INTEGER,
      });
    }
    activeRank++;
  }
  return map;
}

export function commonLabelSortTuple(input: {
  sortKey: SessionLabelSortKey | null | undefined;
  session: SessionPayload;
  computerId: ComputerId;
  profileId: string;
  rankMap: ReadonlyMap<string, { commonRank: number; sourceIndex: number }>;
  sourceIndex: number;
}): CommonLabelSortTuple {
  const cid = normalizeComputerId(input.computerId);
  const sk = sourceCatalogKey(cid, input.profileId);
  const key = input.sortKey;
  const rootId = key?.root_id || input.session.label_root_id || input.session.id;
  const createdIso = key?.created_at || input.session.created_at;
  const createdAtNanos = parseTimestampNanos(createdIso);
  const createdAtMs = Number(createdAtNanos / 1_000_000n);

  if (!key || key.value_id === null) {
    return {
      valueClass: 2,
      commonRank: Number.MAX_SAFE_INTEGER,
      archivedSourceOrder: Number.MAX_SAFE_INTEGER,
      archivedPosition: Number.MAX_SAFE_INTEGER,
      archivedValueId: "",
      createdAtMs,
      createdAtNanos,
      rootId,
      computerId: cid,
      profileId: input.profileId,
    };
  }
  if (key.archived) {
    return {
      valueClass: 1,
      commonRank: Number.MAX_SAFE_INTEGER,
      archivedSourceOrder: input.sourceIndex,
      archivedPosition: key.position ?? Number.MAX_SAFE_INTEGER,
      archivedValueId: key.value_id,
      createdAtMs,
      createdAtNanos,
      rootId,
      computerId: cid,
      profileId: input.profileId,
    };
  }
  const resolved = input.rankMap.get(`${sk}\u0000${key.value_id}`);
  return {
    valueClass: 0,
    commonRank: resolved?.commonRank ?? key.position ?? Number.MAX_SAFE_INTEGER,
    archivedSourceOrder: 0,
    archivedPosition: 0,
    archivedValueId: "",
    createdAtMs,
    createdAtNanos,
    rootId,
    computerId: cid,
    profileId: input.profileId,
  };
}

export function compareCommonLabelSortTuples(
  left: CommonLabelSortTuple,
  right: CommonLabelSortTuple
): number {
  return (
    left.valueClass - right.valueClass ||
    left.commonRank - right.commonRank ||
    left.archivedSourceOrder - right.archivedSourceOrder ||
    left.archivedPosition - right.archivedPosition ||
    compareCodePointOrder(left.archivedValueId, right.archivedValueId) ||
    (left.createdAtNanos === right.createdAtNanos
      ? 0
      : right.createdAtNanos > left.createdAtNanos
        ? 1
        : -1) ||
    compareCodePointOrder(right.rootId, left.rootId) ||
    compareCodePointOrder(left.computerId, right.computerId) ||
    compareCodePointOrder(left.profileId, right.profileId)
  );
}
