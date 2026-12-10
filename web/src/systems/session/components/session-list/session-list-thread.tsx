import { memo } from "react";

import { TreeBranch, TreeBranchNode } from "@compozy/ui";

import type { SessionRowSelection } from "../../hooks/use-session-selection";

import { useAnnotatedGroupSummary } from "../../hooks/use-annotated-group-summary";
import {
  annotatedThreadBranches,
  foldsByDefault as branchFoldsByDefault,
  sessionBranchFolded,
} from "../../lib/session-annotated-fold";
import {
  childSessionSignalState,
  isOrphanedSubagentSession,
  isSubagentSession,
} from "../../lib/session-hierarchy";
import { hasRunningDescendant } from "../../lib/session-running";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import { sessionSubagentCounts } from "../../lib/session-subagent-summary";
import {
  sessionThreadSegment,
  type SessionThreadBranchChange,
  type SessionThreadSegment,
} from "../../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../../types";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { ProfileOwner, ProfileOwnerLabel } from "@/systems/profiles";
import type { SessionDescendantsEscalation } from "../session-badge-mark";
import { SessionListBranch } from "./session-list-branch";
import { SessionListChildBranch } from "./session-list-child-branch";
import { SessionListBranchToggle, SessionListGroupSummary } from "./session-list-branch-toggle";
import { SessionListRow, type SessionListRowProps } from "./session-list-row";
import { SessionListSubagentBranch } from "./session-list-subagent-branch";
import type { SessionSubagentFolds, SessionThreadFoldSet } from "../../lib/session-sidebar-scope";

/** Folder, order, and drag wiring a row carries (folder and order verbs on roots only). */
export type SessionThreadRootLayout = Pick<
  SessionListRowProps,
  "layoutMenu" | "drag" | "dropEdge" | "dragging"
>;

export interface SessionListThreadProps {
  session: SessionPayload;
  /** The root row's owner tag, supplied only in aggregate mode. */
  owner?: ProfileOwner;
  /** Resolves each child row's owner. Absent in a scoped list. */
  ownerOf?: (session: ProfileOwnerLabel) => ProfileOwner;
  childSessions: readonly SessionPayload[];
  currentSessionId?: string;
  /** The root's child sessions are folded away. */
  collapsed: boolean;
  /** A child row carries `annotation.fold`: each row nests its own descendants (US-018). */
  foldsByDefault?: boolean;
  /** An active search matched a child row: nested branches show it too. */
  revealed?: boolean;
  /** The list's child-session folds, which the nested branches of an annotated thread read. */
  threadFolds?: SessionThreadFoldSet;
  /** Sessions whose subagent list is open. */
  subagentThreads: SessionSubagentFolds;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  selection?: SessionRowSelection;
  sessionActions: SessionLifecycleActionHandlers;
  showActions?: boolean;
  testIdPrefix: string;
  /** Each row's folder, order, and drag wiring, root and children alike. */
  layoutFor?: (session: SessionPayload) => SessionThreadRootLayout | undefined;
}

/** A folded annotated branch lifts only what must not hide: a row that needs you, then a failure. */
function branchEscalation(rows: readonly SessionPayload[]): SessionDescendantsEscalation | null {
  const signal = childSessionSignalState(rows);
  return signal === "attention" || signal === "failed" ? signal : null;
}

/** Without the list's folds, an annotated branch keeps its default fold. */
const NO_FOLDS: SessionThreadFoldSet = { has: () => false };

/**
 * One provenance thread: the root session row and its branch — the child
 * sessions or the subagents, one list at a time — each row hanging off the
 * root's rail by a tree elbow. A folded branch keeps the most urgent child
 * state on its toggle so an escalation never hides behind the fold.
 */
function SessionListThreadView({
  session,
  owner,
  ownerOf,
  childSessions,
  currentSessionId,
  collapsed,
  foldsByDefault = false,
  revealed: searchRevealed = false,
  threadFolds,
  subagentThreads,
  onThreadBranchChange,
  onSelectSession,
  selection,
  sessionActions,
  showActions,
  testIdPrefix,
  layoutFor,
}: SessionListThreadProps) {
  // A revealed subagent session is not a plain child: it adds no toggle count and
  // never folds away while the operator is viewing it (nav VC-02). In the archive and a filtered
  // list, subagent rows are the list's own rows: they fold with the thread, but the viewed one.
  const foldsSubagents = threadFolds?.foldsSubagents === true;
  const isRevealed = (child: SessionPayload) =>
    isSubagentSession(child) && (!foldsSubagents || sessionRowKeyFor(child) === currentSessionId);
  const foldable = childSessions.filter(child => !isRevealed(child));
  const revealed = childSessions.filter(isRevealed);
  // A child's listed parent is the root or another row of this thread.
  const parentArchived = (child: SessionPayload) => {
    const parentId = child.lineage?.parent_session_id;
    const parent =
      parentId === session.id ? session : childSessions.find(other => other.id === parentId);
    return parent !== undefined && parent.archived_at !== null;
  };
  // An annotated thread nests each row's descendants under it: a helper under its member.
  const branches = foldsByDefault ? annotatedThreadBranches(foldable) : null;
  const topRows = branches?.top ?? foldable;
  const nestedCollapsed = (childKey: string, below: readonly SessionPayload[]) =>
    below.length === 0 ||
    sessionBranchFolded(threadFolds ?? NO_FOLDS, childKey, {
      foldsByDefault: branchFoldsByDefault(below),
      revealed: searchRevealed,
    });
  const childRowView = (
    child: SessionPayload,
    trailing: React.ReactNode,
    marks?: Pick<SessionListRowProps, "descendantsRunning" | "descendantsEscalation">
  ) => {
    const childOwner = ownerOf?.(child);
    return (
      <SessionListRow
        {...layoutFor?.(child)}
        {...marks}
        session={child}
        // A child in its root's profile repeats nothing; only a different owner is tagged.
        owner={childOwner && childOwner.id !== owner?.id ? childOwner : undefined}
        inheritsProject={(child.workspace_id ?? "") === (session.workspace_id ?? "")}
        parentArchived={parentArchived(child)}
        current={sessionRowKeyFor(child) === currentSessionId}
        onSelect={() => onSelectSession(child)}
        selection={selection}
        sessionActions={sessionActions}
        showActions={showActions}
        testIdPrefix={testIdPrefix}
        trailing={trailing}
      />
    );
  };
  const branch = (
    <SessionListBranchRow
      selection={selection}
      session={session}
      childSessions={topRows}
      selectedIds={selection?.selectedIds}
      collapsed={collapsed}
      subagentThreads={subagentThreads}
      onThreadBranchChange={onThreadBranchChange}
      currentSessionId={currentSessionId}
      onSelectSession={onSelectSession}
      testIdPrefix={testIdPrefix}
      row={trailing => (
        <SessionListRow
          {...layoutFor?.(session)}
          session={session}
          // Context rules make a subagent a root only when its ancestry was deleted.
          orphanedSubagent={isOrphanedSubagentSession(session)}
          // Running work anywhere below shows in the root's own mark column (#1926). Only the
          // root aggregates: the thread is one nesting level, every descendant a row beneath it,
          // and a child row lifts for its own live subagents (the row view's default).
          descendantsRunning={hasRunningDescendant(session, childSessions)}
          owner={owner}
          current={sessionRowKeyFor(session) === currentSessionId}
          onSelect={() => onSelectSession(session)}
          selection={selection}
          sessionActions={sessionActions}
          showActions={showActions}
          testIdPrefix={testIdPrefix}
          trailing={trailing}
        />
      )}
      childRow={child => {
        const childKey = sessionRowKeyFor(child);
        const below = branches?.nested.get(childKey) ?? [];
        return (
          <TreeBranchNode key={childKey}>
            <SessionListBranchRow
              selection={selection}
              session={child}
              childSessions={below}
              collapsed={nestedCollapsed(childKey, below)}
              subagentThreads={subagentThreads}
              onThreadBranchChange={onThreadBranchChange}
              currentSessionId={currentSessionId}
              onSelectSession={onSelectSession}
              testIdPrefix={testIdPrefix}
              nested
              row={trailing =>
                childRowView(child, trailing, {
                  descendantsRunning: hasRunningDescendant(child, below),
                  descendantsEscalation: nestedCollapsed(childKey, below)
                    ? branchEscalation(below)
                    : null,
                })
              }
              childRow={nestedChild => (
                <TreeBranchNode key={sessionRowKeyFor(nestedChild)}>
                  <SessionListBranchRow
                    selection={selection}
                    session={nestedChild}
                    childSessions={[]}
                    collapsed
                    subagentThreads={subagentThreads}
                    onThreadBranchChange={onThreadBranchChange}
                    currentSessionId={currentSessionId}
                    onSelectSession={onSelectSession}
                    testIdPrefix={testIdPrefix}
                    row={trailing => childRowView(nestedChild, trailing)}
                  />
                </TreeBranchNode>
              )}
            />
          </TreeBranchNode>
        );
      }}
    />
  );
  if (childSessions.length === 0 && sessionSubagentCounts(session) === null) return branch;

  return (
    <div data-testid={`${testIdPrefix}-thread-${session.id}`}>
      {branch}
      {/* The viewed subagent sits outside the fold: folding the branch never hides it. */}
      {revealed.length > 0 ? (
        <TreeBranch>
          {revealed.map(child => (
            <TreeBranchNode key={sessionRowKeyFor(child)}>
              <SessionListBranchRow
                selection={selection}
                session={child}
                childSessions={[]}
                collapsed
                subagentThreads={subagentThreads}
                onThreadBranchChange={onThreadBranchChange}
                currentSessionId={currentSessionId}
                onSelectSession={onSelectSession}
                testIdPrefix={testIdPrefix}
                row={trailing => (
                  <SessionListRow
                    {...layoutFor?.(child)}
                    session={child}
                    inheritsProject={(child.workspace_id ?? "") === (session.workspace_id ?? "")}
                    parentArchived={parentArchived(child)}
                    current={sessionRowKeyFor(child) === currentSessionId}
                    onSelect={() => onSelectSession(child)}
                    selection={selection}
                    sessionActions={sessionActions}
                    showActions={showActions}
                    testIdPrefix={testIdPrefix}
                    trailing={trailing}
                  />
                )}
              />
            </TreeBranchNode>
          ))}
        </TreeBranch>
      ) : null}
    </div>
  );
}

/**
 * Toggling one branch must not re-render its siblings: a thread renders again
 * only when its own rows, flags, or wiring change. The open-subagent set is
 * shared by the list, so only its members inside this thread count.
 */
export const SessionListThread = memo(SessionListThreadView, (prev, next) => {
  const keys = new Set([...Object.keys(prev), ...Object.keys(next)]);
  for (const key of keys as Set<keyof SessionListThreadProps>) {
    if (key === "subagentThreads" || key === "owner" || key === "threadFolds") continue;
    if (prev[key] !== next[key]) return false;
  }
  return (
    sameOwner(prev.owner, next.owner) &&
    [next.session, ...next.childSessions].every(row => {
      const rowKey = sessionRowKeyFor(row);
      return (
        sameThreadFold(prev.threadFolds, next.threadFolds, rowKey) &&
        prev.subagentThreads.has(rowKey) === next.subagentThreads.has(rowKey) &&
        prev.subagentThreads.whenChildless?.has(rowKey) ===
          next.subagentThreads.whenChildless?.has(rowKey)
      );
    })
  );
});

// The list builds its fold set per render; only the answers for this thread's rows count.
function sameThreadFold(
  a: SessionThreadFoldSet | undefined,
  b: SessionThreadFoldSet | undefined,
  rowKey: string
): boolean {
  if (a === b) return true;
  return (
    a?.has(rowKey) === b?.has(rowKey) &&
    a?.hasFoldedByDefault?.(rowKey) === b?.hasFoldedByDefault?.(rowKey)
  );
}

// Aggregate lists resolve a fresh owner object per render; equal fields are the same tag.
function sameOwner(a: ProfileOwner | undefined, b: ProfileOwner | undefined): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return (
    a.id === b.id &&
    a.name === b.name &&
    a.color === b.color &&
    a.icon === b.icon &&
    a.emoji === b.emoji &&
    a.archived === b.archived
  );
}

/**
 * A session row with its branch toggle and the fold beneath it. A root row
 * may unfold child sessions or subagents; a child row only its subagents.
 */
function SessionListBranchRow({
  session,
  childSessions,
  collapsed,
  subagentThreads,
  onThreadBranchChange,
  currentSessionId,
  onSelectSession,
  testIdPrefix,
  row,
  childRow,
  selectedIds,
  selection,
  nested = false,
}: {
  session: SessionPayload;
  childSessions: readonly SessionPayload[];
  selectedIds?: ReadonlySet<string>;
  /** The list's bulk selection, which delegated subagent rows join. */
  selection?: SessionRowSelection;
  collapsed: boolean;
  subagentThreads: SessionSubagentFolds;
  onThreadBranchChange: SessionThreadBranchChange;
  currentSessionId: string | undefined;
  onSelectSession: (session: SessionListTarget) => void;
  testIdPrefix: string;
  row: (trailing: React.ReactNode) => React.ReactNode;
  childRow?: (child: SessionPayload) => React.ReactNode;
  /** An annotated member's helpers: the toggle is the "+N" chip (US-018). */
  nested?: boolean;
}) {
  const rowKey = sessionRowKeyFor(session);
  const subagentCounts = sessionSubagentCounts(session);
  const summary = useAnnotatedGroupSummary(session);
  const segment = sessionThreadSegment({
    hasChildren: childSessions.length > 0,
    hasSubagents: subagentCounts !== null,
    collapsed,
    subagentsOpen:
      subagentThreads.has(rowKey) ||
      (childSessions.length === 0 && subagentThreads.whenChildless?.has(rowKey) === true),
  });
  if (childSessions.length === 0 && subagentCounts === null) {
    return row(
      summary ? (
        <SessionListGroupSummary session={session} summary={summary} testIdPrefix={testIdPrefix} />
      ) : undefined
    );
  }

  const branchId = `${testIdPrefix}-branch-${session.id}`;
  const list = (shown: SessionThreadSegment) =>
    shown === "children" ? (
      <SessionListChildBranch
        sessionId={session.id}
        childSessions={childSessions}
        currentSessionId={currentSessionId}
        selectedIds={selectedIds}
        childRow={child => childRow?.(child)}
        testIdPrefix={testIdPrefix}
      />
    ) : (
      <TreeBranch>
        <SessionListSubagentBranch
          workspaceId={session.workspace_id ?? ""}
          workspace={session.workspace_id}
          profile={session.profile_name}
          sessionId={session.id}
          computerId={session.computerId}
          total={subagentCounts?.total ?? 0}
          currentSessionId={currentSessionId}
          onSelectSession={onSelectSession}
          testIdPrefix={testIdPrefix}
          selection={selection}
          parentArchived={Boolean(session.archived_at)}
        />
      </TreeBranch>
    );

  return (
    <>
      {row(
        <SessionListBranchToggle
          session={session}
          childCount={childSessions.length}
          childSignal={
            segment !== "children" && childSessions.length > 0
              ? childSessionSignalState(childSessions)
              : null
          }
          subagentCounts={subagentCounts}
          summary={summary}
          nested={nested && childSessions.length > 0}
          segment={segment}
          onChange={next => onThreadBranchChange(rowKey, next)}
          branchId={branchId}
          testIdPrefix={testIdPrefix}
        />
      )}
      <div id={branchId}>
        <SessionListBranch segment={segment} render={list} />
      </div>
    </>
  );
}
