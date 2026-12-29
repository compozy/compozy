import { type Locale, getLocale } from "@compozy/i18n";
import { normalizeComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sessionBadgeSignal } from "./session-badge";
import { getUntitledSessionTitle } from "./session-display-title";
import { parseTimestampNanos } from "./session-labels-query-model";
import type { SessionListSort } from "./session-list-preferences";

export interface SessionThreadSortInput {
  owner: SessionPayload;
  ownerId?: string;
  computerId?: string;
  profileId?: string;
  sourceKey?: string;
}

/**
 * Shared thread sort key matching the Go daemon's label-page non-label orderings
 * (`internal/store/globaldb/session_label_page.go`, `internal/session/catalog_page_order.go`):
 * - `attention`: attention band ASC (`0=needs-you`, `1=finished`, `2=none`),
 *   `COALESCE(attention_changed_at, updated_at)` DESC, `updated_at` DESC, `created_at` DESC,
 *   `ownerId` DESC, then `(computerId, profileId)` ASC.
 * - `last_activity` (and `manual` fallback): `COALESCE(label_last_activity_at, activity/health last_activity_at, updated_at)`
 *   DESC, `updated_at` DESC, `created_at` DESC, `ownerId` DESC, then `(computerId, profileId)` ASC.
 * - `name`: Unicode-lowercased catalog display title ASC, `created_at` DESC, `ownerId` DESC,
 *   then `(computerId, profileId)` ASC.
 * - `created`: `created_at` DESC, `ownerId` DESC, then `(computerId, profileId)` ASC.
 */
export interface SessionThreadSortKey {
  band: number;
  title: string;
  primaryAt: bigint;
  secondaryAt: bigint;
  createdAt: bigint;
  ownerId: string;
  computerId: string;
  profileId: string;
}

function compareBigIntDesc(left: bigint, right: bigint): number {
  return left === right ? 0 : right > left ? 1 : -1;
}

/** Compares two strings in Unicode code-point (UTF-8 / SQLite BINARY) order. */
export function compareCodePointsAsc(left: string, right: string): number {
  let i = 0;
  let j = 0;
  while (i < left.length && j < right.length) {
    const a = left.codePointAt(i)!;
    const b = right.codePointAt(j)!;
    if (a !== b) return a < b ? -1 : 1;
    i += a > 0xffff ? 2 : 1;
    j += b > 0xffff ? 2 : 1;
  }
  return left.length - right.length;
}

function firstTimestampNanos(...values: Array<string | null | undefined>): bigint {
  for (const value of values) {
    const trimmed = value?.trim();
    if (!trimmed) continue;
    const nanos = parseTimestampNanos(trimmed);
    if (nanos !== 0n) return nanos;
  }
  return 0n;
}

/** Mirrors `session.ClassForBadge` / `sessionCatalogAttentionRankExpression` (0, 1, 2). */
export function sessionCatalogAttentionBand(
  session: Pick<SessionPayload, "badge">,
  locale: Locale
): 0 | 1 | 2 {
  const { attention } = sessionBadgeSignal(session.badge, undefined, locale);
  if (attention === "needs-you") return 0;
  if (attention === "finished") return 1;
  return 2;
}

/** Mirrors `sessionCatalogDisplayTitle` + `compozy_unicode_lower` on the Go daemon. */
export function sessionCatalogSortTitle(
  session: Pick<SessionPayload, "id" | "name" | "agent_name">
): string {
  const name = session.name?.trim() ?? "";
  const agentName = session.agent_name?.trim() ?? "";
  const title =
    name && name !== session.id && name !== agentName
      ? name
      : getUntitledSessionTitle({}, { locale: "en" });
  return title.toLowerCase();
}

function resolveThreadSourceIdentity(input: SessionThreadSortInput): {
  computerId: string;
  profileId: string;
} {
  if (input.computerId !== undefined && input.profileId !== undefined) {
    return {
      computerId: normalizeComputerId(input.computerId),
      profileId: input.profileId.trim(),
    };
  }
  if (input.sourceKey !== undefined) {
    const sep = input.sourceKey.indexOf("\u0000");
    if (sep !== -1) {
      return {
        computerId: normalizeComputerId(input.sourceKey.slice(0, sep)),
        profileId: input.sourceKey.slice(sep + 1).trim(),
      };
    }
    return {
      computerId: normalizeComputerId(input.computerId ?? input.sourceKey),
      profileId: (
        input.profileId ??
        input.owner.profile_id ??
        input.owner.profile_name ??
        ""
      ).trim(),
    };
  }
  return {
    computerId: normalizeComputerId(input.computerId ?? input.owner.computerId ?? ""),
    profileId: (input.profileId ?? input.owner.profile_id ?? input.owner.profile_name ?? "").trim(),
  };
}

export function sessionThreadSortKey(
  input: SessionThreadSortInput,
  sort: SessionListSort,
  locale: Locale
): SessionThreadSortKey {
  const { owner } = input;
  const order = owner.catalogOrder;
  const updatedAt = order?.updatedAt ?? owner.updated_at;
  const ownerId = (input.ownerId ?? owner.label_root_id ?? owner.id).trim();
  const { computerId, profileId } = resolveThreadSourceIdentity(input);
  const createdAt = parseTimestampNanos(owner.created_at);

  if (sort === "created") {
    return {
      band: 0,
      title: "",
      primaryAt: 0n,
      secondaryAt: 0n,
      createdAt,
      ownerId,
      computerId,
      profileId,
    };
  }
  if (sort === "name") {
    return {
      band: 0,
      title: sessionCatalogSortTitle(owner),
      primaryAt: 0n,
      secondaryAt: 0n,
      createdAt,
      ownerId,
      computerId,
      profileId,
    };
  }
  if (sort === "attention") {
    return {
      band: sessionCatalogAttentionBand(owner, locale),
      title: "",
      primaryAt: firstTimestampNanos(owner.attention_changed_at, updatedAt),
      secondaryAt: parseTimestampNanos(updatedAt),
      createdAt,
      ownerId,
      computerId,
      profileId,
    };
  }
  return {
    band: 0,
    title: "",
    primaryAt: firstTimestampNanos(
      owner.label_last_activity_at,
      order ? order.activityAt : owner.activity?.last_activity_at,
      order ? order.healthAt : owner.health?.last_activity_at,
      updatedAt
    ),
    secondaryAt: parseTimestampNanos(updatedAt),
    createdAt,
    ownerId,
    computerId,
    profileId,
  };
}

export function compareSessionThreadSortKeys(
  left: SessionThreadSortKey,
  right: SessionThreadSortKey
): number {
  return (
    left.band - right.band ||
    compareCodePointsAsc(left.title, right.title) ||
    compareBigIntDesc(left.primaryAt, right.primaryAt) ||
    compareBigIntDesc(left.secondaryAt, right.secondaryAt) ||
    compareBigIntDesc(left.createdAt, right.createdAt) ||
    compareCodePointsAsc(right.ownerId, left.ownerId) ||
    compareCodePointsAsc(left.computerId, right.computerId) ||
    compareCodePointsAsc(left.profileId, right.profileId)
  );
}

export function compareSessionThreadUnits(
  left: SessionThreadSortInput,
  right: SessionThreadSortInput,
  sort: SessionListSort,
  locale: Locale = getLocale()
): number {
  return compareSessionThreadSortKeys(
    sessionThreadSortKey(left, sort, locale),
    sessionThreadSortKey(right, sort, locale)
  );
}
