/**
 * Threads in the session list, built from real rows. A thread is a root with its child sessions
 * and subagents folded under one branch toggle. Two rules decide where a row lands:
 *
 * - Archive: a thread folds by default, subagents included. An archived row whose parent is not
 *   archived nests under that parent, drawn as a quieter context row ("Not archived"). Only a
 *   row whose parent was deleted leads its own thread with "Subagent of a deleted session".
 * - Filter: a parent that does not match but holds a match stays as a context row, its branch
 *   open on the matches only.
 */
import { use, useId, useState, type ReactNode } from "react";

import { TreeBranch, TreeBranchNode } from "@compozy/ui";

import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListBranchToggle } from "@/systems/session/components/session-list/session-list-branch-toggle";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import { isSubagentSession } from "@/systems/session/lib/session-hierarchy";
import { SessionListBadgeContext } from "@/systems/session/lib/session-list-row-badge";
import type { SessionThreadSegment } from "@/systems/session/lib/session-thread-branch";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { projectName, runtimeLabel } from "./fixtures";
import type { Thread } from "./threads";
import { TreeLookContext } from "./tree-look";

const actions = sessionLifecycleActionsFixture();
const noop = () => undefined;

/** Rows that do not sit under their project name it, as a flat All projects list does. */
const projectBadge = (session: SessionPayload) => ({
  kind: "project" as const,
  name: projectName(session.workspace_id),
});

function Row({
  session,
  branch,
  child = false,
  context = false,
  orphaned = false,
}: {
  session: SessionPayload;
  branch?: ReactNode;
  child?: boolean;
  context?: boolean;
  orphaned?: boolean;
}) {
  const look = use(TreeLookContext);
  return (
    <SessionListRowView
      archiveShelf={look.archive}
      contextRow={context}
      current={session.id === look.currentRow}
      inheritsProject={child}
      onSelect={noop}
      orphanedSubagent={orphaned}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      // A context row is there for what it holds: its model would push its note out.
      runtime={context ? { ...runtimeLabel(session), model: "" } : runtimeLabel(session)}
      session={session}
      sessionActions={actions}
      testIdPrefix="draft"
      trailing={branch}
    />
  );
}

function initialSegment(thread: Thread, open: boolean): SessionThreadSegment | null {
  if (!open) return null;
  return thread.children.length > 0 ? "children" : "subagents";
}

function ThreadView({ thread }: { thread: Thread }) {
  const look = use(TreeLookContext);
  const branchId = useId();
  const hasBranch = thread.children.length + thread.subagents.length > 0;
  // Filtering opens a context thread on its matches; otherwise the list's fold decides.
  const open = (thread.context && look.filtering) || look.expanded.has(thread.root.id);
  const [segment, setSegment] = useState(() => initialSegment(thread, open));
  if (!hasBranch) {
    return <Row context={thread.context} orphaned={thread.orphaned} session={thread.root} />;
  }
  const subagentCounts =
    thread.subagents.length > 0
      ? { total: thread.subagents.length, live: 0, failed: 0, attention: 0 }
      : null;
  return (
    <div>
      <Row
        branch={
          <SessionListBranchToggle
            branchId={branchId}
            childCount={thread.children.length}
            childSignal={null}
            onChange={setSegment}
            segment={segment}
            session={thread.root}
            subagentCounts={subagentCounts}
            testIdPrefix={`draft-${thread.root.id}`}
          />
        }
        context={thread.context}
        orphaned={thread.orphaned}
        session={thread.root}
      />
      <div id={branchId}>
        <SessionListBranch
          render={shown => (
            <TreeBranch>
              {(shown === "subagents" ? thread.subagents : thread.children).map(item => (
                <TreeBranchNode key={item.id}>
                  <Row child session={item} />
                </TreeBranchNode>
              ))}
            </TreeBranch>
          )}
          segment={segment}
        />
      </div>
    </div>
  );
}

export function Threads({ threads }: { threads: readonly Thread[] }) {
  return (
    <SessionListBadgeContext value={projectBadge}>
      {threads.map(thread => (
        <ThreadView key={thread.root.id} thread={thread} />
      ))}
    </SessionListBadgeContext>
  );
}

/** Today's archive: every archived row is a root, and every subagent claims a deleted parent. */
export function FlatToday({ rows }: { rows: readonly SessionPayload[] }) {
  return (
    <SessionListBadgeContext value={projectBadge}>
      {rows.map(session => (
        <Row key={session.id} orphaned={isSubagentSession(session)} session={session} />
      ))}
    </SessionListBadgeContext>
  );
}
