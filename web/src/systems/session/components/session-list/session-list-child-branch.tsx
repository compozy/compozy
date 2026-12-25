import { use, type ReactNode } from "react";

import { TreeBranch } from "@compozy/ui";

import {
  CHILD_BRANCH_LIMIT,
  ChildBranchesContext,
} from "../../hooks/use-session-list-child-branches";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import type { SessionPayload } from "../../types";
import { SESSION_BRANCH_FRAME } from "./session-list-row-frame";
import { SessionListBranchMore } from "./session-list-branch-more";

export function SessionListChildBranch({
  session,
  childSessions,
  childRow,
  testIdPrefix,
}: {
  session: SessionPayload;
  childSessions: readonly SessionPayload[];
  childRow: (child: SessionPayload) => ReactNode;
  testIdPrefix: string;
}) {
  const key = sessionRowKeyFor(session);
  const branches = childSessions.length > CHILD_BRANCH_LIMIT ? use(ChildBranchesContext) : null;
  const projection = branches?.projectionFor(key, childSessions);
  // A closing branch can outlive its catalog subscription during the fold animation.
  const shown =
    projection?.shown ?? (branches ? childSessions.slice(0, CHILD_BRANCH_LIMIT) : childSessions);
  const hidden = childSessions.length - shown.length;
  return (
    <TreeBranch className={SESSION_BRANCH_FRAME}>
      {shown.map(child => childRow(child))}
      {branches && (hidden > 0 || projection?.foldable) ? (
        <SessionListBranchMore
          count={hidden}
          onShowMore={() => branches.setExpanded(key, true)}
          onShowLess={() => branches.setExpanded(key, false)}
          testId={`${testIdPrefix}-children-more-${session.id}`}
        />
      ) : null}
    </TreeBranch>
  );
}
