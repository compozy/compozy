/**
 * The rows of the draft, drawn with the production row view, branch toggle and branch. The threads
 * come from the production thread builder, the context and orphan rules from the production
 * helpers. Only the branch state is local: the live list reads it from the window store and the
 * network, which a prototype does not reach.
 */
import { use, useId, useState, type ReactNode } from "react";

import { TreeBranch, TreeBranchNode } from "@compozy/ui";

import { SessionListBranch } from "@/systems/session/components/session-list/session-list-branch";
import { SessionListBranchToggle } from "@/systems/session/components/session-list/session-list-branch-toggle";
import { SessionListRowView } from "@/systems/session/components/session-list/session-list-row-view";
import {
  isOrphanedSubagentSession,
  isSubagentSession,
} from "@/systems/session/lib/session-hierarchy";
import {
  isSessionListContextRow,
  SessionListLookContext,
} from "@/systems/session/lib/session-list-look";
import { SessionListBadgeContext } from "@/systems/session/lib/session-list-row-badge";
import {
  threadCollapsed,
  type SessionThreadModel,
} from "@/systems/session/lib/session-list-threads";
import type { SessionThreadSegment } from "@/systems/session/lib/session-thread-branch";
import {
  SESSION_ENTRY_PRELOAD_FIXTURE,
  sessionLifecycleActionsFixture,
} from "@/systems/session/mocks/session-row-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { projectName, runtimeLabel } from "./fixtures";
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
  orphaned = false,
}: {
  session: SessionPayload;
  branch?: ReactNode;
  child?: boolean;
  orphaned?: boolean;
}) {
  const look = use(SessionListLookContext);
  const { currentRow } = use(TreeLookContext);
  return (
    <SessionListRowView
      archiveShelf={look.archive}
      contextRow={isSessionListContextRow(session, look)}
      current={session.id === currentRow}
      inheritsProject={child}
      onSelect={noop}
      orphanedSubagent={orphaned}
      preloadHandlers={SESSION_ENTRY_PRELOAD_FIXTURE}
      runtime={runtimeLabel(session)}
      session={session}
      sessionActions={actions}
      testIdPrefix="draft"
      trailing={branch}
    />
  );
}

function ThreadView({ thread }: { thread: SessionThreadModel }) {
  const { folds } = use(TreeLookContext);
  const branchId = useId();
  const root = thread.session;
  const children = thread.childSessions.filter(item => !isSubagentSession(item));
  const subagents = thread.childSessions.filter(isSubagentSession);
  const orphaned = isOrphanedSubagentSession(root);
  const open = !threadCollapsed(thread, folds);
  const [segment, setSegment] = useState<SessionThreadSegment | null>(() =>
    open ? (children.length > 0 ? "children" : "subagents") : null
  );
  if (children.length + subagents.length === 0) {
    return <Row orphaned={orphaned} session={root} />;
  }
  const subagentCounts =
    subagents.length > 0 ? { total: subagents.length, live: 0, failed: 0, attention: 0 } : null;
  return (
    <div>
      <Row
        branch={
          <SessionListBranchToggle
            branchId={branchId}
            childCount={children.length}
            childSignal={null}
            onChange={setSegment}
            segment={segment}
            session={root}
            subagentCounts={subagentCounts}
            testIdPrefix={`draft-${root.id}`}
          />
        }
        orphaned={orphaned}
        session={root}
      />
      <div id={branchId}>
        <SessionListBranch
          render={shown => (
            <TreeBranch>
              {(shown === "subagents" ? subagents : children).map(item => (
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

export function Threads({
  threads,
  grouped = false,
}: {
  threads: readonly SessionThreadModel[];
  /** The rows sit under a project header, which already names it. */
  grouped?: boolean;
}) {
  return (
    <SessionListBadgeContext value={grouped ? undefined : projectBadge}>
      {threads.map(thread => (
        <ThreadView key={thread.session.id} thread={thread} />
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
