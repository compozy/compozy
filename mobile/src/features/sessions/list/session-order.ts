import { parseTimestamp, resolveSessionTitle } from "@compozy/client-core";

import type { SessionSort } from "@/data/sessions";

import { untitledSession } from "../session-status";
import type { SessionRowLabel } from "./session-label-groups";
import type { ListedSession, SessionThread } from "./session-threads";

export interface ThreadOrder {
  sort: SessionSort;
  /** Key of the label group that sorts the threads, in the place of `sort`. */
  labelSort: string | null;
}

/** What a thread sorts by. The fields follow each other in this order. */
interface OrderKey {
  /** The lowest comes first. */
  rank: number;
  name: string;
  /** The latest comes first. */
  at: number;
  created: number;
  sessionId: string;
  computerId: string;
}

const NEEDS_YOU: ReadonlySet<string> = new Set([
  "waiting-for-auth",
  "waiting-for-input",
  "failed",
  "needs-attention",
]);

/** The three ranks of the computer: the session needs the user, it finished, or neither. */
function attentionRank({ session }: ListedSession): number {
  if (NEEDS_YOU.has(session.badge)) return 0;
  return session.badge === "done" ? 1 : 2;
}

const ARCHIVED = 1e6;
const NO_LABEL = 2e6;

/** The place of the first label in the group. Archived labels go last, before the threads without one. */
function labelRank(labels: readonly SessionRowLabel[], group: string): number {
  const ranks = labels
    .filter(label => label.group === group)
    .map(label => (label.archived ? ARCHIVED : 0) + label.position);
  return Math.min(NO_LABEL, ...ranks);
}

/** The computer sorts by the English title, in lower case and by code point. */
const sortName = ({ session }: ListedSession) =>
  (resolveSessionTitle(session) ?? untitledSession("en")).toLowerCase();

const updatedAt = ({ session }: ListedSession) => parseTimestamp(session.updated_at);

const attentionAt = ({ session }: ListedSession) =>
  parseTimestamp(session.attention_changed_at ?? session.updated_at);

/**
 * The key of a thread, or of one child. The name and the creation belong to the top session alone,
 * so a new message or a new child never moves the thread in these orders. Activity and attention
 * count from any session of the thread.
 */
function orderKey(
  root: ListedSession,
  children: readonly ListedSession[],
  { sort, labelSort }: ThreadOrder
): OrderKey {
  const key: OrderKey = {
    rank: 0,
    name: "",
    at: 0,
    created: parseTimestamp(root.session.created_at),
    sessionId: root.session.id,
    computerId: root.ref.computerId,
  };
  if (labelSort !== null) return { ...key, rank: labelRank(root.labels, labelSort) };
  const rows = [root, ...children];
  switch (sort) {
    case "created":
      return key;
    case "name":
      return { ...key, name: sortName(root) };
    case "last_activity":
      return { ...key, at: Math.max(...rows.map(updatedAt)) };
    case "attention": {
      const rank = Math.min(...rows.map(attentionRank));
      const urgent = rows.filter(row => attentionRank(row) === rank);
      return { ...key, rank, at: Math.max(...urgent.map(attentionAt)) };
    }
  }
}

const ascending = (left: string, right: string) => (left === right ? 0 : left < right ? -1 : 1);

/** The order of the computer, which also joins the pages of two computers. */
function compareKeys(left: OrderKey, right: OrderKey): number {
  return (
    left.rank - right.rank ||
    ascending(left.name, right.name) ||
    right.at - left.at ||
    right.created - left.created ||
    ascending(right.sessionId, left.sessionId) ||
    ascending(left.computerId, right.computerId)
  );
}

function sortedBy<Item>(items: readonly Item[], keyOf: (item: Item) => OrderKey): Item[] {
  return items
    .map(item => ({ item, key: keyOf(item) }))
    .sort((left, right) => compareKeys(left.key, right.key))
    .map(({ item }) => item);
}

export const sortedThreads = (threads: readonly SessionThread[], order: ThreadOrder) =>
  sortedBy(threads, ({ root, children }) => orderKey(root, children, order));

/** The sessions as children of a thread. The labels are equal in a thread, so they sort nothing. */
export const sortedChildren = (rows: readonly ListedSession[], { sort }: ThreadOrder) =>
  sortedBy(rows, row => orderKey(row, [], { sort, labelSort: null }));
