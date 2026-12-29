import { type Locale } from "@compozy/i18n";
import { getSessionDisplayTitle } from "./session-display-title";
import { sessionBadgeSignal } from "./session-badge";
import { parseTimestampNanos } from "./session-labels-query-model";
import type { SessionListSort } from "./session-list-preferences";
import type { SessionPayload } from "../types";
import { type TogetherMergedRow } from "./session-list-together";

function attentionRank(session: SessionPayload, locale: Locale): number {
  const signal = sessionBadgeSignal(session.badge, undefined, locale);
  if (signal.attention === "needs-you") return 0;
  if (signal.state === "failed") return 1;
  if (signal.state === "running") return 2;
  return 3;
}

function compareBigIntDesc(left: bigint, right: bigint): number {
  return left === right ? 0 : right > left ? 1 : -1;
}

/** The fields one row sorts by under the window sort, read once per row. */
export interface TogetherSortKey {
  rank: number;
  created: bigint;
  title: string;
  updated: bigint;
  computerId: string;
  sessionId: string;
}

// Orders titles as `localeCompare(other, undefined, { sensitivity: "base" })` does.
const titleCollator = {
  en: new Intl.Collator("en", { sensitivity: "base" }),
  "pt-BR": new Intl.Collator("pt-BR", { sensitivity: "base" }),
};

export function togetherSortKey(
  row: Pick<TogetherMergedRow, "session" | "computerId">,
  sort: SessionListSort,
  locale: Locale
): TogetherSortKey {
  return {
    rank: sort === "attention" ? attentionRank(row.session, locale) : 0,
    created: sort === "created" ? parseTimestampNanos(row.session.created_at) : 0n,
    title: sort === "name" ? getSessionDisplayTitle(row.session, undefined, locale) : "",
    updated: parseTimestampNanos(row.session.catalogOrder?.updatedAt ?? row.session.updated_at),
    computerId: row.computerId,
    sessionId: row.session.id,
  };
}

export function compareTogetherKeys(
  left: TogetherSortKey,
  right: TogetherSortKey,
  locale: Locale
): number {
  return (
    left.rank - right.rank ||
    compareBigIntDesc(left.created, right.created) ||
    (left.title !== right.title && titleCollator[locale].compare(left.title, right.title)) ||
    compareBigIntDesc(left.updated, right.updated) ||
    left.computerId.localeCompare(right.computerId) ||
    left.sessionId.localeCompare(right.sessionId)
  );
}
