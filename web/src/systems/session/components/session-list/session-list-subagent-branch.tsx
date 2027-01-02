import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { use, type MouseEvent } from "react";
import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { computerCanOperateSessions, useComputers } from "@/systems/computers";
import { SubagentDrawerContext } from "../../contexts/subagent-drawer-context";
import { Button, TreeBranchNode } from "@compozy/ui";

import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { useSessionSubagentBranch } from "../../hooks/use-session-subagent-branch";
import { useSubagentBranchRows } from "../../hooks/use-subagent-branch-rows";
import { useSubagentBranchVerbs } from "../../hooks/use-subagent-branch-verbs";
import { canOpenSubagent, subagentSessionRowKey } from "../../lib/subagent-navigation";
import { SUBAGENT_BRANCH_PAGE_SIZE } from "../../lib/subagent-query-options";
import type { SessionListTarget } from "../../types";
import type { SubagentView } from "../subagents/types";
import { SessionListBranchMore } from "./session-list-branch-more";
import { SessionSubagentRowsSkeleton } from "./session-list-skeleton";
import { SessionListSubagentRow } from "./session-list-subagent-row";

/** Says why an open branch has no rows: each subagent is in the section of its computer. */
function SubagentsShownElsewhere({ count }: { count: number }) {
  const locale = useLocale();
  if (count === 0) return null;
  return (
    <TreeBranchNode className="px-2 py-1.5 text-transcript-caption text-subtle">
      {count === 1
        ? m.session_sidebar_subagent_shown_under_its_computer({}, { locale })
        : m.session_sidebar_subagents_shown_under_their_computer({}, { locale })}
    </TreeBranchNode>
  );
}

export interface SessionListSubagentBranchProps {
  workspaceId: string;
  workspace?: string;
  profile?: string;
  sessionId: string;
  computerId?: ComputerId;
  /** The parent row's `subagent_summary.total`: sizes the placeholder before rows load. */
  total: number;
  currentSessionId?: string;
  onSelectSession: (target: SessionListTarget) => void;
  testIdPrefix: string;
  /** The list's bulk selection; delegated rows join it when it carries the subagent registry. */
  selection?: SessionRowSelection;
  /** The parent session is archived; its archived subagents wait for it to unarchive. */
  parentArchived?: boolean;
  /** Row keys of sessions the thread already shows outside its fold: the roster leaves them out. */
  shownRowKeys?: ReadonlySet<string>;
}

/**
 * A parent row's open subagent list: one compact row per direct subagent on
 * the parent's rail, active work first (waiting, working), then failed,
 * queued and settled, each opening the subagent's session. The daemon pages in
 * that order and the branch re-sorts loaded and live rows the same way, so a
 * status change reorders them. One page mounts until "Show N more" asks for
 * the next, except that every active row shows (#1732).
 */
export function SessionListSubagentBranch({
  workspaceId,
  workspace,
  profile,
  sessionId,
  computerId,
  total,
  currentSessionId,
  onSelectSession,
  testIdPrefix,
  selection,
  parentArchived,
  shownRowKeys,
}: SessionListSubagentBranchProps) {
  const locale = useLocale();

  const drawer = use(SubagentDrawerContext);
  const remote = isRemoteComputerId(computerId);
  const { computers } = useComputers({ enabled: remote, passive: true });
  const computer = computers.find(row => row.id === computerId);
  const canOperate =
    !remote ||
    (computer?.status === "connected" && computerCanOperateSessions(computer.scopes, false));
  const branch = useSessionSubagentBranch(
    workspaceId,
    sessionId,
    total,
    computerId,
    canOperate,
    parentArchived
  );
  const { rows, shownElsewhere, targetOf } = useSubagentBranchRows({
    subagents: branch.rows,
    workspaceId,
    computerId,
    shownRowKeys,
  });
  // The branch's rows carry this parent's scope; the actions owner lives above
  // the threads, so a confirmation outlives this branch. Selection reaches only the rows the
  // branch shows; the complete roster still reconciles every row it holds.
  const { verbsOf, bulkOf } = useSubagentBranchVerbs({
    workspaceId,
    sessionId,
    profile,
    ...(remote ? { computerId } : {}),
    canOperate,
    parentArchived,
    rows,
    roster: branch.roster,
    selection,
  });
  const open = (subagent: SubagentView, event: MouseEvent<HTMLButtonElement>) => {
    if (drawer) {
      drawer.open(
        subagent,
        { newWindow: event.metaKey || event.ctrlKey },
        workspaceId,
        normalizeComputerId(computerId)
      );
      return;
    }
    const target = targetOf(subagent, workspaceId);
    if (!target) return;
    onSelectSession({
      id: target.sessionId,
      agent_name: target.agentName,
      workspace_id: target.workspaceId,
      ...(target.computerId ? { computerId: target.computerId } : {}),
      ...(target.subagentId ? { subagentId: target.subagentId } : {}),
    });
  };

  return (
    <div data-testid={`${testIdPrefix}-subagents-${sessionId}`}>
      {branch.loading ? (
        // Placeholders are the live rows' own frame, so the list does not jump when they land.
        <SessionSubagentRowsSkeleton count={Math.min(total, SUBAGENT_BRANCH_PAGE_SIZE)} />
      ) : (
        rows.map(subagent => (
          <SessionListSubagentRow
            key={subagent.id}
            subagent={subagent}
            computerId={normalizeComputerId(computerId)}
            workspaceId={workspaceId}
            workspace={workspace}
            profile={profile}
            menuTestId={`${testIdPrefix}-subagent-menu-${subagent.id}`}
            testIdPrefix={testIdPrefix}
            verbs={verbsOf(subagent)}
            bulk={bulkOf(subagent)}
            current={
              subagentSessionRowKey(subagent, targetOf(subagent, workspaceId), computerId) ===
              (currentSessionId ?? "")
            }
            onOpen={
              canOpenSubagent(subagent, targetOf(subagent, workspaceId), drawer !== null)
                ? event => open(subagent, event)
                : undefined
            }
          />
        ))
      )}
      <SubagentsShownElsewhere count={shownElsewhere} />
      {branch.failed ? (
        <TreeBranchNode className="flex items-center gap-2 px-2 py-1.5">
          <span className="text-transcript-caption text-subtle">
            {m.session_sidebar_couldnt_load_subagents({}, { locale })}
          </span>
          <Button type="button" variant="ghost" size="xs" onClick={branch.retry}>
            {m.session_sidebar_try_again({}, { locale })}
          </Button>
        </TreeBranchNode>
      ) : branch.loading ? null : (
        <SessionListBranchMore
          count={Math.min(SUBAGENT_BRANCH_PAGE_SIZE, branch.remaining)}
          onShowMore={branch.showMore}
          disabled={branch.loadingMore}
          testId={`${testIdPrefix}-subagents-more-${sessionId}`}
        />
      )}
    </div>
  );
}
