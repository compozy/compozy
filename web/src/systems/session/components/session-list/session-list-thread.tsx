import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { memo } from "react";

import { TreeBranch, TreeBranchNode } from "@compozy/ui";

import type { SessionRowSelection } from "../../hooks/use-session-selection";

import { useAnnotatedGroupSummary } from "../../hooks/use-annotated-group-summary";
import { useSessionThreadInView } from "../../hooks/use-session-departures";
import {
  annotatedThreadBranches,
  type AnnotatedGroupSummary,
  foldsByDefault as branchFoldsByDefault,
  sessionBranchFolded,
} from "../../lib/session-annotated-fold";
import {
  childSessionSignalState,
  childSessionSummary,
  isOrphanedSubagentSession,
  isRemoteSubagentSession,
} from "../../lib/session-hierarchy";
import { subagentStaysOpen } from "../../lib/session-list-threads";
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
import type { SessionDescendantsEscalation } from "../../types";
import { SESSION_BRANCH_FRAME, SESSION_BRANCH_NODE_FRAME } from "./session-list-row-frame";
import { SessionListBranch } from "./session-list-branch";
import { SessionListChildBranch } from "./session-list-child-branch";
import { SessionListBranchToggle, SessionListGroupSummary } from "./session-list-branch-toggle";
import { SessionListRemoteSubagentRow } from "./session-list-remote-subagent-row";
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
  /** The expanded `Needs you` tab shows child rows of this thread: the root stays a thread. */
  childrenInNeedsYou?: boolean;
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
function branchEscalation(
  rows: readonly SessionPayload[],
  locale: Locale
): SessionDescendantsEscalation | null {
  const signal = childSessionSignalState(rows, locale);
  return signal === "attention" || signal === "failed" ? signal : null;
}

/** Whether a child's listed parent, the root or another row of its thread, is archived. */
function parentArchived(
  root: SessionPayload,
  childSessions: readonly SessionPayload[],
  child: SessionPayload
): boolean {
  const parentId = child.lineage?.parent_session_id;
  const parent = parentId === root.id ? root : childSessions.find(other => other.id === parentId);
  return parent !== undefined && parent.archived_at !== null;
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
  childSessions: listedChildren,
  childrenInNeedsYou = false,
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
  const locale = useLocale();

  const childSessions = useSessionThreadInView(session, listedChildren);
  if (childSessions === null) return null;

  // A revealed subagent session is not a plain child: it adds no toggle count and sits outside
  // the fold, by the same rule the visible order and the keyboard read.
  const folds = threadFolds ?? NO_FOLDS;
  const foldable = childSessions.filter(child => !subagentStaysOpen(child, folds));
  const revealed = childSessions.filter(child => subagentStaysOpen(child, folds));
  const shownRowKeys = new Set(revealed.map(child => sessionRowKeyFor(child)));
  // An annotated thread nests each row's descendants under it: a helper under its member.
  const branches = foldsByDefault ? annotatedThreadBranches(foldable) : null;
  const topRows = branches?.top ?? foldable;
  const nestedCollapsed = (child: SessionPayload, below: readonly SessionPayload[]) =>
    below.length === 0 ||
    sessionBranchFolded(folds, sessionRowKeyFor(child), {
      foldsByDefault: branchFoldsByDefault(below),
      revealed: searchRevealed,
      context: child.listContext === true,
    });
  const childRowView = (
    child: SessionPayload,
    controls: RowControls,
    group: AnnotatedGroupSummary | null,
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
        parentArchived={parentArchived(session, childSessions, child)}
        current={sessionRowKeyFor(child) === currentSessionId}
        onSelect={() => onSelectSession(child)}
        selection={selection}
        sessionActions={sessionActions}
        showActions={showActions}
        testIdPrefix={testIdPrefix}
        group={group}
        {...controls}
      />
    );
  };
  // A remote subagent that leads its thread has no parent row above it, so it names the parent.
  const RootRow = isRemoteSubagentSession(session) ? SessionListRemoteSubagentRow : SessionListRow;
  const branch = (
    <SessionListBranchRow
      shownRowKeys={shownRowKeys}
      selection={selection}
      session={session}
      childSessions={topRows}
      collapsed={collapsed}
      subagentThreads={subagentThreads}
      onThreadBranchChange={onThreadBranchChange}
      currentSessionId={currentSessionId}
      onSelectSession={onSelectSession}
      testIdPrefix={testIdPrefix}
      row={(controls, group) => (
        <RootRow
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
          group={group}
          {...controls}
        />
      )}
      childRow={child => {
        const childKey = sessionRowKeyFor(child);
        const below = branches?.nested.get(childKey) ?? [];
        return (
          <TreeBranchNode className={SESSION_BRANCH_NODE_FRAME} key={childKey}>
            <SessionListBranchRow
              shownRowKeys={shownRowKeys}
              selection={selection}
              session={child}
              childSessions={below}
              collapsed={nestedCollapsed(child, below)}
              subagentThreads={subagentThreads}
              onThreadBranchChange={onThreadBranchChange}
              currentSessionId={currentSessionId}
              onSelectSession={onSelectSession}
              testIdPrefix={testIdPrefix}
              nested
              row={(controls, group) =>
                childRowView(child, controls, group, {
                  descendantsRunning: hasRunningDescendant(child, below),
                  descendantsEscalation: nestedCollapsed(child, below)
                    ? branchEscalation(below, locale)
                    : null,
                })
              }
              childRow={nestedChild => (
                <TreeBranchNode
                  className={SESSION_BRANCH_NODE_FRAME}
                  key={sessionRowKeyFor(nestedChild)}
                >
                  <SessionListBranchRow
                    shownRowKeys={shownRowKeys}
                    selection={selection}
                    session={nestedChild}
                    childSessions={[]}
                    collapsed
                    subagentThreads={subagentThreads}
                    onThreadBranchChange={onThreadBranchChange}
                    currentSessionId={currentSessionId}
                    onSelectSession={onSelectSession}
                    testIdPrefix={testIdPrefix}
                    row={(controls, group) => childRowView(nestedChild, controls, group)}
                  />
                </TreeBranchNode>
              )}
            />
          </TreeBranchNode>
        );
      }}
    />
  );
  // A root whose children all moved to the `Needs you` tab is still a thread with a rollup.
  if (
    childSessions.length === 0 &&
    !childrenInNeedsYou &&
    sessionSubagentCounts(session) === null
  ) {
    return branch;
  }

  return (
    <div data-testid={`${testIdPrefix}-thread-${session.id}`}>
      {branch}
      {/* The viewed subagent sits outside the fold: folding the branch never hides it. */}
      {revealed.length > 0 ? (
        <TreeBranch className={SESSION_BRANCH_FRAME}>
          {revealed.map(child => (
            <TreeBranchNode className={SESSION_BRANCH_NODE_FRAME} key={sessionRowKeyFor(child)}>
              <SessionListBranchRow
                shownRowKeys={shownRowKeys}
                selection={selection}
                session={child}
                childSessions={[]}
                collapsed
                subagentThreads={subagentThreads}
                onThreadBranchChange={onThreadBranchChange}
                currentSessionId={currentSessionId}
                onSelectSession={onSelectSession}
                testIdPrefix={testIdPrefix}
                row={(controls, group) => (
                  <SessionListRow
                    {...layoutFor?.(child)}
                    session={child}
                    inheritsProject={(child.workspace_id ?? "") === (session.workspace_id ?? "")}
                    parentArchived={parentArchived(session, childSessions, child)}
                    current={sessionRowKeyFor(child) === currentSessionId}
                    onSelect={() => onSelectSession(child)}
                    selection={selection}
                    sessionActions={sessionActions}
                    showActions={showActions}
                    testIdPrefix={testIdPrefix}
                    group={group}
                    {...controls}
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
    a?.hasFoldedByDefault?.(rowKey) === b?.hasFoldedByDefault?.(rowKey) &&
    a?.foldsSubagents === b?.foldsSubagents &&
    a?.current === b?.current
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

type RowControls = Pick<SessionListRowProps, "activity" | "trailing">;

/**
 * A session row with its branch toggle and the fold beneath it. A root row
 * may unfold child sessions or subagents; a child row only its subagents.
 */
interface BranchRowProps {
  session: SessionPayload;
  childSessions: readonly SessionPayload[];
  /** The list's bulk selection, which delegated subagent rows join. */
  selection?: SessionRowSelection;
  collapsed: boolean;
  subagentThreads: SessionSubagentFolds;
  onThreadBranchChange: SessionThreadBranchChange;
  currentSessionId: string | undefined;
  onSelectSession: (session: SessionListTarget) => void;
  testIdPrefix: string;
  row: (controls: RowControls, group: AnnotatedGroupSummary | null) => React.ReactNode;
  childRow?: (child: SessionPayload) => React.ReactNode;
  /** An annotated member's helpers: the toggle is the "+N" chip (US-018). */
  nested?: boolean;
  /** Sessions the thread shows outside its fold, which the subagent roster leaves out. */
  shownRowKeys?: ReadonlySet<string>;
}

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
  selection,
  shownRowKeys,
  nested = false,
}: BranchRowProps) {
  const locale = useLocale();

  const summary = useAnnotatedGroupSummary(session);
  const rowKey = sessionRowKeyFor(session);
  const subagentCounts = sessionSubagentCounts(session);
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
      {
        activity: summary ? (
          <SessionListGroupSummary
            session={session}
            summary={summary}
            testIdPrefix={testIdPrefix}
          />
        ) : undefined,
      },
      summary
    );
  }

  const branchId = `${testIdPrefix}-branch-${session.id}`;
  const list = (shown: SessionThreadSegment) =>
    shown === "children" ? (
      <SessionListChildBranch
        session={session}
        childSessions={childSessions}
        childRow={child => childRow?.(child)}
        testIdPrefix={testIdPrefix}
      />
    ) : (
      <TreeBranch className={SESSION_BRANCH_FRAME}>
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
          shownRowKeys={shownRowKeys}
        />
      </TreeBranch>
    );

  return (
    <>
      <SessionListBranchToggle
        session={session}
        childCount={childSessions.length}
        childSignal={segment !== "children" ? childSessionSignalState(childSessions, locale) : null}
        childSummary={summary || nested ? null : childSessionSummary(childSessions, locale)}
        subagentCounts={subagentCounts}
        summary={summary}
        nested={nested && childSessions.length > 0}
        segment={segment}
        onChange={next => onThreadBranchChange(rowKey, next)}
        branchId={branchId}
        testIdPrefix={testIdPrefix}
        render={controls => row(controls, summary)}
      />
      <div id={branchId}>
        <SessionListBranch segment={segment} render={list} />
      </div>
    </>
  );
}
