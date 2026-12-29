import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId } from "@/lib/computer-scope";
import type { SessionPayload } from "../types";
import { sessionDescendantsOptions } from "./query-options";
import { readCurrentSessions } from "./session-batch";
import { isSubagentSession } from "./session-hierarchy";
import { sessionsRunningProcesses } from "./session-processes";
import { sessionComputerOf, sessionRowKeyFor, withSessionsComputer } from "./session-row-ref";
import { sessionQueryEntry } from "./session-query-policy";

export type SessionTreeAction = "archive" | "delete";

export function isLiveChild(child: Pick<SessionPayload, "archived_at" | "state">) {
  return !child.archived_at && child.state !== "stopped";
}

/** Each target's child sessions, recursively, as the daemon reports them. */
export type SessionTrees = ReadonlyMap<string, readonly SessionPayload[]>;

export class SessionTreeReadError extends Error {}

/** The child sessions a confirmation offers to include, and the answer so far. */
export interface SessionChildrenChoice {
  count: number;
  included: boolean;
  /** Running processes the choice adds to the targets' own while included. */
  includedProcessCount: number;
  /** The count may be stale: a yes waits for the read to settle. */
  pending: boolean;
  /** Present once that read failed, so the wait has a way out. */
  onRetryRead?: () => void;
  onIncludedChange: (included: boolean) => void;
}

export interface SessionChildrenScope {
  /** Children the choice decides on, without targets or repeats. */
  members: readonly SessionPayload[];
  /** Everything a yes reaches, subagents below a member included, for its process count. */
  reached: readonly SessionPayload[];
  /** A selected target another selected target's tree already includes, to its root target. */
  coveredBy: ReadonlyMap<string, string>;
}

/**
 * What an include-children answer changes. Subagents always follow an archived
 * parent and an archived child has nothing left to archive, so neither is a
 * choice there; delete leaves both behind unless asked.
 */
export function sessionChildrenScope(
  action: SessionTreeAction | "stop",
  targets: readonly Pick<SessionPayload, "id" | "computerId">[],
  trees: SessionTrees
): SessionChildrenScope {
  const targetKeys = new Set(targets.map(target => sessionRowKeyFor(target)));
  const members = new Map<string, SessionPayload>();
  const reached = new Map<string, SessionPayload>();
  const covered = new Set<string>();
  for (const target of targets) {
    const targetKey = sessionRowKeyFor(target);
    for (const child of trees.get(targetKey) ?? []) {
      const childKey = sessionRowKeyFor(child);
      if (targetKeys.has(childKey)) {
        covered.add(childKey);
        continue;
      }
      if (action === "stop") {
        if (isLiveChild(child)) members.set(childKey, child);
        continue;
      }
      if (action === "delete" || !child.archived_at) reached.set(childKey, child);
      if (action === "delete" || !(isSubagentSession(child) || child.archived_at)) {
        members.set(childKey, child);
      }
    }
  }
  const coveredBy = new Map<string, string>();
  for (const target of targets) {
    const targetKey = sessionRowKeyFor(target);
    if (covered.has(targetKey)) continue;
    for (const child of trees.get(targetKey) ?? []) {
      const childKey = sessionRowKeyFor(child);
      if (covered.has(childKey)) coveredBy.set(childKey, targetKey);
    }
  }
  return { members: [...members.values()], reached: [...reached.values()], coveredBy };
}

/** Targets whose tree another target includes run last, so their root can cover them. */
export function sessionTreeBatchOrder<T extends Pick<SessionPayload, "id" | "computerId">>(
  targets: readonly T[],
  coveredBy: ReadonlyMap<string, string>
): T[] {
  return [
    ...targets.filter(target => !coveredBy.has(sessionRowKeyFor(target))),
    ...targets.filter(target => coveredBy.has(sessionRowKeyFor(target))),
  ];
}

/** Each root's tree or its read error: a partial map would read as "no children". */
export async function readSessionTrees(
  queryClient: QueryClient,
  sessions: readonly SessionPayload[]
) {
  const reads = await Promise.allSettled(
    sessions.map(async session => {
      const computerId = sessionComputerOf(session);
      const options = isRemoteComputerId(computerId)
        ? sessionDescendantsOptions(session, computerId)
        : sessionDescendantsOptions(session);
      // An already-running read may predate the click; let it settle before refreshing.
      const existing = sessionQueryEntry(queryClient, options.queryKey);
      if (existing?.state.fetchStatus === "fetching") await existing.promise?.catch(() => {});
      const descendants = await queryClient.fetchQuery({ ...options, staleTime: 0 });
      return isRemoteComputerId(computerId)
        ? withSessionsComputer(descendants, computerId)
        : descendants;
    })
  );
  const trees = new Map<string, readonly SessionPayload[]>();
  const errors = new Map<string, unknown>();
  reads.forEach((read, index) => {
    const key = sessionRowKeyFor(sessions[index]!);
    if (read.status === "fulfilled") trees.set(key, read.value);
    else errors.set(key, read.reason);
  });
  return { trees, errors };
}

/**
 * Read fresh targets and their trees. A root whose tree cannot be
 * read joins the read errors, so it fails on its own without its children going unasked.
 */
export async function readSessionChoiceTargets(
  queryClient: QueryClient,
  sessions: readonly SessionPayload[]
) {
  const current = await readCurrentSessions(queryClient, sessions);
  const { trees, errors } = await readSessionTrees(queryClient, current.sessions);
  if (sessions.length === 1 && errors.size > 0) {
    throw new SessionTreeReadError(
      m.session_list_couldnt_read_child_sessions({}, { locale: getLocale() }),
      {
        cause: errors.values().next().value,
      }
    );
  }
  return {
    current: {
      sessions: current.sessions.filter(session => !errors.has(sessionRowKeyFor(session))),
      errors: new Map([...current.errors, ...errors]),
    },
    trees,
  };
}

/**
 * The children this archive took. The daemon re-reads the tree, so a child that left it since
 * stays active; one already archived was not this request's. An unreadable child counts as
 * archived: the archive succeeded, and a stale window is the worse outcome.
 */
export async function readArchivedDescendants(
  queryClient: QueryClient,
  descendants: readonly SessionPayload[]
): Promise<SessionPayload[]> {
  const candidates = descendants.filter(child => !child.archived_at);
  if (candidates.length === 0) return [];
  const { sessions } = await readCurrentSessions(queryClient, candidates, true);
  const stayed = new Set<string>();
  for (const child of sessions) if (!child.archived_at) stayed.add(sessionRowKeyFor(child));
  return candidates.filter(child => !stayed.has(sessionRowKeyFor(child)));
}

export function sessionChildrenChoice(
  scope: SessionChildrenScope,
  included: boolean,
  onIncludedChange: (included: boolean) => void,
  read: { pending: boolean; onRetry?: () => void } = { pending: false }
): SessionChildrenChoice | undefined {
  if (scope.members.length === 0 && !read.pending && !read.onRetry) return undefined;
  return {
    count: scope.members.length,
    included,
    includedProcessCount: included ? sessionsRunningProcesses(scope.reached) : 0,
    pending: read.pending,
    ...(read.onRetry ? { onRetryRead: read.onRetry } : {}),
    onIncludedChange,
  };
}

export function childSessionCountLabel(count: number, locale: Locale): string {
  return m.session_list_count_child_unit(
    {
      count,
      unit:
        count === 1
          ? m.session_list_child_one({}, { locale })
          : m.session_list_child_many({}, { locale }),
    },
    { locale }
  );
}

/** The batch position and skip rule a tree opt-in adds to archive and delete. */
export function sessionBatchCoverage(
  action: string,
  sessions: readonly SessionPayload[],
  trees?: SessionTrees
): ReadonlyMap<string, string> {
  return trees && (action === "archive" || action === "delete")
    ? sessionChildrenScope(action, sessions, trees).coveredBy
    : new Map<string, string>();
}

/** COPY.md: the include-children confirmation when nothing else needs an answer. */
export function sessionArchiveChildrenCopy(sessions: number, children: number, locale: Locale) {
  const label = childSessionCountLabel(children, locale);
  return sessions === 1
    ? {
        title: m.session_list_archive_this_session({}, { locale }),
        description: m.session_list_this_session_has_label({ label }, { locale }),
        confirmLabel: m.session_list_archive_session({}, { locale }),
      }
    : {
        title: m.session_list_archive_sessions_sessions({ sessions }, { locale }),
        description: m.session_list_these_sessions_have_label({ label }, { locale }),
        confirmLabel: m.session_list_archive_sessions_sessions_2({ sessions }, { locale }),
      };
}
