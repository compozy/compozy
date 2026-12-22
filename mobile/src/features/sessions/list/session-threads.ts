import {
  OFFLINE_COMPUTER_STATUS,
  mergeSessionPages,
  parseTimestamp,
  sessionAttentionGroup,
  type SessionAttentionGroupId,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type { SessionRef, SessionSummary } from "@/data/sessions";

import { needsYouLabel, sessionStatus, type SessionSignal } from "../session-status";
import { staleLabelOf, type ComputerSessions } from "./session-list-model";

/** One session of the list, with the computer that owns it. */
export interface ListedSession {
  /** Session IDs are only unique in one computer. */
  key: string;
  ref: SessionRef;
  session: SessionSummary;
  computerName: string;
  signal: SessionSignal;
  /** Status line of a computer that does not answer. The session is then its last known state. */
  staleLabel: string | null;
}

/** Names a session across computers. */
export const sessionKey = ({ computerId, sessionId }: SessionRef) => `${computerId}:${sessionId}`;

/** A child state that a folded thread must still show. */
export type ChildSignal = "attention" | "failed" | "running";

export interface SessionThread {
  root: ListedSession;
  /** Every descendant at one visual level, with the active ones first. */
  children: ListedSession[];
  childSignal: ChildSignal | null;
  /** A search or a filter found a child, so the thread opens to show it. */
  revealed: boolean;
}

export type SessionSectionId = "pinned" | SessionAttentionGroupId;

export interface SessionSection {
  id: SessionSectionId;
  title: string;
  count: number;
  threads: SessionThread[];
}

const SECTIONS: readonly SessionSectionId[] = ["pinned", "needs_you", "working", "recent"];

function sectionTitle(id: SessionSectionId, locale: Locale): string {
  switch (id) {
    case "pinned":
      return m.mobile_list_pinned({}, { locale });
    case "needs_you":
      return needsYouLabel(locale);
    case "working":
      return m.mobile_list_working({}, { locale });
    case "recent":
      return m.mobile_list_recent({}, { locale });
  }
}

const CHILD_SIGNAL_RANK: Record<ChildSignal, number> = { attention: 3, failed: 2, running: 1 };

/** Every loaded session of the computers, newest first. */
export function listedSessions(
  computers: readonly ComputerSessions[],
  now: Date,
  locale: Locale
): { rows: ListedSession[]; context: ReadonlySet<string> } {
  const staleLabels = new Map(
    computers.map(entry => [entry.computer.computer.id, staleLabelOf(entry, now, locale)])
  );
  const context = new Set<string>();
  const merged = mergeSessionPages(
    computers.map(entry => {
      const { id, name } = entry.computer.computer;
      const own = new Set(entry.sessions.map(session => session.id));
      const ancestors = (entry.ancestors ?? []).filter(session => !own.has(session.id));
      for (const session of ancestors) context.add(`${id}:${session.id}`);
      return {
        computer: { id, name, status: entry.live ? undefined : OFFLINE_COMPUTER_STATUS },
        sessions: [...entry.sessions, ...ancestors],
      };
    })
  );
  const rows = merged.map(({ session, computerId, computerName }) => ({
    key: `${computerId}:${session.id}`,
    ref: { computerId, workspaceId: session.workspace_id, sessionId: session.id },
    session,
    computerName,
    signal: sessionStatus(session, locale),
    staleLabel: staleLabels.get(computerId) ?? null,
  }));
  return { rows, context };
}

/**
 * The parent that a session nests under, as on the desktop. A fork is a new top-level session. A
 * continuation keeps the place of the session that it continues.
 */
export function listParentId(session: SessionSummary): string | null {
  const kind = session.lineage?.kind;
  const shown = session.tree_parent_session_id?.trim();
  if (shown) return shown;
  if (kind === "continue" || kind === "fork") return null;
  return session.lineage?.parent_session_id?.trim() || null;
}

function parentKeyOf({ ref, session }: ListedSession): string | null {
  const parent = listParentId(session);
  return parent ? sessionKey({ ...ref, sessionId: parent }) : null;
}

interface SessionTree {
  roots: ListedSession[];
  childrenOf: ReadonlyMap<string, ListedSession[]>;
}

/** Nests each session under its loaded parent. A missing parent or a cycle leaves a root. */
function sessionTree(rows: readonly ListedSession[]): SessionTree {
  const parents = new Map(rows.map(row => [row.key, parentKeyOf(row)]));
  const inCycle = (key: string): boolean => {
    const seen = new Set<string>();
    let current = parents.get(key) ?? null;
    while (current !== null && !seen.has(current)) {
      if (current === key) return true;
      seen.add(current);
      current = parents.get(current) ?? null;
    }
    return false;
  };
  const roots: ListedSession[] = [];
  const childrenOf = new Map<string, ListedSession[]>();
  for (const row of rows) {
    const parent = parents.get(row.key) ?? null;
    if (parent === null || !parents.has(parent) || inCycle(row.key)) {
      roots.push(row);
      continue;
    }
    const siblings = childrenOf.get(parent);
    if (siblings) siblings.push(row);
    else childrenOf.set(parent, [row]);
  }
  return { roots, childrenOf };
}

/** Every descendant, depth first. Deep chains stay at one visual level on a narrow screen. */
function descendants(row: ListedSession, childrenOf: SessionTree["childrenOf"]): ListedSession[] {
  return (childrenOf.get(row.key) ?? []).flatMap(child => [
    child,
    ...descendants(child, childrenOf),
  ]);
}

/** The matching descendants with the rows between them and the root. */
function matchingBranch(
  row: ListedSession,
  childrenOf: SessionTree["childrenOf"],
  matches: (row: ListedSession) => boolean
): ListedSession[] {
  return (childrenOf.get(row.key) ?? []).flatMap(child => {
    const below = matchingBranch(child, childrenOf, matches);
    return below.length > 0 || matches(child) ? [child, ...below] : [];
  });
}

function childSignalOf({ signal, staleLabel }: ListedSession): ChildSignal | null {
  if (staleLabel !== null) return null;
  const { glyph } = signal;
  return glyph === "attention" || glyph === "failed" || glyph === "running" ? glyph : null;
}

function strongestSignal(children: readonly ListedSession[]): ChildSignal | null {
  let strongest: ChildSignal | null = null;
  for (const child of children) {
    const signal = childSignalOf(child);
    if (!signal) continue;
    if (!strongest || CHILD_SIGNAL_RANK[signal] > CHILD_SIGNAL_RANK[strongest]) strongest = signal;
  }
  return strongest;
}

/** Active work first, so "Show more" never hides it. Each part keeps its order. */
function activeFirst(children: readonly ListedSession[]): ListedSession[] {
  return [
    ...children.filter(child => childSignalOf(child) !== null),
    ...children.filter(child => childSignalOf(child) === null),
  ];
}

const groupOf = ({ session }: ListedSession) => sessionAttentionGroup(session);

/** A thread goes where its most urgent session belongs. A pinned thread keeps its place. */
function sectionOf({ root, children }: SessionThread): SessionSectionId {
  if (root.session.pinned_at) return "pinned";
  const asks = (row: ListedSession) =>
    groupOf(row) === "needs_you" && row.signal.glyph === "attention";
  if (groupOf(root) === "needs_you" || children.some(asks)) return "needs_you";
  const works = (row: ListedSession) => groupOf(row) === "working";
  return works(root) || children.some(works) ? "working" : "recent";
}

const latestActivity = ({ root, children }: SessionThread) =>
  Math.max(...[root, ...children].map(({ session }) => parseTimestamp(session.updated_at)));

/** Groups the sessions into threads and sections. `matches` keeps only what a search found. */
export function sessionSections(
  { rows, context }: ReturnType<typeof listedSessions>,
  matches: ((row: ListedSession) => boolean) | null,
  locale: Locale
): SessionSection[] {
  const { roots, childrenOf } = sessionTree(rows);
  const buckets = new Map<SessionSectionId, SessionThread[]>();
  for (const root of roots) {
    const rootMatches = matches === null || matches(root);
    const found = rootMatches
      ? descendants(root, childrenOf)
      : matchingBranch(root, childrenOf, matches);
    // A parent that only gives context leaves with its last child.
    if (found.length === 0 && (!rootMatches || context.has(root.key))) continue;
    const thread: SessionThread = {
      root,
      children: activeFirst(found),
      childSignal: strongestSignal(found),
      revealed: !rootMatches,
    };
    const section = sectionOf(thread);
    const bucket = buckets.get(section);
    if (bucket) bucket.push(thread);
    else buckets.set(section, [thread]);
  }
  return SECTIONS.flatMap(id => {
    const threads = buckets.get(id);
    if (!threads) return [];
    threads.sort((left, right) => latestActivity(right) - latestActivity(left));
    return [{ id, title: sectionTitle(id, locale), count: sectionCount(id, threads), threads }];
  });
}

/** "Working 3" counts the sessions that work, not the finished children that show with them. */
function sectionCount(id: SessionSectionId, threads: readonly SessionThread[]): number {
  if (id === "pinned") return threads.length;
  return threads
    .flatMap(({ root, children }) => [root, ...children])
    .filter(row => groupOf(row) === id).length;
}
