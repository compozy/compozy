import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import { useCheckpointPickerController } from "../hooks/use-checkpoint-picker-controller";
import type { SessionCheckpointItem } from "../lib/session-rewind-types";
import { SessionCheckpointPickerDialogView } from "./session-checkpoint-picker-dialog-view";

export interface SessionCheckpointPickerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workspaceId: string;
  sessionId: string;
  profileName?: string;
  /** Optional initial search query supplied from `/rewind <query>` or preserved across Back. */
  initialQuery?: string;
  /** Optional listener invoked whenever the operator edits the search query. */
  onQueryChange?: (query: string) => void;
  onSelect: (target: SessionRewindTarget) => void;
}

function toRewindTarget(checkpoint: SessionCheckpointItem): SessionRewindTarget {
  return {
    messageId: checkpoint.messageId,
    checkpointIndex: checkpoint.checkpointIndex,
    createdAtLabel: checkpoint.createdAtLabel,
    promptPreview: checkpoint.promptPreview,
    attachmentCount: checkpoint.attachmentCount,
    ...(checkpoint.checkoutRoot ? { checkoutRoot: checkpoint.checkoutRoot } : {}),
  };
}

/**
 * Stateful container for `SessionCheckpointPickerDialogView` (`_uiux.md` S3).
 * Runs full-prompt search server-side (`q`), resets cursor cleanly when `q` changes,
 * and auto-recovers from `409 checkpoint_cursor_stale` by reloading from page 1.
 */
export function SessionCheckpointPickerDialog({
  open,
  onOpenChange,
  workspaceId,
  sessionId,
  profileName,
  initialQuery = "",
  onQueryChange,
  onSelect,
}: SessionCheckpointPickerDialogProps) {
  const picker = useCheckpointPickerController({
    open,
    workspaceId,
    sessionId,
    profileName,
    initialQuery,
    onQueryChange,
  });

  return (
    <SessionCheckpointPickerDialogView
      checkpoints={picker.checkpoints}
      errorMessage={picker.errorMessage}
      hasMore={picker.hasMore}
      loading={picker.loading}
      loadingMore={picker.loadingMore}
      onLoadMore={picker.onLoadMore}
      onOpenChange={onOpenChange}
      onQueryChange={picker.setQuery}
      onRetry={picker.onRetry}
      onSelect={checkpoint => {
        if (picker.searchPending) return;
        onSelect(toRewindTarget(checkpoint));
      }}
      open={open}
      query={picker.query}
      remainingCount={picker.remainingCount}
      searching={picker.searchPending}
      staleCursorRefreshing={picker.staleCursorRefreshing}
      totalCount={picker.totalCount}
    />
  );
}
