import { OFFLINE_COMPUTER_STATUS, mergeSessionPages } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";

import type { SessionRef, SessionSummary } from "@/data/sessions";

import type { SessionSignal } from "../session-status";
import { agentSummary, rowSignal, type AgentRowSummary } from "./session-agent-rows";
import { rowLabels, sharedLabelOrder, type SessionRowLabel } from "./session-label-groups";
import { staleLabelOf, type ComputerSessions } from "./session-list-model";
import { sortedChildren, sortedThreads, type ThreadOrder } from "./session-order";

/** One session of the list, with the computer that owns it. */
export interface ListedSession {
  /** Session IDs are only unique in one computer. */
  key: string;
  ref: SessionRef;
  session: SessionSummary;
  computerName: string;
  /** The labels of the thread. The computer keeps them on its top session. */
  labels: readonly SessionRowLabel[];
  signal: SessionSignal;
  /** The state of the always-on agent, when this is its main session. */
  agent: AgentRowSummary | null;
  /** Status line of a computer that does not answer. The session is then its last known state. */
  staleLabel: string | null;
}

/** Names a session across computers. */
export const sessionKey = ({ computerId, sessionId }: SessionRef) => `${computerId}:${sessionId}`;

/** A child state that a folded thread must still show. */
export type ChildSignal = "attention" | "failed" | "running";

export interface SessionThread {
  root: ListedSession;
  /** Every descendant at one visual level. */
  children: ListedSession[];
  childSignal: ChildSignal | null;
  /**
   * The words are in a child, or the root is there only for a child that the filter finds. The thread
   * then opens. A filter that also keeps the root leaves the thread folded behind its count.
   */
  revealed: boolean;
}

/** What a search and a filter keep. */
export interface SessionMatch {
  /** The filter and the words find the session. */
  finds(row: ListedSession): boolean;
  /** The filter alone keeps the session, so it shows under a parent that the words find. */
  keeps(row: ListedSession): boolean;
  /** The words are in the session itself, not only in what its whole thread shares. */
  names(row: ListedSession): boolean;
}

const CHILD_SIGNAL_RANK: Record<ChildSignal, number> = { attention: 3, failed: 2, running: 1 };

/** Every loaded session of the computers. */
export function listedSessions(
  computers: readonly ComputerSessions[],
  now: Date,
  locale: Locale
): { rows: ListedSession[]; context: ReadonlySet<string> } {
  const staleLabels = new Map(
    computers.map(entry => [entry.computer.computer.id, staleLabelOf(entry, now, locale)])
  );
  const inSharedOrder = sharedLabelOrder(computers, locale);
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
  const entries = new Map(computers.map(entry => [entry.computer.computer.id, entry]));
  const sessions = new Map(
    merged.map(({ session, computerId }) => [`${computerId}:${session.id}`, session])
  );
  const rows = merged.map(({ session, computerId, computerName }): ListedSession => {
    const agent = agentSummary(session, now, locale);
    const top = topSession(session, id => sessions.get(`${computerId}:${id}`));
    return {
      key: `${computerId}:${session.id}`,
      ref: { computerId, workspaceId: session.workspace_id, sessionId: session.id },
      session,
      computerName,
      labels: inSharedOrder(rowLabels(top.session_labels, entries.get(computerId) ?? {})),
      signal: rowSignal(session, agent, locale),
      agent,
      staleLabel: staleLabels.get(computerId) ?? null,
    };
  });
  return { rows, context };
}

/**
 * The parent that a session nests under, as on the desktop. A fork is a new top-level session. A
 * continuation keeps the place of the session that it continues.
 */
export function listParentId(session: SessionSummary): string | null {
  return session.tree_parent_session_id?.trim() || hierarchyParentId(session);
}

/** The parent that started a session. A fork and a continuation only name where they come from. */
export function hierarchyParentId({ lineage }: SessionSummary): string | null {
  if (lineage?.kind === "continue" || lineage?.kind === "fork") return null;
  return lineage?.parent_session_id?.trim() || null;
}

/** The top session of a thread. A parent that is not loaded ends the way up. */
function topSession(
  session: SessionSummary,
  find: (id: string) => SessionSummary | undefined
): SessionSummary {
  const owner = session.label_root_id && find(session.label_root_id);
  if (owner) return owner;
  const seen = new Set<string>();
  let top = session;
  while (!seen.has(top.id)) {
    seen.add(top.id);
    const parent = listParentId(top);
    const next = parent ? find(parent) : undefined;
    if (!next) return top;
    top = next;
  }
  return session;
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

/** The state of a session that a fold must not hide. Null when nothing happens in it. */
export function activeSignal({ signal, staleLabel }: ListedSession): ChildSignal | null {
  if (staleLabel !== null) return null;
  const { glyph } = signal;
  return glyph === "attention" || glyph === "failed" || glyph === "running" ? glyph : null;
}

export function strongestSignal(rows: readonly ListedSession[]): ChildSignal | null {
  let strongest: ChildSignal | null = null;
  for (const row of rows) {
    const signal = activeSignal(row);
    if (!signal) continue;
    if (!strongest || CHILD_SIGNAL_RANK[signal] > CHILD_SIGNAL_RANK[strongest]) strongest = signal;
  }
  return strongest;
}

/**
 * Nests the sessions in threads, in the chosen order. `match` keeps only what a search or a filter
 * found.
 */
export function sessionThreads(
  { rows, context }: ReturnType<typeof listedSessions>,
  match: SessionMatch | null,
  order: ThreadOrder
): SessionThread[] {
  const { roots, childrenOf } = sessionTree(sortedChildren(rows, order));
  const threads = roots.flatMap((root): SessionThread[] => {
    const rootMatches = match === null || match.finds(root);
    const children = match
      ? matchingBranch(root, childrenOf, rootMatches ? match.keeps : match.finds)
      : descendants(root, childrenOf);
    // A parent that only gives context leaves with its last child.
    if (children.length === 0 && (!rootMatches || context.has(root.key))) return [];
    const revealed = match !== null && (!rootMatches || children.some(match.names));
    return [{ root, children, childSignal: strongestSignal(children), revealed }];
  });
  return sortedThreads(threads, order);
}

/** The always-on agents that the match finds, each on a row of its own, without its sessions. */
export function agentThreads(
  { rows, context }: ReturnType<typeof listedSessions>,
  match: SessionMatch | null,
  order: ThreadOrder
): SessionThread[] {
  const agents = rows.filter(
    row =>
      row.agent !== null &&
      !row.agent.archived &&
      !row.session.later &&
      !context.has(row.key) &&
      (match === null || match.finds(row))
  );
  return sortedThreads(
    agents.map(root => ({ root, children: [], childSignal: null, revealed: false })),
    order
  );
}
