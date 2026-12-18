import { CodeHighlightPoolProvider } from "@compozy/ui";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import type { UseSessionReviewPanelStateResult } from "../hooks/use-session-review-panel-state";
import { SessionChangesTab } from "./session-changes/session-changes-tab";

export interface SessionReviewPanelProps {
  sessionId: string;
  workspaceId: string;
  review: UseSessionReviewPanelStateResult;
}

/**
 * The session window's right Review panel (`_uiux.md` S1): the session's Changes over its root.
 * Files are browsed in the Files window, where transcript paths and changed files open.
 */
export function SessionReviewPanel({ sessionId, workspaceId, review }: SessionReviewPanelProps) {
  return (
    <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
      <div
        className="flex h-full min-h-0 flex-col border-l border-line-soft bg-canvas"
        data-testid="session-review-panel"
      >
        {/* Keyed by the checkout: a worktree change starts the Changes state over. */}
        <div key={review.rootKey} className="flex min-h-0 flex-1 flex-col">
          <SessionChangesTab workspaceId={workspaceId} sessionId={sessionId} review={review} />
        </div>
      </div>
    </CodeHighlightPoolProvider>
  );
}
